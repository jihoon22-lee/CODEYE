package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// `codeye service watch` (docs/OPERATIONS.md#사용자-서비스, A135) runs from
// the NAME-watch.timer that `codeye service install` writes, about once a
// minute. It looks only at whether the service's processes are alive. When
// they are, it writes nothing and prints one line. When one is not, the
// operator did not stop the service and no other start/stop runs, it asks the
// user manager to start (a failed unit) or reload (an active unit: the
// unit's ExecReload is codeye start, which starts only what is missing) the
// MAIN unit, so the processes end up in that unit's cgroup and not in the
// watch unit's, and records the outcome in the state directory.

// unitState is what systemctl show says about a unit.
type unitState struct {
	Load, Active, Sub, Result string
	// MainStatus is ExecMainStatus: the exit code or the signal number of
	// the unit's last main process (ExecStart for a oneshot unit).
	MainStatus string
}

// userManager asks the systemd user manager (tests replace it).
type userManager interface {
	show(ctx context.Context, unit string) (unitState, error)
	// run is `systemctl --user VERB UNIT`, waiting for the job.
	run(ctx context.Context, verb, unit string) error
}

var watchManager userManager = systemctlManager{}

// watchProbe lists the service processes that are not running (tests
// replace it).
var watchProbe = func(ctx context.Context, cfg *instance.Config, layout instance.Layout) []string {
	return serviceRolesNotRunning(ctx, cfg, layout, true)
}

// watchQuickProbe is the look without the service lock (tests replace it).
var watchQuickProbe = func(ctx context.Context, cfg *instance.Config, layout instance.Layout) []string {
	return serviceRolesNotRunning(ctx, cfg, layout, false)
}

// watchNow is the clock of the watch (tests replace it).
var watchNow = time.Now

// Watch reasons: the one line the watch prints when it does nothing.
const (
	watchRunning            = "running"
	watchUnitMissing        = "unit_missing"
	watchOperatorStopped    = "stopped_by_operator"
	watchUnitStopped        = "unit_stopped"
	watchUnitBusy           = "unit_busy"
	watchStoppedDuringStart = "stopped_during_start"
	watchGaveUp             = "gave_up"
	watchBackingOff         = "backing_off"
	watchRecover            = "recover"
	watchBusy               = "operation_in_progress"
)

// Limits of the automatic recovery.
const (
	// recoveryWindow is the period the attempts are counted in.
	recoveryWindow = time.Hour
	// recoveryMaxFailures: this many failed attempts in a row stop it.
	recoveryMaxFailures = 3
	// recoveryMaxAttempts: this many attempts in the window stop it.
	recoveryMaxAttempts = 6
	// recoveryBackoff is the wait after the first failed attempt; it
	// doubles after each further one.
	recoveryBackoff = 2 * time.Minute
)

// watchObservation is what the watch decides on.
type watchObservation struct {
	unit unitState
	// dead lists the service processes not running (postgres, controller,
	// agent).
	dead []string
	log  instance.ServiceRecoveryLog
	now  time.Time
}

// watchDecision: action is "" (nothing), start_unit or reload_unit; giveUp is
// set when the watch stops trying now.
type watchDecision struct {
	action string
	reason string
	giveUp *instance.RecoveryGiveUp
}

