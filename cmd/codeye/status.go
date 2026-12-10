package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/quota"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

type areaStatus struct {
	Area       string `json:"area"`
	Bytes      *int64 `json:"bytes"`
	Limit      int64  `json:"limit_bytes"`
	Exceeded   bool   `json:"exceeded"`
	Incomplete bool   `json:"incomplete,omitempty"`
	// Basis is how the enforced value is measured: node_heartbeat (agent
	// walk) or database_accounting (artifact rows); doctor walks the dirs.
	Basis string `json:"basis"`
}

// binaryReport is the codeye binary running the status command.
type binaryReport struct {
	Version    string `json:"version"`
	Executable string `json:"executable,omitempty"`
}

type statusReport struct {
	State string `json:"state"`
	// Binary is this command's own build; a process whose build differs is
	// flagged and is replaced by the next codeye up or start.
	Binary     binaryReport   `json:"binary"`
	Processes  []procReport   `json:"processes"`
	Issues     []string       `json:"issues"`
	Controller map[string]any `json:"controller"`
	Agent      map[string]any `json:"agent"`
	// Database: mode, and for the managed PostgreSQL its state
	// (running, stopped, not_initialized, unavailable), port and version.
	Database map[string]any  `json:"database"`
	InFlight []attemptReport `json:"in_flight"`
	Storage  []areaStatus    `json:"storage"`
	// GitHub is each Git host's platform credential state (never the token);
	// absent when no host has a token source or a stored credential.
	GitHub []instance.GitHubCredentialState `json:"github,omitempty"`
	// TLS is the end date of the served certificate file (tls_cert); absent
	// without one. The running service keeps the certificate it loaded at
	// start, so a renewed file needs a restart.
	TLS *instance.CertificateStatus `json:"tls,omitempty"`
	// SelfRecovery is the record of the service watch (A135): the latest
	// automatic recoveries, the operator's stop mark and whether the watch
	// gave up.
	SelfRecovery *httpapi.SelfRecoveryView `json:"self_recovery"`
	// Upgrade is an unfinished codeye upgrade (its record in
	// run/upgrade.json touched the service and reached no end); absent
	// otherwise.
	Upgrade *upgradeStatus `json:"upgrade,omitempty"`
	// Retention is the configured retention and the latest controller and
	// node sweeps with the project deletions in progress or failed (absent
	// without the database).
	Retention *httpapi.RetentionView `json:"retention,omitempty"`
}

