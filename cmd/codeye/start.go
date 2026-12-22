package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

func cmdStart(ctx context.Context, args []string, out, stderr io.Writer) int {
	var byWatch bool
	cfg, layout, ok := loadInstanceConfig("start", args, stderr, func(fs *flag.FlagSet) {
		// The user unit's ExecReload: only the service watch reloads it.
		fs.BoolVar(&byWatch, "requested-by-watch", false, "")
	})
	if !ok {
		return 2
	}
	if err := instance.Supported(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := layout.Prepare(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	unlock, err := layout.Lock()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer unlock()
	if !startAllowed(layout, byWatch, stderr) {
		return 1
	}
	up, code := bringUp(ctx, cfg, layout, bringUpOptions{probeTimeout: startProbeTimeout}, out, stderr)
	if up == nil {
		return code
	}
	defer up.store.Close()
	if up.already {
		fmt.Fprintf(out, "CODEYE is already running (controller %s); see codeye status\n", cfg.Origin())
		return 0
	}
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := writeLoginLink(lctx, up.store, up.user, cfg.ServiceOrigin(), layout.LoginLink(), out); err != nil {
		fmt.Fprintln(stderr, "started, but no login link:", err)
	}
	fmt.Fprintf(out, "CODEYE started: controller %s (pid %d), agent pid %d; logs in %s\n", cfg.Origin(), up.controllerPID, up.agentPID, layout.LogDir())
	return 0
}

// startAllowed decides whether this codeye start may run, and removes the
// operator's stop mark when the operator asked for it. A start the service
// watch asked for (ExecReload with --requested-by-watch, or the unit's
// ExecStart while the watch that requested it waits) never removes the mark
// and refuses to start over it: the operator may have run codeye stop after
// the watch decided (A135). Every other start is the operator's (codeye
// start by hand, systemctl start, the start at login) and removes the mark,
// rewriting an unreadable record. The caller holds the service lock.
func startAllowed(layout instance.Layout, byWatch bool, stderr io.Writer) bool {
	log, err := layout.ReadServiceRecovery()
	if !byWatch && (err != nil || !log.Request.Waiting()) {
		clearOperatorStop(layout, stderr)
		return true
	}
	switch {
	case err != nil:
		fmt.Fprintln(stderr, "not starting for the service watch: the recovery record cannot be read (codeye start or up rewrites it):", err)
		return false
	case log.OperatorStop != nil:
		fmt.Fprintf(stderr, "not starting for the service watch: the operator stopped the service at %s; codeye start or up starts it\n", log.OperatorStop.At.Local().Format(time.RFC3339))
		return false
	}
	return true
}

// startProbeTimeout bounds the model connection check of `codeye start`, which
// the service unit runs under a start timeout of its own (unitStartTimeoutSeconds).
const startProbeTimeout = 60 * time.Second

// stepBudget bounds each of the database step and the steps after the model
// check (tests shorten it).
var stepBudget = 10 * time.Minute

// openInstanceDatabase is instanceDatabase (tests replace it).
var openInstanceDatabase = instanceDatabase

// bringUpOptions are the inputs of bringUp beyond the configuration.
type bringUpOptions struct {
	// postgresBinDir is `codeye up --postgres-bin-dir`.
	postgresBinDir string
	// noProbe is `codeye up --no-probe`: the model connection is not tried.
	noProbe bool
	// probeTimeout bounds the model connection check when positive; a check
	// cut short is recorded as not verified and the service still starts.
	probeTimeout time.Duration
	// refreshOpenCode is `codeye up --refresh-opencode`: the service takes a
	// new copy of the configured OpenCode executable (keepOpenCodeCopy).
	refreshOpenCode bool
}

// running is a started or reused service installation.
type running struct {
	store         *postgres.Store
	db            *instanceDB
	user          string
	controllerPID int
	agentPID      int
	// already: both processes were running with the configured arguments;
	// nothing was started.
	already bool
	// refreshFailed: --refresh-opencode could not take a new copy. The
	// service runs (on the copy it had, or on the configured executable with
	// the limitation) and up exits with an error.
	refreshFailed error
}

// restartReason says why the running process of rec must be replaced, or ""
// when it is current: its argv no longer matches the configuration, or it was
// started from another codeye binary (another path, or another build at the
// same path, as after an upgrade that did not stop the service first). A
// record without a build identity comes from an older build.
func restartReason(rec *instance.Record, args []string, exe, build string) string {
	if rec == nil {
		return ""
	}
	if rec.Executable != exe || rec.Version != build {
		return fmt.Sprintf("the codeye binary changed (running %s from %s, now %s from %s)", versionText(rec.Version), rec.Executable, build, exe)
	}
	if rec.Args != nil && !slices.Equal(rec.Args, args) {
		return "its configuration changed"
	}
	return ""
}

// versionText is a recorded build identity, or "an older build".
func versionText(v string) string {
	if v == "" {
		return "an older build"
	}
	return v
}

// bringUp is the shared core of `codeye start` and `codeye up`; the caller
// holds the service lock. It starts the database (managed mode), brings the
// schema up to date (managed mode migrates by itself), registers the service's
// user and the source roots, then starts whichever of the controller and the
// agent is not running. A running agent whose argv no longer matches the
// configuration is drained (running work finishes) and started again. On
// failure everything this call started is stopped again and the exit code is
// returned with a nil result.
func bringUp(ctx context.Context, cfg *instance.Config, layout instance.Layout, o bringUpOptions, out, stderr io.Writer) (*running, int) {
	// The database is the prerequisite that most often is missing, so it is
	// found first, before anything that takes time. Each step has a budget of
	// its own: the model check below may take as long as the provider takes
	// and must not use up the time of the steps after it.
	dbCtx, dbCancel := context.WithTimeout(ctx, stepBudget)
	db, err := openInstanceDatabase(dbCtx, cfg, layout, dbOptions{start: true, flagBinDir: o.postgresBinDir, notices: out})
	dbCancel()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, 1
	}
	stopDB := func() {
		if db.started {
			_ = db.stop(context.Background())
		}
	}
	// Detected tools and the model complete the configuration before the
	// agent argv is built and compared with a running agent's. A failed or
	// slow check never fails the start (the model is reported not verified).
	if line := instance.RetiredSettingsText(cfg.RetiredSettings()); line != "" {
		fmt.Fprintln(out, "configuration:", line)
	}
	applyDetectedTools(ctx, cfg, out)
	refreshErr := keepOpenCodeCopy(ctx, cfg, layout, o.refreshOpenCode, out)
	model := setupInstanceModelBound(ctx, cfg, layout, o.noProbe, o.probeTimeout, out)
	opCtx, cancel := context.WithTimeout(ctx, stepBudget)
	defer cancel()
	state := layout.Inspect(probedListen(cfg), true)
	ctrlUp, agentUp := state.Running(instance.RoleController), state.Running(instance.RoleAgent)
	if !ctrlUp && !cfg.ListenExplicit() && !addrFree(cfg.Listen) {
		// The default address moves to the next free port; stop, status
		// and open read it from the controller record.
		free := freeListen()
		if free == "" {
			fmt.Fprintf(stderr, "ports %d-%d on 127.0.0.1 are all in use; set listen in the configuration\n", defaultPort, lastAutoPort)
			stopDB()
			return nil, 1
		}
		fmt.Fprintf(out, "%s is in use by another program; using %s\n", cfg.Listen, free)
		cfg.Listen = free
	}
	for _, issue := range state.Issues {
		switch issue {
		case instance.IssueAgentWithoutRecord:
			fmt.Fprintln(stderr, "an agent that codeye start did not record holds", filepath.Join(layout.AgentDir(), "agent.lock"), "- it was not signalled; stop it first")
			stopDB()
			return nil, 1
		case instance.IssueListenWithoutRecord:
			fmt.Fprintln(stderr, "the listen address", cfg.Listen, "is already in use by a process codeye start did not record")
			stopDB()
			return nil, 1
		case instance.IssueRecordUnreadable:
			fmt.Fprintln(stderr, "a process record or lock in", layout.RunDir(), "cannot be read; inspect it before starting")
			stopDB()
			return nil, 1
		}
	}
	for _, p := range state.Processes {
		if p.Record != nil && p.State != instance.ProcRunning {
			// Exited or reused pid: the recorded process is gone; nothing is signalled.
			fmt.Fprintf(out, "removed stale %s record (pid %d %s)\n", p.Role, p.Record.PID, p.State)
			_ = layout.RemoveRecord(p.Role)
		}
	}
	exe, err := instanceExecutable()
	if err != nil {
		fmt.Fprintln(stderr, "cannot resolve the codeye executable")
		stopDB()
		return nil, 1
	}
	store, err := openStore(opCtx)
	if err != nil {
		fmt.Fprintln(stderr, "database unavailable:", err)
		stopDB()
		return nil, 1
	}
	fail := func(msg ...any) (*running, int) {
		fmt.Fprintln(stderr, msg...)
		store.Close()
		if !state.Running(instance.RoleController) && !state.Running(instance.RoleAgent) {
			stopDB()
		}
		return nil, 1
	}
	if err := ensureSchema(opCtx, store, cfg, db, out); err != nil {
		return fail(err)
	}
	user, err := adminUser(opCtx, store, layout, out)
	if err != nil {
		return fail(err)
	}
	roots, err := reconcileRoots(opCtx, store, cfg, out)
	if err != nil {
		return fail(err)
	}
	if err := store.SetArtifactQuota(opCtx, cfg.Quota.ArtifactsBytes); err != nil {
		return fail("cannot apply the artifact quota:", err)
	}
	if err := ensureGitProviders(opCtx, store, cfg, out); err != nil {
		return fail(err)
	}
	gh, err := configurePlatformGitHub(opCtx, store, cfg, layout, out)
	if err != nil {
		return fail("cannot configure platform GitHub access:", err)
	}
	if err := ensurePoolWorkers(opCtx, store, cfg); err != nil {
		return fail(err)
	}
	if err := writeInstanceSetup(cfg, layout, model, gh); err != nil {
		return fail("cannot write installation setup:", err)
	}
	res := &running{store: store, db: db, user: user, refreshFailed: refreshErr}
	var agentRec, ctrlRec *instance.Record
	for _, p := range state.Processes {
		if p.State == instance.ProcRunning {
			if p.Role == instance.RoleAgent {
				agentRec = p.Record
			} else {
				ctrlRec = p.Record
			}
		}
	}
	desired := agentArgv(cfg, layout, roots, false)
	build := buildID()
	if why := restartReason(agentRec, desired, exe, build); agentUp && why != "" {
		fmt.Fprintf(out, "restarting the agent: %s (running work finishes first, up to %ds)\n", why, cfg.Stop.DrainTimeoutSeconds)
		if err := agentRec.Drain(); err != nil && !errors.Is(err, instance.ErrProcessGone) {
			return fail("cannot ask the agent to drain:", signalAction(err, "drain_requested"))
		}
		if !waitGoneCtx(ctx, agentRec, time.Duration(cfg.Stop.DrainTimeoutSeconds)*time.Second) {
			return fail("the agent is still finishing its work and takes no new work; run the same command again when codeye status shows it idle")
		}
		_ = layout.RemoveRecord(instance.RoleAgent)
		agentUp, agentRec = false, nil
	}
	// The controller restarts when its listeners or offline Git policy change.
	// Agents with unchanged configuration reconnect and keep running their work.
	ctrlListen := cfg.Listen
	if ctrlUp && !cfg.ListenExplicit() && ctrlRec.Listen != "" {
		ctrlListen = ctrlRec.Listen
	}
	ctrlArgs := append([]string{"serve", "--session-ttl", httpapi.ServiceSessionTTL.String(), "--state-dir", layout.Root, "--listen", ctrlListen, "--artifact-dir", layout.ArtifactDir(), "--web-dir", cfg.WebDir}, controllerListenArgs(cfg)...)
	if path := cfg.FilePath(); path != "" {
		ctrlArgs = append(ctrlArgs, "--instance-config", path)
	}
	if cfg.Offline {
		ctrlArgs = append(ctrlArgs, "--offline")
		for _, host := range cfg.GitHosts {
			ctrlArgs = append(ctrlArgs, "--git-host", host)
		}
	}
	if cfg.CABundle != "" {
		ctrlArgs = append(ctrlArgs, "--ca-bundle", cfg.CABundle)
	}
	ctrlArgs = append(ctrlArgs, cfg.Retention.Args()...)
	if why := restartReason(ctrlRec, ctrlArgs, exe, build); ctrlUp && why != "" {
		fmt.Fprintf(out, "restarting the controller: %s\n", why)
		if err := ctrlRec.Terminate(); err != nil && !errors.Is(err, instance.ErrProcessGone) {
			return fail("cannot stop the controller:", signalAction(err, "terminate_requested"))
		}
		if !waitGoneCtx(ctx, ctrlRec, 45*time.Second) {
			return fail("the controller did not stop; run codeye stop, then codeye up again")
		}
		_ = layout.RemoveRecord(instance.RoleController)
		ctrlUp, ctrlRec = false, nil
	}
	if ctrlUp && agentUp {
		res.already = true
		res.controllerPID, res.agentPID = ctrlRec.PID, agentRec.PID
		markServiceAgent(opCtx, store, layout, stderr)
		return res, 0
	}
	if ctrlRec != nil {
		res.controllerPID = ctrlRec.PID
	}
	enroll := false
	if !agentUp {
		if enroll, err = prepareEnrollment(opCtx, store, layout, roots, out); err != nil {
			return fail(err)
		}
	} else {
		res.agentPID = agentRec.PID
	}
	defer os.Remove(layout.EnrollToken())

	started := []*instance.Record{}
	rollback := func(why string) (*running, int) {
		fmt.Fprintln(stderr, why)
		for i := len(started) - 1; i >= 0; i-- {
			r := started[i]
			if err := r.Terminate(); err == nil {
				waitGone(r, 45*time.Second)
			}
			if r.State() != instance.ProcRunning {
				_ = layout.RemoveRecord(r.Role)
			} else {
				fmt.Fprintf(stderr, "%s (pid %d) did not stop; its record is kept: run codeye stop\n", r.Role, r.PID)
			}
		}
		fmt.Fprintln(stderr, "logs:", layout.LogDir())
		store.Close()
		if !ctrlUp && !agentUp {
			stopDB()
		}
		return nil, 1
	}
	if !ctrlUp {
		ctrlEnv := append(childEnv(append([]string{"PATH", "HOME", "LANG", "TZ", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"}, fixtureControllerEnv...)...), "CODEYE_DATABASE_URL="+os.Getenv("CODEYE_DATABASE_URL"))
		cmd, rec, err := instance.Spawn(instance.RoleController, exe, ctrlArgs, ctrlEnv, layout.Root, layout.LogFile(instance.RoleController))
		if err != nil {
			if cmd != nil {
				_ = cmd.Wait()
			}
			return rollback(err.Error())
		}
		rec.Listen, rec.Args, rec.Version, rec.Origin = ctrlListen, ctrlArgs, build, cfg.Origin()
		started = append(started, &rec)
		if err := layout.WriteRecord(rec); err != nil {
			return rollback("cannot record the controller process")
		}
		ctrlWatch := watchChild(cmd)
		deadline := time.Now().Add(instanceTimings.ready)
		for {
			if done, code := ctrlWatch.exited(); done {
				return rollback(fmt.Sprintf("the controller exited during start (exit %d)", code))
			}
			if _, ok := httpReady(cfg.Origin()); ok {
				break
			}
			if time.Now().After(deadline) || ctx.Err() != nil {
				return rollback("the controller did not become ready")
			}
			time.Sleep(instanceTimings.poll)
		}
		res.controllerPID = rec.PID
	}
	if !agentUp {
		cmd, arec, err := instance.Spawn(instance.RoleAgent, exe, agentArgv(cfg, layout, roots, enroll), childEnv(append([]string{"PATH", "LANG", "HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME"}, fixtureAgentEnv...)...), layout.Root, layout.LogFile(instance.RoleAgent))
		if err != nil {
			if cmd != nil {
				_ = cmd.Wait()
			}
			return rollback(err.Error())
		}
		arec.Args, arec.Version = desired, build
		started = append(started, &arec)
		if err := layout.WriteRecord(arec); err != nil {
			return rollback("cannot record the agent process")
		}
		agentWatch := watchChild(cmd)
		deadline := time.Now().Add(instanceTimings.enroll)
		for {
			if done, code := agentWatch.exited(); done {
				hint := ""
				switch code {
				case agent.ExitEnroll:
					hint = " (enrollment rejected)"
				case agent.ExitRevoked:
					hint = " (the enrolled node is revoked)"
				case agent.ExitUsage:
					hint = " (invalid agent configuration)"
				}
				return rollback(fmt.Sprintf("the agent exited during start (exit %d%s)", code, hint))
			}
			if node, _ := layout.AgentNodeID(); node != "" {
				if ns, err := store.NodeStateByID(opCtx, node); err == nil && ns.Fresh && !ns.Revoked {
					break
				}
			}
			if time.Now().After(deadline) || ctx.Err() != nil {
				return rollback("the agent did not enroll and report a heartbeat in time")
			}
			time.Sleep(instanceTimings.poll)
		}
		res.agentPID = arec.PID
	}
	markServiceAgent(opCtx, store, layout, stderr)
	return res, 0
}

// markServiceAgent records the node of the local agent's node.json as the
// service's own agent (nodes.service_agent), the only node that fetches
// with a user's personal token (A128). The controller learns it from this
// operator step, never from what a node reports. A failure leaves personal
// tokens unused (their runs wait) and is said, not fatal.
//
// It runs on every start, including one that finds both processes running,
// so a local agent that enrolled again under a new node ID is marked in
// place of the old one (MarkServiceAgent clears every other mark).
func markServiceAgent(ctx context.Context, store *postgres.Store, layout instance.Layout, stderr io.Writer) {
	node, err := layout.AgentNodeID()
	why := ""
	switch {
	case err != nil:
		why = "its node.json cannot be read"
	case node == "":
		why = "it has not enrolled"
	default:
		if err = store.MarkServiceAgent(ctx, node); errors.Is(err, domain.ErrNotFound) {
			why = "its node is revoked or unknown"
		} else if err != nil {
			why = "the database did not accept the mark"
		}
	}
	if why != "" {
		fmt.Fprintf(stderr, "cannot record the local agent as the service's agent (%s); analyses read with a personal Git token wait until a later codeye start records it\n", why)
	}
}

// controllerListenArgs are the controller flags of a service other machines
// reach: TLS or plain HTTP with the public origin, and the loopback address
// the local agent and the commands here use.
func controllerListenArgs(cfg *instance.Config) []string {
	var args []string
	switch {
	case cfg.TLS():
		args = append(args, "--tls-cert", cfg.TLSCert, "--tls-key", cfg.TLSKey)
	case cfg.PlainHTTP:
		args = append(args, "--plain-http")
	}
	for _, o := range cfg.PublicOrigins {
		args = append(args, "--public-origin", o)
	}
	if cfg.NeedsLocalListen() {
		args = append(args, "--local-listen", cfg.InternalListen())
	}
	return args
}

// ensureGitProviders registers the configured Git hosts as providers, so
// projects can be added by repository URL with nothing else set up.
func ensureGitProviders(ctx context.Context, s *postgres.Store, cfg *instance.Config, out io.Writer) error {
	for _, h := range cfg.GitHosts {
		if !github.HostAllowed(h, cfg.Offline, cfg.GitHosts) {
			continue
		}
		_, created, err := s.EnsureProvider(ctx, h)
		if err != nil {
			return fmt.Errorf("cannot register the Git host %s: %w", h, err)
		}
		if created {
			fmt.Fprintf(out, "registered the Git host %s\n", h)
		}
	}
	return nil
}

// ensurePoolWorkers lets the controller run as many attempts at once as the
// local agent may start (agent.max_workers): the pool's max_workers follows
// the configuration. An unchanged value appends no policy revision.
func ensurePoolWorkers(ctx context.Context, s *postgres.Store, cfg *instance.Config) error {
	n := cfg.Agent.MaxWorkers
	if _, _, err := s.SetPoolPolicy(ctx, postgres.PoolPolicyUpdate{Name: "default", MaxWorkers: &n}); err != nil {
		return fmt.Errorf("cannot set the worker pool size: %w", err)
	}
	return nil
}

// writeInstanceSetup records for the controller what the web app shows on
// the first screen: the model, Git, the GitHub account and the backup
// directory (no key, no token).
func writeInstanceSetup(cfg *instance.Config, layout instance.Layout, m *instance.ResolvedModel, gh []httpapi.SetupGitHub) error {
	deps := cfg.Agent.DependenciesEnabled()
	st := httpapi.InstanceSetup{SchemaVersion: "0.1", Git: cfg.Agent.Git != "", GitHosts: append([]string{}, cfg.GitHosts...), BackupDir: backupDirOf(cfg),
		GitHubConnections: gh, Offline: cfg.Offline, CABundle: cfg.CABundle, DependencyFetch: &deps}
	if m != nil {
		st.Model = &httpapi.SetupModel{ID: m.ID, Probe: instance.ModelProbeResult(layout, m)}
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return layout.WriteRunFile(httpapi.InstanceSetupFile, append(raw, '\n'))
}

// Listen ports tried when the default is busy and listen is not configured.
const (
	defaultPort  = 7331
	lastAutoPort = 7340
)

// probedListen is the address Inspect checks for a process without a
// record. A default address that another program uses is no problem (start
// and up move to the next free port), so only a configured one is probed.
func probedListen(cfg *instance.Config) string {
	if cfg.ListenExplicit() {
		return cfg.Listen
	}
	return ""
}

// addrFree reports whether a listener can bind addr now.
func addrFree(addr string) bool {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// freeListen returns the first free loopback address on 7331..7340 ("" when none).
func freeListen() string {
	for p := defaultPort; p <= lastAutoPort; p++ {
		if instance.PortFree("127.0.0.1", p) {
			return "127.0.0.1:" + strconv.Itoa(p)
		}
	}
	return ""
}

// instanceUser returns the installation's user, creating it on first start.
func adminUser(ctx context.Context, s *postgres.Store, layout instance.Layout, out io.Writer) (string, error) {
	id, err := layout.ReadIdentity()
	if err != nil {
		return "", err
	}
	if id != nil {
		active, err := s.UserActive(ctx, id.UserID)
		if err != nil {
			return "", fmt.Errorf("cannot read the administrator user: %w", err)
		}
		if !active {
			return "", fmt.Errorf("the administrator user in admin.json does not exist in this database or is disabled; if it was disabled, another administrator can enable it again in the web user list, or the operator with codeye user enable --id %s; otherwise restore the matching backup or use a fresh state_dir", id.UserID)
		}
		return id.UserID, ensureAdmin(ctx, s, id.UserID)
	}
	u, err := s.CreateAccount(ctx, postgres.OperatorPrincipal(), postgres.NewAccount{DisplayName: "admin", IsAdmin: true})
	if err != nil {
		return "", fmt.Errorf("cannot create the administrator user: %w", err)
	}
	user := u.ID
	if err := layout.WriteIdentity(user); err != nil {
		return "", errors.New("cannot store admin.json")
	}
	fmt.Fprintln(out, "created the administrator user", user)
	return user, nil
}

// ensureAdmin makes the single service user an administrator
// (so it sees the account screens). An installation from before the role
// existed is promoted once; the change is audited as the operator.
func ensureAdmin(ctx context.Context, s *postgres.Store, user string) error {
	u, err := s.FindUser(ctx, user)
	if err != nil {
		return fmt.Errorf("cannot read the administrator user: %w", err)
	}
	if u.IsAdmin {
		return nil
	}
	if _, err := s.SetAdmin(ctx, postgres.OperatorPrincipal(), user, true); err != nil {
		return fmt.Errorf("cannot make the configured user an administrator: %w", err)
	}
	return nil
}

// sourceRootMapping is one configured source root resolved to its database ID.
type sourceRootMapping struct {
	instance.SourceRoot
	ID string
}

// reconcileRoots registers configured node mappings. A label registered
// with another path is an error:
// source roots are immutable.
func reconcileRoots(ctx context.Context, s *postgres.Store, cfg *instance.Config, out io.Writer) ([]sourceRootMapping, error) {
	var roots []sourceRootMapping
	for i := range cfg.SourceRoots {
		r := cfg.SourceRoots[i]
		rec, err := s.SourceRootByLabel(ctx, r.Label)
		for n := 2; r.Implicit && err == nil && rec.Path != r.Path; n++ {
			// The implicit home root keeps the first free label whose
			// registered path is the home directory (the home directory moved).
			r.Label = fmt.Sprintf("home-%d", n)
			cfg.SourceRoots[i].Label = r.Label
			rec, err = s.SourceRootByLabel(ctx, r.Label)
		}
		switch {
		case errors.Is(err, domain.ErrNotFound):
			if st, err := os.Stat(r.Path); err != nil || !st.IsDir() {
				return nil, fmt.Errorf("source root %q: %s is not an existing directory", r.Label, r.Path)
			}
			added, err := s.AddSourceRoot(ctx, r.Label, r.Path)
			if err != nil {
				return nil, fmt.Errorf("cannot register source root %q: %w", r.Label, err)
			}
			rec = postgres.SourceRootRecord{ID: added.ID, Label: added.Label, Path: r.Path}
			fmt.Fprintf(out, "registered source root %q (%s)\n", r.Label, rec.ID)
		case err != nil:
			return nil, fmt.Errorf("cannot read source root %q: %w", r.Label, err)
		case rec.Path != r.Path:
			return nil, fmt.Errorf("source root %q is registered with another path; source roots are immutable, use a new label", r.Label)
		default:
			if st, err := os.Stat(r.Path); err != nil || !st.IsDir() {
				fmt.Fprintf(out, "note: source root %q (%s) is not an existing directory; its projects cannot be analyzed until it is back (or remove it from source_roots)\n", r.Label, r.Path)
			}
		}
		roots = append(roots, sourceRootMapping{SourceRoot: r, ID: rec.ID})
	}
	return roots, nil
}

// prepareEnrollment decides whether the local agent must enroll. An agent
// enrolled for other source roots, for a revoked node, or for a node this
// database does not know is retired (its state directory is renamed, never
// deleted) after checking that its journal holds no unfinished work. It
// returns true when an enrollment token file was written.
func prepareEnrollment(ctx context.Context, s *postgres.Store, layout instance.Layout, roots []sourceRootMapping, out io.Writer) (bool, error) {
	want := make([]string, 0, len(roots))
	for _, r := range roots {
		want = append(want, r.ID)
	}
	sort.Strings(want)
	node, err := layout.AgentNodeID()
	if err != nil {
		return false, err
	}
	if node != "" {
		ns, err := s.NodeStateByID(ctx, node)
		reason := ""
		switch {
		case errors.Is(err, domain.ErrNotFound):
			reason = "its node is unknown to this database"
		case err != nil:
			return false, fmt.Errorf("cannot read the local node: %w", err)
		case ns.Revoked:
			reason = "its node is revoked"
		case strings.Join(ns.SourceRootIDs, ",") != strings.Join(want, ","):
			reason = "the configured source roots changed"
		}
		if reason == "" {
			return false, nil
		}
		if problem := journalProblem(layout); problem != "" {
			return false, fmt.Errorf("the local agent must re-enroll (%s) but its journal %s; inspect %s", reason, problem, layout.AgentDir())
		}
		if err == nil && !ns.Revoked {
			if err := s.RevokeNode(ctx, node); err != nil {
				return false, fmt.Errorf("cannot revoke the previous local node: %w", err)
			}
		}
		retired := fmt.Sprintf("%s.retired-%d", layout.AgentDir(), time.Now().UnixNano())
		if err := os.Rename(layout.AgentDir(), retired); err != nil {
			return false, errors.New("cannot retire the previous agent state directory")
		}
		if err := os.Mkdir(layout.AgentDir(), 0o700); err != nil {
			return false, errors.New("cannot create the agent state directory")
		}
		fmt.Fprintf(out, "re-enrolling the local agent: %s (previous state kept in %s)\n", reason, retired)
	}
	if err := writeEnrollToken(ctx, s, "default", want, defaultEnrollTTL, layout.EnrollToken(), io.Discard); err != nil {
		return false, err
	}
	return true, nil
}

// agentArgv builds the local agent's argv from the config.
func agentArgv(cfg *instance.Config, layout instance.Layout, roots []sourceRootMapping, enroll bool) []string {
	a := cfg.Agent
	name := a.Name
	if name == "" {
		name = "local"
	}
	args := []string{"agent", "--controller", cfg.Origin(), "--state-dir", layout.AgentDir(), "--name", name,
		"--autoscale", "--max-workers", strconv.Itoa(a.MaxWorkers), "--toolchain-path", a.ToolchainPath,
		// A local node takes work even when no analyzer is installed:
		// the tasks of missing tools are recorded as unsupported.
		"--advertise-without-baseline"}
	if a.AnalyzerSlots > 0 {
		args = append(args, "--analyzer-slots", strconv.Itoa(a.AnalyzerSlots))
	}
	if !a.GoBuildCacheEnabled() {
		args = append(args, "--go-build-cache=false")
	} else if a.GoBuildCache != nil && a.GoBuildCache.MaxBytes > 0 {
		args = append(args, "--go-build-cache-max-bytes", strconv.FormatInt(a.GoBuildCache.MaxBytes, 10))
	}
	if enroll {
		args = append(args, "--enroll-token-file", layout.EnrollToken())
	}
	for _, r := range roots {
		args = append(args, "--source-root", r.ID+"="+r.Path)
	}
	// Each project's own choices, as far as the service offers them to its
	// owner, decide whether its source goes to the model and whether its
	// build scripts run, for folders and Git alike. The agent runs on the
	// controller's machine: folders and Git hosts the administrator adds in
	// the web are served without restarting it.
	args = append(args, "--project-analysis-policy", "--controller-sources", "--controller-record", filepath.Join(layout.RunDir(), instance.RoleController+".json"))
	// A project folder must not hold CODEYE's own data, however it was
	// registered.
	args = append(args, "--protected-dir", layout.Root, "--protected-dir", backupDirOf(cfg))
	if cfg.Offline {
		args = append(args, "--offline")
	}
	if cfg.CABundle != "" {
		args = append(args, "--ca-bundle", cfg.CABundle)
	}
	if a.Git != "" {
		args = append(args, "--git", a.Git)
		for _, h := range cfg.GitHosts {
			if github.HostAllowed(h, cfg.Offline, cfg.GitHosts) {
				args = append(args, "--git-host", h)
			}
		}
		args = append(args, "--git-credential-file", github.PlatformCredentialFile(layout.Root))
		// The users' personal tokens (A128): only this agent, on the
		// service's own machine, reads them.
		args = append(args, "--git-user-credential-dir", github.UserCredentialDir(layout.Root))
	}
	if a.Go != "" {
		args = append(args, "--go", a.Go)
	}
	if a.GoModCache != "" {
		args = append(args, "--go-mod-cache", a.GoModCache)
	}
	if a.JavaClasspathCatalog != "" {
		args = append(args, "--java-classpath-catalog", a.JavaClasspathCatalog)
	}
	if t := a.Tests; t != nil {
		if t.GoRun != "" {
			args = append(args, "--test-go-run", t.GoRun)
		}
		if t.GoRace {
			args = append(args, "--test-go-race")
		}
		if t.MavenRepository != "" {
			args = append(args, "--test-maven-repository", t.MavenRepository)
		}
		if t.GradleHome != "" {
			args = append(args, "--test-gradle-home", t.GradleHome)
		}
	}
	// Dependencies are fetched unless the configuration turns that off;
	// each project's own choice still decides for its runs.
	if a.DependenciesEnabled() {
		args = append(args, "--dependency-fetch", "--dependency-cache-dir", a.DependencyCache(layout))
		if d := a.Dependencies; d != nil {
			for _, f := range []struct{ flag, value string }{{"--go-proxy", d.GoProxy}, {"--go-sumdb", d.GoSumDB}, {"--go-private", d.GoPrivate}, {"--go-noproxy", d.GoNoProxy}, {"--go-nosumdb", d.GoNoSumDB}} {
				if f.value != "" {
					args = append(args, f.flag, f.value)
				}
			}
			if d.TimeoutSeconds > 0 {
				args = append(args, "--dependency-timeout", strconv.Itoa(d.TimeoutSeconds)+"s")
			}
			if d.TotalTimeoutSeconds > 0 {
				args = append(args, "--dependency-total-timeout", strconv.Itoa(d.TotalTimeoutSeconds)+"s")
			}
			if d.MaxDownloadBytes > 0 {
				args = append(args, "--dependency-max-bytes", strconv.FormatInt(d.MaxDownloadBytes, 10))
			}
			if d.NpmRegistry != "" {
				args = append(args, "--npm-registry", d.NpmRegistry)
			}
			if d.PipIndexURL != "" {
				args = append(args, "--pip-index-url", d.PipIndexURL)
			}
			if d.MavenRepositoryURL != "" {
				args = append(args, "--maven-repository-url", d.MavenRepositoryURL)
			}
		}
	}
	tools := make([]string, 0, len(a.Tools))
	for t := range a.Tools {
		tools = append(tools, t)
	}
	sort.Strings(tools)
	for _, t := range tools {
		args = append(args, "--"+t, a.Tools[t])
	}
	if a.PythonBothTypeCheckers {
		args = append(args, "--python-both-type-checkers")
	}
	// The model and its credential file (instance_model.go).
	args = append(args, modelAgentArgs(cfg, layout)...)
	limits := cfg.Quota.NodeLimits()
	areas := make([]string, 0, len(limits))
	for area := range limits {
		areas = append(areas, area)
	}
	sort.Strings(areas)
	for _, area := range areas {
		args = append(args, "--storage-quota", area+"="+strconv.FormatInt(limits[area], 10))
	}
	if len(limits) > 0 {
		args = append(args, "--storage-log-dir", layout.LogDir())
	}
	return append(args, cfg.Retention.Args()...)
}

// waitGone polls until r's process is no longer running or d passes.
func waitGone(r *instance.Record, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if r.State() != instance.ProcRunning {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(instanceTimings.poll)
	}
}