// decideWatch is the decision table of the watch.
func decideWatch(o watchObservation) watchDecision {
	if o.unit.Load != "loaded" {
		return watchDecision{reason: watchUnitMissing}
	}
	if len(o.dead) == 0 {
		return watchDecision{reason: watchRunning}
	}
	if o.log.OperatorStop != nil {
		return watchDecision{reason: watchOperatorStopped}
	}
	var action string
	switch o.unit.Active {
	case "inactive":
		// systemctl stop (or never started): the operator's choice.
		return watchDecision{reason: watchUnitStopped}
	case "failed":
		if o.unit.Result == "signal" && o.unit.MainStatus == "15" {
			// A stop during the start kills ExecStart with SIGTERM and the
			// unit ends failed (signal) without running ExecStop. Another
			// signal (SIGKILL from the OOM killer under OOMPolicy=continue)
			// is not the operator's.
			return watchDecision{reason: watchStoppedDuringStart}
		}
		action = instance.RecoveryStartUnit
	case "active":
		action = instance.RecoveryReloadUnit
	default:
		// activating, deactivating, reloading: systemd is at work.
		return watchDecision{reason: watchUnitBusy}
	}
	if o.log.GaveUp != nil {
		return watchDecision{reason: watchGaveUp}
	}
	attempts := countedAttempts(o.log, o.now)
	if len(attempts) >= recoveryMaxAttempts {
		return watchDecision{reason: watchGaveUp, giveUp: &instance.RecoveryGiveUp{At: o.now.UTC(), Reason: instance.GiveUpTooFrequent, Attempts: len(attempts)}}
	}
	failures := 0
	for _, a := range attempts {
		if a.Outcome != instance.RecoveryFailed && a.Outcome != instance.RecoveryInterrupted {
			break
		}
		failures++
	}
	if failures >= recoveryMaxFailures {
		return watchDecision{reason: watchGaveUp, giveUp: &instance.RecoveryGiveUp{At: o.now.UTC(), Reason: instance.GiveUpRepeatedFailures, Attempts: len(attempts)}}
	}
	if failures > 0 {
		last := attempts[0].NoticedAt
		if attempts[0].FinishedAt != nil {
			last = *attempts[0].FinishedAt
		}
		if o.now.Sub(last) < recoveryBackoff<<(failures-1) {
			return watchDecision{reason: watchBackingOff}
		}
	}
	return watchDecision{action: action, reason: watchRecover}
}

// liftExpiredGiveUp ends a give-up for too frequent recoveries an hour
// after it (the window is empty by then), so a service that keeps coming
// back is tried again at most recoveryMaxAttempts times an hour. A give-up
// for repeated failures stays until the watch sees the service running.
func liftExpiredGiveUp(log *instance.ServiceRecoveryLog, now time.Time) bool {
	if log.GaveUp == nil || log.GaveUp.Reason != instance.GiveUpTooFrequent || now.Sub(log.GaveUp.At) < recoveryWindow {
		return false
	}
	at := now.UTC()
	log.GaveUp, log.CountFrom = nil, &at
	return true
}