func cmdStatus(ctx context.Context, args []string, out, stderr io.Writer) int {
	var format string
	cfg, layout, ok := loadInstanceConfig("status", args, stderr, func(fs *flag.FlagSet) { fs.StringVar(&format, "format", "text", "") })
	if !ok || (format != "text" && format != "json") {
		return 2
	}
	if err := instance.Supported(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	rep := statusReport{Issues: []string{}, Controller: map[string]any{}, Agent: map[string]any{}, Database: map[string]any{"mode": cfg.Database.Mode}, InFlight: []attemptReport{}, Storage: []areaStatus{}}
	// Probe the agent lock only while no start/stop runs (it takes the lock
	// for an instant).
	probe := false
	if unlock, err := layout.Lock(); err == nil {
		probe = true
		defer unlock()
	} else if errors.Is(err, instance.ErrBusy) {
		rep.Issues = append(rep.Issues, "operation_in_progress")
	}
	state := layout.Inspect(probedListen(cfg), probe)
	rep.Issues = append(rep.Issues, state.Issues...)
	build := buildID()
	rep.Binary.Version = build
	exe, _ := instanceExecutable()
	rep.Binary.Executable = exe
	for _, p := range state.Processes {
		pr := procReport{Role: p.Role, Before: p.State, After: p.State, Action: "none"}
		if p.Record != nil {
			pr.PID = p.Record.PID
			pr.Version, pr.Executable = p.Record.Version, p.Record.Executable
			pr.BinaryChanged = p.State == instance.ProcRunning && (p.Record.Version != build || p.Record.Executable != exe)
		}
		rep.Processes = append(rep.Processes, pr)
	}
	code, ready := httpReady(cfg.Origin())
	rep.Controller["origin"] = cfg.Origin()
	rep.Controller["ready"] = ready
	rep.Controller["http_status"] = code
	healthy := ready && state.Running(instance.RoleController) && state.Running(instance.RoleAgent)
	node, _ := layout.AgentNodeID()
	rep.Agent["node_id"] = node
	var store *postgres.Store
	dctx, dcancel := context.WithTimeout(ctx, 30*time.Second)
	db, dberr := instanceDatabase(dctx, cfg, layout, dbOptions{notices: stderr})
	dcancel()
	if cfg.Managed() {
		switch {
		case dberr != nil:
			rep.Database["postgres"] = "unavailable"
			rep.Database["error"] = dberr.Error()
		case db.cluster.Bin.Dir == "":
			rep.Database["postgres"] = "not_initialized"
		case db.running:
			rep.Database["postgres"] = "running"
			rep.Database["port"] = db.port
		default:
			rep.Database["postgres"] = "stopped"
		}
		if dberr == nil && db.cluster.Bin.Dir != "" {
			rep.Database["version"] = db.cluster.Bin.Version
			rep.Database["bin_dir"] = db.cluster.Bin.Dir
			rep.Database["source"] = db.cluster.Bin.Source
		}
		rep.Database["data_dir"] = layout.PostgresData()
	}
	if os.Getenv("CODEYE_DATABASE_URL") != "" {
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		s, err := openStore(sctx)
		cancel()
		if err == nil {
			store = s
			defer store.Close()
		}
	}
	rep.Controller["database"] = store != nil
	var heartbeatFresh bool
	var nodeExceeded []string
	var artifacts *postgres.ArtifactUsage
	if store != nil {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if node != "" {
			if ns, err := store.NodeStateByID(qctx, node); err == nil {
				heartbeatFresh = ns.Fresh && !ns.Revoked
				nodeExceeded = ns.QuotaExceeded
				rep.Agent["revoked"] = ns.Revoked
				rep.Agent["last_heartbeat_at"] = ns.LastHeartbeatAt
				rep.Agent["heartbeat_fresh"] = ns.Fresh
				rep.Agent["workers"] = ns.Workers
				rep.Agent["storage_quota_exceeded"] = ns.QuotaExceeded
			} else {
				rep.Issues = append(rep.Issues, "node_unknown_to_database")
			}
			if a, err := store.NodeAttempts(qctx, node, nil); err == nil {
				rep.InFlight = attemptReports(a)
			}
		}
		if u, err := store.ArtifactUsage(qctx); err == nil {
			artifacts = &u
		}
		if o, err := store.RetentionOverview(qctx); err == nil {
			v := httpapi.ViewRetention(o)
			r := cfg.Retention.Effective()
			v.Mode, v.EverySeconds, v.OlderThanSeconds = r.Mode, int64(r.EveryHours)*3600, int64(r.OlderThanDays)*86400
			rep.Retention = &v
		}
	} else {
		rep.Issues = append(rep.Issues, "database_unavailable")
	}
	healthy = healthy && heartbeatFresh
	rep.GitHub = instance.GitHubCredentialStates(cfg)
	rep.TLS = instance.CertificateExpiry(cfg, time.Now())
	if issue := tlsIssue(rep.TLS); issue != "" {
		rep.Issues = append(rep.Issues, issue)
	}
	if up := unfinishedUpgrade(layout, runningExecutables(state)); up != nil {
		rep.Upgrade = up
		if issue := upgradeIssue(up); issue != "" {
			rep.Issues = append(rep.Issues, issue)
		}
	}
	sr := httpapi.SelfRecoveryOf(layout.Root)
	rep.SelfRecovery = &sr
	rep.Issues = append(rep.Issues, recoveryIssues(sr, healthy && len(state.Issues) == 0)...)
	l := quota.Layout{AgentStateDir: layout.AgentDir(), GoModCache: cfg.Agent.GoModCache, DependencyCache: cfg.Agent.DependencyCache(layout), LogDir: layout.LogDir()}
	for _, area := range quota.NodeAreas {
		as := areaStatus{Area: area, Limit: cfg.Quota.Limit(area), Basis: "node_heartbeat"}
		if u, err := quota.Measure(l, area); err == nil {
			b := u.Bytes
			as.Bytes, as.Incomplete = &b, u.Incomplete
		}
		for _, e := range nodeExceeded {
			as.Exceeded = as.Exceeded || e == area
		}
		rep.Storage = append(rep.Storage, as)
	}
	as := areaStatus{Area: quota.Artifacts, Limit: cfg.Quota.ArtifactsBytes, Basis: "database_accounting"}
	if artifacts != nil {
		b := artifacts.Bytes
		as.Bytes = &b
		as.Exceeded = artifacts.Quota != nil && artifacts.Bytes >= *artifacts.Quota
	}
	rep.Storage = append(rep.Storage, as)
	sort.Strings(rep.Issues)
	switch {
	case healthy && len(state.Issues) == 0:
		rep.State = "running"
	case !state.Running(instance.RoleController) && !state.Running(instance.RoleAgent) && len(state.Issues) == 0:
		rep.State = "stopped"
	default:
		rep.State = "degraded"
	}
	if format == "json" {
		printJSON(out, rep)
	} else {
		fmt.Fprintln(out, "state:", rep.State)
		fmt.Fprintf(out, "binary %s %s\n", rep.Binary.Version, rep.Binary.Executable)
		for _, p := range rep.Processes {
			fmt.Fprintf(out, "%-10s %-12s pid=%d", p.Role, p.After, p.PID)
			if p.Executable != "" {
				fmt.Fprintf(out, " version=%s binary=%s", versionText(p.Version), p.Executable)
			}
			if p.BinaryChanged {
				fmt.Fprint(out, " (differs from this codeye; codeye up restarts it)")
			}
			fmt.Fprintln(out)
		}
		fmt.Fprintf(out, "controller %s ready=%v database=%v\n", cfg.Origin(), ready, store != nil)
		if cfg.Managed() {
			fmt.Fprintf(out, "postgres %v port=%v version=%v data=%s\n", rep.Database["postgres"], rep.Database["port"], rep.Database["version"], layout.PostgresData())
		}
		fmt.Fprintf(out, "agent node=%s heartbeat_fresh=%v workers=%v\n", node, heartbeatFresh, rep.Agent["workers"])
		for _, a := range rep.InFlight {
			fmt.Fprintf(out, "in flight: attempt %s run %s %s cleanup=%s run=%s\n", a.ID, a.RunID, a.Status, a.Cleanup, a.RunStatus)
		}
		for _, s := range rep.Storage {
			used := "unmeasured"
			if s.Bytes != nil {
				used = strconv.FormatInt(*s.Bytes, 10)
			}
			fmt.Fprintf(out, "storage %-10s %s bytes limit=%d exceeded=%v (%s)\n", s.Area, used, s.Limit, s.Exceeded, s.Basis)
		}
		if r := rep.Retention; r != nil {
			writeRetentionText(out, *r)
		}
		if rep.TLS != nil {
			prefix := "tls "
			if rep.TLS.State != instance.CertValid {
				prefix = "tls WARNING: "
			}
			fmt.Fprintln(out, prefix+rep.TLS.Text())
		}
		if rep.SelfRecovery != nil {
			writeSelfRecoveryText(out, *rep.SelfRecovery)
		}
		if up := rep.Upgrade; up != nil && up.PreviousRuns {
			fmt.Fprintf(out, "upgrade: an earlier upgrade to %s ended in phase %s at %s; the previous release %s runs again, so the next upgrade starts over (log %s)\n",
				up.To, up.Phase, up.UpdatedAt.Local().Format(time.RFC3339), up.From, up.Log)
		} else if up != nil && up.Phase == phaseChecksFailed {
			fmt.Fprintf(out, "upgrade WARNING: %s runs, but the checks after the switch %s failed at %s (see %s); run %s upgrade again to repeat them, or %s upgrade --accept-checks once you judged them (schema and reports_after cannot be accepted; backup %s)\n",
				up.To, strings.Join(up.FailedChecks, ", "), up.UpdatedAt.Local().Format(time.RFC3339), up.Log, up.To, up.To, up.Backup)
		} else if up != nil && up.Phase == phaseRestoreIncomplete {
			fmt.Fprintf(out, "upgrade WARNING: the upgrade to %s did not stop the previous release, and bringing it back under its unit and the service watch did not hold at %s: %s (log %s)\n",
				up.To, up.UpdatedAt.Local().Format(time.RFC3339), strings.Join(up.Problems, "; "), up.Log)
		} else if up != nil {
			fmt.Fprintf(out, "upgrade WARNING: the upgrade from %s to %s stopped in phase %s at %s; run %s upgrade again to finish it (backup %s, log %s)\n",
				up.From, up.To, up.Phase, up.UpdatedAt.Local().Format(time.RFC3339), up.To, up.Backup, up.Log)
		}
		for _, g := range rep.GitHub {
			line := fmt.Sprintf("github %s %s (%s)", g.Host, g.State, g.Source)
			if g.Reason != "" {
				line += " " + g.Reason
			}
			if g.TokenFile != "" {
				line += " token_file=" + g.TokenFile
			}
			if g.ConfigSource != "" {
				line += " config_replaces_at_start=" + g.ConfigSource
			}
			fmt.Fprintln(out, line)
		}
		for _, i := range rep.Issues {
			fmt.Fprintln(out, "issue:", i)
		}
	}
	if rep.State == "degraded" {
		return 1
	}
	return 0
}

// writeRetentionText prints the retention lines of `codeye status`.
func writeRetentionText(out io.Writer, r httpapi.RetentionView) {
	fmt.Fprintf(out, "retention mode=%s every=%dh older_than=%dd\n", r.Mode, r.EverySeconds/3600, r.OlderThanSeconds/86400)
	sweep := func(label string, s *httpapi.SweepView) {
		if s == nil {
			fmt.Fprintf(out, "retention %s: no sweep yet\n", label)
			return
		}
		outcome := "running"
		if s.Outcome != nil {
			outcome = *s.Outcome
		}
		if s.Reason != nil {
			outcome += " (" + *s.Reason + ")"
		}
		fmt.Fprintf(out, "retention %s: %s %s at %s, candidates=%d (%d bytes) removed=%d (%d bytes) failed=%d more=%v\n", label, s.Mode, outcome,
			s.StartedAt.Format(time.RFC3339), s.Candidates, s.CandidateBytes, s.Removed, s.RemovedBytes, s.Failed, s.More)
		// Attempts on a node that wait for the operator keep their working
		// copies; after the operator's confirmation reached the node the copies
		// are released and the reason is operator_confirmed (A110).
		d := s.Detail
		if d["attempts_awaiting_operator"]+d["attempts_operator_confirmed"] > 0 {
			fmt.Fprintf(out, "retention %s: attempts awaiting_operator=%d operator_confirmed=%d, released(operator_confirmed) workspace=%d snapshot=%d retired_agent=%d, kept(awaiting_operator) workspace=%d snapshot=%d retired_agent=%d\n", label,
				d["attempts_awaiting_operator"], d["attempts_operator_confirmed"],
				d["workspace_operator_confirmed"], d["snapshot_operator_confirmed"], d["retired_agent_operator_confirmed"],
				d["workspace_kept_awaiting_operator"], d["snapshot_kept_awaiting_operator"], d["retired_agent_kept_awaiting_operator"])
		}
	}
	sweep("controller", r.Controller)
	for i := range r.Nodes {
		n := r.Nodes[i]
		name := "node"
		if n.NodeName != nil {
			name = "node " + *n.NodeName
		}
		sweep(name, &n)
	}
	if r.OperatorRecoveriesOpen > 0 {
		fmt.Fprintf(out, "operator recoveries not acknowledged by their node: %d (codeye run status RUN_ID)\n", r.OperatorRecoveriesOpen)
		for _, o := range r.OperatorRecoveries {
			fmt.Fprintf(out, "  run %s attempt %s: %s\n", o.RunID, o.AttemptID, recoveryStateText(o.NodeState, o.NodeCode, o.Verification, o.ProcessesAlive))
		}
	}
	if r.FilesQueued+r.FilesFailed > 0 {
		fmt.Fprintf(out, "retention files waiting=%d failing=%d\n", r.FilesQueued, r.FilesFailed)
	}
	if r.DeletionsRunning+r.DeletionsFailed > 0 {
		fmt.Fprintf(out, "project deletions running=%d failed=%d\n", r.DeletionsRunning, r.DeletionsFailed)
	}
}

// tlsIssue is the status issue of the served certificate ("" when valid or
// when the service has no certificate file). It never makes the state
// degraded: the service still answers.
func tlsIssue(c *instance.CertificateStatus) string {
	if c == nil {
		return ""
	}
	switch c.State {
	case instance.CertExpiring:
		return "tls_certificate_expiring"
	case instance.CertExpired:
		return "tls_certificate_expired"
	case instance.CertUnreadable:
		return "tls_certificate_unreadable"
	}
	return ""
}

// recoveryIssues are the status issues of the watch record: it gave up, or
// the newest recovery did not bring the service back and the service is not
// running now (an operator who started it by hand clears the issue).
func recoveryIssues(log httpapi.SelfRecoveryView, running bool) []string {
	var issues []string
	if log.RecordUnreadable {
		issues = append(issues, "service_recovery_record_unreadable")
	}
	if log.OperatorStop != nil {
		// Stopped on purpose: the watch does nothing, so an earlier failure
		// or giving up is no longer something to act on.
		return issues
	}
	if log.GaveUp != nil {
		issues = append(issues, "service_recovery_stopped")
	}
	if len(log.Recoveries) > 0 && !running {
		switch log.Recoveries[0].Outcome {
		case instance.RecoveryFailed, instance.RecoveryInterrupted:
			issues = append(issues, "service_recovery_failed")
		}
	}
	return issues
}

// maxRecoveryLines bounds the recoveries `codeye status` prints as text (the
// JSON has the whole record).
const maxRecoveryLines = 5

// writeSelfRecoveryText prints the watch record lines of `codeye status`.
func writeSelfRecoveryText(out io.Writer, log httpapi.SelfRecoveryView) {
	if log.RecordUnreadable {
		fmt.Fprintln(out, "automatic recovery WARNING: the record", "run/service-recovery.json", "cannot be read")
	}
	if s := log.OperatorStop; s != nil {
		fmt.Fprintf(out, "automatic recovery: off, stopped by the operator (%s) at %s; codeye start or up turns it on\n", s.By, s.At.Local().Format(time.RFC3339))
	}
	if g := log.GaveUp; g != nil {
		fmt.Fprintf(out, "automatic recovery WARNING: stopped trying at %s (%s, %d attempts within an hour); fix the cause, then systemctl --user start the unit\n", g.At.Local().Format(time.RFC3339), g.Reason, g.Attempts)
	}
	for i, r := range log.Recoveries {
		if i == maxRecoveryLines {
			fmt.Fprintf(out, "recovery: %d earlier (codeye status --format json)\n", len(log.Recoveries)-i)
			break
		}
		prefix := "recovery"
		if r.Outcome != instance.RecoveryRecovered {
			prefix = "recovery WARNING"
		}
		line := fmt.Sprintf("%s: noticed %s not running: %s", prefix, r.NoticedAt.Local().Format(time.RFC3339), strings.Join(r.Found, ", "))
		if r.UnitResult != "" {
			line += " (unit result " + r.UnitResult + ")"
		}
		line += "; " + r.Action + " " + r.Outcome
		if r.RunningAgainAt != nil {
			line += ", running again at " + r.RunningAgainAt.Local().Format(time.RFC3339)
		}
		if r.Detail != "" {
			line += " (" + r.Detail + ")"
		}
		fmt.Fprintln(out, line)
	}
}

// upgradeStatus is the unfinished upgrade codeye status reports.
type upgradeStatus struct {
	Phase     string    `json:"phase"`
	UpdatedAt time.Time `json:"updated_at"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Backup    string    `json:"backup_set"`
	// Log is the upgrade's own log of its steps.
	Log string `json:"log"`
	// FailedChecks are the checks after the switch that failed
	// (checks_failed); Problems what is still wrong (restore_incomplete).
	FailedChecks []string `json:"failed_checks,omitempty"`
	Problems     []string `json:"problems,omitempty"`
	// PreviousRuns: the record's previous release runs in full again; the
	// record is shown, no issue is raised.
	PreviousRuns bool `json:"previous_release_runs"`
}

// upgradeIssue is the status issue of an upgrade record ("" for none).
func upgradeIssue(up *upgradeStatus) string {
	switch {
	case up.PreviousRuns:
		// The operator runs the previous release again; the next upgrade
		// starts over, so the record is information only.
		return ""
	case up.Phase == phaseChecksFailed:
		return "upgrade_checks_failed"
	case up.Phase == phaseRestoreIncomplete:
		return "upgrade_restore_incomplete"
	}
	return "upgrade_unfinished"
}

// runningExecutables are the executables of the running controller and
// agent, by role.
func runningExecutables(state instance.Consistency) map[string]string {
	out := map[string]string{}
	for _, p := range state.Processes {
		if p.State == instance.ProcRunning && p.Record != nil {
			out[p.Role] = p.Record.Executable
		}
	}
	return out
}

// unfinishedUpgrade reads run/upgrade.json: an upgrade that touched the
// service and reached no end (it was interrupted, or it failed and left the
// service as its output said) or whose checks after the switch failed, nil
// otherwise.
func unfinishedUpgrade(layout instance.Layout, running map[string]string) *upgradeStatus {
	raw, err := os.ReadFile(filepath.Join(layout.RunDir(), upgradeRecordFile))
	if err != nil {
		return nil
	}
	var r upgradeRecord
	if json.Unmarshal(raw, &r) != nil || (!upgradeUnfinished(r.Phase) && r.Phase != phaseChecksFailed && r.Phase != phaseRestoreIncomplete) {
		return nil
	}
	at := r.UpdatedAt
	if at.IsZero() {
		at = r.StartedAt
	}
	log := ""
	if r.Dir != "" {
		log = filepath.Join(r.Dir, "logs", "upgrade.log")
	}
	from := r.From.Executable
	// A restore that did not hold is reported although the previous release
	// runs: it runs without the unit and the watch looking after it.
	previous := r.Phase != phaseRestoreIncomplete && from != "" && from != r.To.Executable &&
		running[instance.RoleController] == from && running[instance.RoleAgent] == from
	return &upgradeStatus{Phase: r.Phase, UpdatedAt: at, From: from, To: r.To.Executable, Backup: r.Backup, Log: log,
		FailedChecks: r.FailedChecks, Problems: r.Problems, PreviousRuns: previous}
}