// countedAttempts are the recoveries (newest first) noticed within the window
// and after the record's count_from.
func countedAttempts(log instance.ServiceRecoveryLog, now time.Time) []instance.ServiceRecovery {
	var out []instance.ServiceRecovery
	for _, r := range log.Recoveries {
		if now.Sub(r.NoticedAt) > recoveryWindow || (log.CountFrom != nil && !r.NoticedAt.After(*log.CountFrom)) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// The watch's own bounded waits. The watch unit's TimeoutStartSec
// (watchUnitTimeoutSeconds) must cover their worst-case sum.
const (
	// watchShowTimeout bounds one systemctl show; the watch asks at most
	// twice (before and under the service lock).
	watchShowTimeout = 30 * time.Second
	// watchProbeTimeout bounds the PostgreSQL state read of one probe; the
	// watch probes at most three times (without the lock, under it, after the
	// request). The rest of a probe (process records, a 0.5 s listen dial)
	// is covered by watchProbeSlack.
	watchProbeTimeout = 30 * time.Second
	watchProbeSlack   = 5 * time.Second
	// watchRunTimeout bounds the systemctl start/reload: the main unit's
	// start budget and a minute.
	watchRunTimeout = time.Duration(unitStartTimeoutSeconds+60) * time.Second
	// watchLockWait bounds the wait for the service lock after the request
	// (systemctl returns when the job ended, so it is normally free at once).
	watchLockWait = 30 * time.Second
)

// watchUnitTimeoutSeconds is the watch unit's TimeoutStartSec: 2 shows (60 s)
// + 3 probes (3 × 35 s = 105 s) + the request (360 s) + the lock wait (30 s)
// = 555 s, and 45 s for the record writes and the process start = 600 s.
const watchUnitTimeoutSeconds = 600

// watchWorstCase is the sum the comment above spells out (a test keeps the
// two in step).
const watchWorstCase = 2*watchShowTimeout + 3*(watchProbeTimeout+watchProbeSlack) + watchRunTimeout + watchLockWait

func cmdServiceWatch(ctx context.Context, name, config string, out, stderr io.Writer) int {
	cfg, layout, ok := loadInstanceConfig("service watch", []string{"--config", config}, stderr, nil)
	if !ok {
		return 2
	}
	unit := name + ".service"
	// One watch at a time: a second one (by hand while the timer's waits
	// inside systemctl) must not finish the first one's live request.
	releaseWatch, err := layout.WatchLock()
	if errors.Is(err, instance.ErrBusy) {
		fmt.Fprintln(out, "service watch: another watch is running")
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "service watch:", err)
		return 1
	}
	defer releaseWatch()
	// Everything up to the decision that something must be done is read
	// without the service lock, so the steady states (running, stopped by
	// the operator, unit stopped) never make a codeye up, start, stop or
	// backup starting in the same instant fail with the lock busy.
	log, err := layout.ReadServiceRecovery()
	if err != nil {
		// It may hold the operator's stop: do nothing until codeye start,
		// up or stop rewrites it.
		fmt.Fprintln(stderr, "service watch: not recovering:", err, "(codeye start, up or stop rewrites it)")
		return 1
	}
	state, err := watchManager.show(ctx, unit)
	if err != nil {
		fmt.Fprintln(stderr, "service watch: cannot read the state of", unit+":", err)
		return 1
	}
	pending := len(log.Recoveries) > 0 && log.Recoveries[0].Outcome == instance.RecoveryInProgress
	switch {
	case state.Load != "loaded":
		fmt.Fprintln(out, "service watch:", watchUnitMissing)
		return 0
	case state.Active == "inactive" && !pending:
		fmt.Fprintln(out, "service watch:", watchUnitStopped)
		return 0
	case log.OperatorStop != nil && !pending:
		fmt.Fprintln(out, "service watch:", watchOperatorStopped)
		return 0
	}
	if !pending && log.GaveUp == nil && len(watchQuickProbe(ctx, cfg, layout)) == 0 {
		fmt.Fprintln(out, "service watch:", watchRunning)
		return 0
	}
	// Something looks dead, or the record needs finishing: under the lock.
	unlock, err := layout.Lock()
	if errors.Is(err, instance.ErrBusy) {
		fmt.Fprintln(out, "service watch:", watchBusy)
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	locked := true
	defer func() {
		if locked {
			unlock()
		}
	}()
	if log, err = layout.ReadServiceRecovery(); err != nil {
		fmt.Fprintln(stderr, "service watch: not recovering:", err, "(codeye start, up or stop rewrites it)")
		return 1
	}
	// The unit first, then the processes: a start that finished in between
	// shows as running and is not recovered again.
	if state, err = watchManager.show(ctx, unit); err != nil {
		fmt.Fprintln(stderr, "service watch: cannot read the state of", unit+":", err)
		return 1
	}
	now := watchNow()
	dead := watchProbe(ctx, cfg, layout)
	changed := false
	// A recovery whose watch ended before it looked again is finished now
	// (this watch holds the watch lock, so no other watch waits for it).
	if len(log.Recoveries) > 0 && log.Recoveries[0].Outcome == instance.RecoveryInProgress {
		r := &log.Recoveries[0]
		at := now.UTC()
		r.FinishedAt = &at
		if len(dead) == 0 {
			r.Outcome, r.RunningAgainAt, r.Detail = instance.RecoveryRecovered, &at, "confirmed by the next check"
		} else {
			r.Outcome, r.Detail = instance.RecoveryInterrupted, "the check after the request did not finish; not running: "+strings.Join(dead, ", ")
		}
		log.Request = nil
		changed = true
	}
	if liftExpiredGiveUp(&log, now) {
		changed = true
	}
	// Running again after the watch gave up: the operator fixed it. Earlier
	// attempts no longer count.
	if len(dead) == 0 && log.GaveUp != nil {
		at := now.UTC()
		log.GaveUp, log.CountFrom = nil, &at
		changed = true
	}
	d := decideWatch(watchObservation{unit: state, dead: dead, log: log, now: now})
	if d.giveUp != nil {
		log.GaveUp = d.giveUp
		changed = true
	}
	if d.action == "" {
		if changed {
			if err := layout.WriteServiceRecovery(log); err != nil {
				fmt.Fprintln(stderr, "service watch: cannot write the recovery record:", err)
			}
		}
		line := "service watch: " + d.reason
		if len(dead) > 0 {
			line += "; not running: " + strings.Join(dead, ", ")
		}
		if d.giveUp != nil {
			line += " (" + d.giveUp.Reason + "; start the unit after fixing the cause: systemctl --user start " + unit + ")"
		}
		fmt.Fprintln(out, line)
		return 0
	}
	found := append([]string{}, dead...)
	entry := instance.ServiceRecovery{NoticedAt: now.UTC(), Found: found, Action: d.action, Outcome: instance.RecoveryInProgress}
	if state.Active == "failed" {
		entry.Found = append([]string{instance.FoundUnitFailed}, found...)
		entry.UnitResult = state.Result
	}
	log.Recoveries = append([]instance.ServiceRecovery{entry}, log.Recoveries...)
	// The unit's codeye start reads this to know the watch asked: it then
	// refuses to start over an operator's stop and never removes it.
	log.Request = watchRequest(d.action, now)
	if err := layout.WriteServiceRecovery(log); err != nil {
		// Without a record the attempt would not count toward the limits.
		fmt.Fprintln(stderr, "service watch: cannot write the recovery record; not recovering:", err)
		return 1
	}
	// codeye start (ExecStart or ExecReload) takes the service lock.
	unlock()
	locked = false
	verb := "start"
	if d.action == instance.RecoveryReloadUnit {
		verb = "reload"
	}
	fmt.Fprintf(out, "service watch: not running: %s; systemctl --user %s %s\n", strings.Join(entry.Found, ", "), verb, unit)
	runCtx, cancel := context.WithTimeout(ctx, watchRunTimeout)
	runErr := watchManager.run(runCtx, verb, unit)
	cancel()
	deadline := time.Now().Add(watchLockWait)
	for {
		unlock, err = layout.Lock()
		if err == nil {
			locked = true
			break
		}
		if !errors.Is(err, instance.ErrBusy) || time.Now().After(deadline) {
			// The next watch finishes the in_progress record.
			fmt.Fprintln(stderr, "service watch: cannot take the service lock to record the outcome:", err)
			return 1
		}
		time.Sleep(time.Second)
	}
	after := watchProbe(ctx, cfg, layout)
	log, err = layout.ReadServiceRecovery()
	if err != nil {
		fmt.Fprintln(stderr, "service watch:", err)
		return 1
	}
	log.Request = nil
	i := -1
	for k := range log.Recoveries {
		if log.Recoveries[k].NoticedAt.Equal(entry.NoticedAt) && log.Recoveries[k].Outcome == instance.RecoveryInProgress {
			i = k
			break
		}
	}
	if i < 0 {
		log.Recoveries = append([]instance.ServiceRecovery{entry}, log.Recoveries...)
		i = 0
	}
	r := &log.Recoveries[i]
	at := watchNow().UTC()
	r.FinishedAt = &at
	switch {
	case len(after) == 0:
		r.Outcome, r.RunningAgainAt = instance.RecoveryRecovered, &at
		if runErr != nil {
			r.Detail = "systemctl --user " + verb + " reported: " + runErr.Error()
		}
	default:
		r.Outcome = instance.RecoveryFailed
		r.Detail = "still not running: " + strings.Join(after, ", ")
		if log.OperatorStop != nil {
			r.Detail = "the operator stopped the service during the request; " + r.Detail
		}
		if runErr != nil {
			r.Detail = "systemctl --user " + verb + " failed (" + runErr.Error() + "); " + r.Detail
		}
	}
	if err := layout.WriteServiceRecovery(log); err != nil {
		fmt.Fprintln(stderr, "service watch: cannot write the recovery record:", err)
		return 1
	}
	fmt.Fprintf(out, "service watch: %s", r.Outcome)
	if r.Detail != "" {
		fmt.Fprintf(out, " (%s)", r.Detail)
	}
	fmt.Fprintln(out)
	return 0
}

// watchRequest names this watch process for the unit's codeye start (nil
// when its identity cannot be read; the start then counts as the
// operator's, as before the request existed).
var watchRequest = func(action string, now time.Time) *instance.WatchRequest {
	id, err := procid.Read(os.Getpid())
	if err != nil {
		return nil
	}
	return &instance.WatchRequest{PID: os.Getpid(), StartTime: id.StartTime, At: now.UTC(), Action: action}
}

// serviceRolesNotRunning lists the service processes that are not running:
// the managed PostgreSQL (only when its state can be read; an unreadable
// state is not a reason to restart) and the recorded controller and agent.
// locked: the caller holds the service lock (the agent lock is probed only
// then, as codeye status does).
func serviceRolesNotRunning(ctx context.Context, cfg *instance.Config, layout instance.Layout, locked bool) []string {
	var dead []string
	if cfg.Managed() {
		dctx, cancel := context.WithTimeout(ctx, watchProbeTimeout)
		db, err := instanceDatabase(dctx, cfg, layout, dbOptions{notices: io.Discard})
		cancel()
		if err == nil && db.cluster.Bin.Dir != "" && !db.running {
			dead = append(dead, instance.FoundPostgres)
		}
	}
	state := layout.Inspect(probedListen(cfg), locked)
	for _, role := range instance.Roles {
		if !state.Running(role) {
			dead = append(dead, role)
		}
	}
	return dead
}

// systemctlManager is the real user manager.
type systemctlManager struct{}

func (systemctlManager) show(ctx context.Context, unit string) (unitState, error) {
	var buf bytes.Buffer
	if err := systemctlCapture(ctx, &buf, watchShowTimeout, "show", unit, "--property=LoadState,ActiveState,SubState,Result,ExecMainStatus"); err != nil {
		return unitState{}, err
	}
	return parseUnitState(buf.String()), nil
}

func (systemctlManager) run(ctx context.Context, verb, unit string) error {
	var buf bytes.Buffer
	err := systemctlCapture(ctx, &buf, 0, verb, unit)
	if err != nil {
		if msg := strings.TrimSpace(firstLine(buf.String())); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
	}
	return err
}

// parseUnitState reads systemctl show's KEY=VALUE lines.
func parseUnitState(s string) unitState {
	var u unitState
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		switch k {
		case "LoadState":
			u.Load = v
		case "ActiveState":
			u.Active = v
		case "SubState":
			u.Sub = v
		case "Result":
			u.Result = v
		case "ExecMainStatus":
			u.MainStatus = v
		}
	}
	return u
}

// systemctlCapture is systemctl --user ARGS with the output into out; a
// positive timeout bounds it (the caller's context bounds it otherwise).
func systemctlCapture(ctx context.Context, out io.Writer, timeout time.Duration, args ...string) error {
	bin, err := exec.LookPath("systemctl")
	if err != nil {
		return errors.New("systemctl not found")
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, bin, append([]string{"--user"}, args...)...)
	cmd.Env = userManagerEnv()
	// An interrupt at the terminal goes to the codeye command, not to
	// systemctl: a start or stop job the command asked for is waited for.
	ownProcessGroup(cmd)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return errors.New("exit " + strconv.Itoa(exit.ExitCode()))
		}
		return err
	}
	return nil
}

// userManagerEnv is the environment for systemctl --user: without the
// database variables, with XDG_RUNTIME_DIR filled in from the user's runtime
// directory when a shell without a login session lacks it.
func userManagerEnv() []string {
	env := environWithoutDatabase()
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		dir := "/run/user/" + strconv.Itoa(os.Getuid())
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			env = append(env, "XDG_RUNTIME_DIR="+dir)
		}
	}
	return env
}
