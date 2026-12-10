package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// TC-1110: the main unit reloads with codeye start and keeps running when the
// kernel kills one of its processes for memory; the watch pair runs codeye
// service watch about once a minute, with a start budget above the main
// unit's, and every file carries the codeye marker.
func TestServiceWatchUnitTexts(t *testing.T) {
	unit := serviceUnit("/opt/co deye/codeye", "/c/config.json", "/bin", time.Minute)
	for _, want := range []string{`ExecReload="/opt/co deye/codeye" start --config "/c/config.json" --requested-by-watch` + "\n", "OOMPolicy=continue\n",
		`ExecStart="/opt/co deye/codeye" start --config "/c/config.json"` + "\n"} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit lacks %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "Restart=") {
		t.Error("the main unit must not restart by itself: the watch records every recovery")
	}
	watch := watchServiceUnit("/opt/co deye/codeye", "/c/con%fig.json", "/p$x", "codeye-two")
	for _, want := range []string{
		unitMarker, "Type=oneshot\n",
		`ExecStart="/opt/co deye/codeye" service watch --config "/c/con%%fig.json" --name codeye-two` + "\n",
		`Environment="PATH=/p$x"` + "\n",
		"TimeoutStartSec=" + strconv.Itoa(watchUnitTimeoutSeconds) + "\n",
	} {
		if !strings.HasPrefix(watch, unitMarker) || !strings.Contains(watch, want) {
			t.Errorf("watch service lacks %q:\n%s", want, watch)
		}
	}
	// "$" has no special meaning in Environment= (systemd.exec(5)) but is
	// expanded in command lines: only the latter doubles it.
	main := serviceUnit("/x$y/codeye", "/c$d.json", "/p$x:/q%r", time.Minute)
	if !strings.Contains(main, `Environment="PATH=/p$x:/q%%r"`+"\n") || !strings.Contains(main, `ExecStart="/x$$y/codeye" start --config "/c$$d.json"`) {
		t.Errorf("escaping:\n%s", main)
	}
	// The watch unit's start budget covers the watch's own bounded waits.
	if time.Duration(watchUnitTimeoutSeconds)*time.Second < watchWorstCase+30*time.Second {
		t.Errorf("TimeoutStartSec %d s does not cover the worst case %s", watchUnitTimeoutSeconds, watchWorstCase)
	}
	if strings.Contains(watch, "RemainAfterExit") {
		t.Error("the watch service must end after each run so the timer starts it again")
	}
	timer := watchTimerUnit("codeye-two")
	for _, want := range []string{unitMarker, "OnStartupSec=1min\n", "OnUnitActiveSec=1min\n", "Unit=codeye-two-watch.service\n", "WantedBy=timers.target\n"} {
		if !strings.Contains(timer, want) {
			t.Errorf("timer lacks %q:\n%s", want, timer)
		}
	}
}

// TC-1111: install writes the three files (replacing an older codeye unit
// without the watch), refuses to replace a file codeye did not write, print
// shows all three, and uninstall removes them.
func TestServiceInstallWritesTheWatchPair(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd user units are Linux only")
	}
	home, base := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("PATH", t.TempDir()) // no systemctl: the file work only
	cfg := writeWatchConfig(t, base)
	dir := filepath.Join(home, "systemd", "user")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A unit an older codeye wrote: no ExecReload, no watch pair.
	old := strings.Replace(serviceUnit("/old/codeye", cfg, "/bin", time.Minute), "OOMPolicy=continue\n", "", 1)
	old = strings.Replace(old, `ExecReload="/old/codeye" start --config "`+cfg+`"`+"\n", "", 1)
	if err := os.WriteFile(filepath.Join(dir, "codeye.service"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var out, errb bytes.Buffer
	if code := run(ctx, []string{"service", "print", "--config", cfg}, &out, &errb); code != 0 {
		t.Fatalf("print: %d %s", code, errb.String())
	}
	for _, want := range []string{"# --- codeye.service", "# --- codeye-watch.service", "# --- codeye-watch.timer", "service watch --config"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("print lacks %q", want)
		}
	}
	out.Reset()
	if code := run(ctx, []string{"service", "install", "--config", cfg}, &out, &errb); code != 0 {
		t.Fatalf("install: %d %s", code, errb.String())
	}
	for _, f := range serviceUnitFiles("codeye") {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil || !strings.HasPrefix(string(b), unitMarker) {
			t.Fatalf("%s: %v", f, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "codeye.service")); !strings.Contains(string(b), "ExecReload=") || !strings.Contains(string(b), "OOMPolicy=continue") {
		t.Fatalf("the older unit was not upgraded:\n%s", b)
	}
	if !strings.Contains(out.String(), "warning: the installed unit") || !strings.Contains(out.String(), "enable --now codeye-watch.timer") {
		t.Errorf("install output:\n%s", out.String())
	}
	// A foreign watch timer: nothing is written.
	foreign := filepath.Join(dir, "other-watch.timer")
	if err := os.WriteFile(foreign, []byte("[Timer]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(ctx, []string{"service", "install", "--config", cfg, "--name", "other"}, &out, &errb); code != 1 {
		t.Fatalf("foreign timer: exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "other.service")); !os.IsNotExist(err) {
		t.Fatal("install wrote a unit next to a foreign timer")
	}
	out.Reset()
	if code := run(ctx, []string{"service", "uninstall"}, &out, &errb); code != 0 {
		t.Fatalf("uninstall: %d %s", code, errb.String())
	}
	for _, f := range serviceUnitFiles("codeye") {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Errorf("%s kept", f)
		}
	}
}

// TC-1112: the watch's decision table.
func TestDecideWatch(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	active := unitState{Load: "loaded", Active: "active", Sub: "exited", Result: "success"}
	failed := unitState{Load: "loaded", Active: "failed", Sub: "failed", Result: "oom-kill"}
	at := func(ago time.Duration) *time.Time { x := now.Add(-ago); return &x }
	attempt := func(ago time.Duration, outcome string) instance.ServiceRecovery {
		return instance.ServiceRecovery{NoticedAt: now.Add(-ago), FinishedAt: at(ago - 10*time.Second), Outcome: outcome}
	}
	attempts := func(rs ...instance.ServiceRecovery) instance.ServiceRecoveryLog {
		return instance.ServiceRecoveryLog{Recoveries: rs}
	}
	cases := []struct {
		name   string
		unit   unitState
		dead   []string
		log    instance.ServiceRecoveryLog
		action string
		reason string
		giveUp string
	}{
		{"running", active, nil, attempts(), "", watchRunning, ""},
		{"running though the unit failed (started by hand)", failed, nil, attempts(), "", watchRunning, ""},
		{"failed unit after the OOM kill", failed, []string{"postgres", "controller", "agent"}, attempts(), instance.RecoveryStartUnit, watchRecover, ""},
		{"failed unit after a failed start", unitState{Load: "loaded", Active: "failed", Result: "exit-code"}, []string{"controller", "agent"}, attempts(), instance.RecoveryStartUnit, watchRecover, ""},
		{"dead process in an active unit", active, []string{"agent"}, attempts(), instance.RecoveryReloadUnit, watchRecover, ""},
		{"dead PostgreSQL in an active unit", active, []string{"postgres"}, attempts(), instance.RecoveryReloadUnit, watchRecover, ""},
		{"stopped by codeye stop", active, []string{"controller", "agent"}, instance.ServiceRecoveryLog{OperatorStop: &instance.OperatorStop{At: now, By: instance.StoppedByCommand}}, "", watchOperatorStopped, ""},
		{"stopped by systemctl stop", unitState{Load: "loaded", Active: "inactive", Result: "success"}, []string{"controller", "agent"}, attempts(), "", watchUnitStopped, ""},
		{"stopped during the start (SIGTERM)", unitState{Load: "loaded", Active: "failed", Result: "signal", MainStatus: "15"}, []string{"controller", "agent"}, attempts(), "", watchStoppedDuringStart, ""},
		{"start killed for memory (SIGKILL)", unitState{Load: "loaded", Active: "failed", Result: "signal", MainStatus: "9"}, []string{"controller", "agent"}, attempts(), instance.RecoveryStartUnit, watchRecover, ""},
		{"starting", unitState{Load: "loaded", Active: "activating"}, []string{"agent"}, attempts(), "", watchUnitBusy, ""},
		{"reloading", unitState{Load: "loaded", Active: "reloading"}, []string{"agent"}, attempts(), "", watchUnitBusy, ""},
		{"no unit", unitState{Load: "not-found", Active: "inactive"}, []string{"agent"}, attempts(), "", watchUnitMissing, ""},
		{"one failure, waiting", active, []string{"agent"}, attempts(attempt(time.Minute, instance.RecoveryFailed)), "", watchBackingOff, ""},
		{"one failure, waited", active, []string{"agent"}, attempts(attempt(3*time.Minute, instance.RecoveryFailed)), instance.RecoveryReloadUnit, watchRecover, ""},
		{"two failures, waiting longer", active, []string{"agent"}, attempts(attempt(3*time.Minute, instance.RecoveryFailed), attempt(6*time.Minute, instance.RecoveryInterrupted)), "", watchBackingOff, ""},
		{"two failures, waited", active, []string{"agent"}, attempts(attempt(5*time.Minute, instance.RecoveryFailed), attempt(8*time.Minute, instance.RecoveryFailed)), instance.RecoveryReloadUnit, watchRecover, ""},
		{"three failures give up", active, []string{"agent"}, attempts(attempt(10*time.Minute, instance.RecoveryFailed), attempt(15*time.Minute, instance.RecoveryFailed), attempt(20*time.Minute, instance.RecoveryFailed)), "", watchGaveUp, instance.GiveUpRepeatedFailures},
		{"old failures do not count", active, []string{"agent"}, attempts(attempt(2*time.Hour, instance.RecoveryFailed), attempt(3*time.Hour, instance.RecoveryFailed), attempt(4*time.Hour, instance.RecoveryFailed)), instance.RecoveryReloadUnit, watchRecover, ""},
		{"six attempts in an hour give up", active, []string{"agent"}, attempts(attempt(5*time.Minute, instance.RecoveryRecovered), attempt(10*time.Minute, instance.RecoveryRecovered), attempt(20*time.Minute, instance.RecoveryRecovered), attempt(30*time.Minute, instance.RecoveryRecovered), attempt(40*time.Minute, instance.RecoveryRecovered), attempt(50*time.Minute, instance.RecoveryRecovered)), "", watchGaveUp, instance.GiveUpTooFrequent},
		{"already gave up", failed, []string{"agent"}, instance.ServiceRecoveryLog{GaveUp: &instance.RecoveryGiveUp{At: now, Reason: instance.GiveUpRepeatedFailures}}, "", watchGaveUp, ""},
		{"failures before count_from do not count", active, []string{"agent"}, instance.ServiceRecoveryLog{CountFrom: at(9 * time.Minute), Recoveries: []instance.ServiceRecovery{attempt(10*time.Minute, instance.RecoveryFailed), attempt(15*time.Minute, instance.RecoveryFailed), attempt(20*time.Minute, instance.RecoveryFailed)}}, instance.RecoveryReloadUnit, watchRecover, ""},
	}
	for _, c := range cases {
		d := decideWatch(watchObservation{unit: c.unit, dead: c.dead, log: c.log, now: now})
		got := ""
		if d.giveUp != nil {
			got = d.giveUp.Reason
		}
		if d.action != c.action || d.reason != c.reason || got != c.giveUp {
			t.Errorf("%s: action %q reason %q give up %q", c.name, d.action, d.reason, got)
		}
	}
}

// fakeManager is a user manager for the watch tests.
type fakeManager struct {
	state unitState
	calls []string
	err   error
	// onRun runs during the request (the processes start or not).
	onRun func()
}

func (m *fakeManager) show(context.Context, string) (unitState, error) { return m.state, nil }

func (m *fakeManager) run(_ context.Context, verb, unit string) error {
	m.calls = append(m.calls, verb+" "+unit)
	if m.onRun != nil {
		m.onRun()
	}
	return m.err
}

// watchFixture is a service configuration with its state directory and the
// watch's seams replaced; dead is what the probe reports.
type watchFixture struct {
	cfg    string
	layout instance.Layout
	mgr    *fakeManager
	dead   []string
	now    time.Time
}

func newWatchFixture(t *testing.T) *watchFixture {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the service lock is Linux only")
	}
	base := t.TempDir()
	f := &watchFixture{cfg: writeWatchConfig(t, base), layout: instance.Layout{Root: filepath.Join(base, "state")}, mgr: &fakeManager{},
		now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}
	if err := f.layout.Prepare(); err != nil {
		t.Fatal(err)
	}
	oldMgr, oldProbe, oldQuick, oldNow := watchManager, watchProbe, watchQuickProbe, watchNow
	t.Cleanup(func() { watchManager, watchProbe, watchQuickProbe, watchNow = oldMgr, oldProbe, oldQuick, oldNow })
	watchManager = f.mgr
	watchProbe = func(context.Context, *instance.Config, instance.Layout) []string { return f.dead }
	watchQuickProbe = watchProbe
	watchNow = func() time.Time { return f.now }
	return f
}

func writeWatchConfig(t *testing.T, base string) string {
	t.Helper()
	cfg := filepath.Join(base, "config.json")
	// An explicit listen address nobody answers on: status must not reach
	// another service on the default port.
	raw := `{"schema_version":"0.1","state_dir":"` + filepath.Join(base, "state") + `","listen":"` + unusedListen(t) + `","database":{"mode":"external"}}`
	if err := os.WriteFile(cfg, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// unusedListen is a loopback address no process listens on.
func unusedListen(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func (f *watchFixture) watch(t *testing.T) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"service", "watch", "--config", f.cfg}, &out, &errb); code != 0 {
		t.Fatalf("watch: exit %d %s", code, errb.String())
	}
	return out.String()
}

func (f *watchFixture) record(t *testing.T) instance.ServiceRecoveryLog {
	t.Helper()
	r, err := f.layout.ReadServiceRecovery()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TC-1113: when every process runs the watch writes nothing, asks systemd
// nothing, prints one line and does not take the service lock (a codeye up,
// start or stop starting in the same instant is not refused).
func TestServiceWatchDoesNothingWhileRunning(t *testing.T) {
	f := newWatchFixture(t)
	f.mgr.state = unitState{Load: "loaded", Active: "active", Result: "success"}
	unlock, err := f.layout.Lock()
	if err != nil {
		t.Fatal(err)
	}
	out := f.watch(t)
	unlock()
	if out != "service watch: running\n" || len(f.mgr.calls) != 0 {
		t.Fatalf("out %q calls %v", out, f.mgr.calls)
	}
	if _, err := os.Stat(f.layout.ServiceRecoveryFile()); !os.IsNotExist(err) {
		t.Fatal("the watch wrote a record while everything ran")
	}
}

// TC-1114: a unit that ended failed (oom-kill) is started again through
// systemd and the recovery is recorded with what was found and when the
// service ran again.
func TestServiceWatchStartsAFailedUnit(t *testing.T) {
	f := newWatchFixture(t)
	f.mgr.state = unitState{Load: "loaded", Active: "failed", Result: "oom-kill"}
	f.dead = []string{"postgres", "controller", "agent"}
	f.mgr.onRun = func() {
		// The request runs while the watch does not hold the service lock.
		unlock, err := f.layout.Lock()
		if err != nil {
			t.Errorf("the watch held the service lock during the request: %v", err)
		} else {
			unlock()
		}
		f.dead = nil
	}
	f.watch(t)
	if !slices.Equal(f.mgr.calls, []string{"start codeye.service"}) {
		t.Fatalf("calls %v", f.mgr.calls)
	}
	r := f.record(t).Recoveries
	if len(r) != 1 || r[0].Outcome != instance.RecoveryRecovered || r[0].Action != instance.RecoveryStartUnit || r[0].UnitResult != "oom-kill" ||
		!slices.Equal(r[0].Found, []string{"unit_failed", "postgres", "controller", "agent"}) || r[0].RunningAgainAt == nil || r[0].FinishedAt == nil {
		t.Fatalf("%+v", r)
	}
}

// TC-1115: a dead process in a unit that still reads active is started by
// reloading the unit (codeye start inside the unit), not by restarting it.
func TestServiceWatchReloadsForADeadProcess(t *testing.T) {
	f := newWatchFixture(t)
	f.mgr.state = unitState{Load: "loaded", Active: "active", Result: "success"}
	f.dead = []string{"agent"}
	f.mgr.onRun = func() { f.dead = nil }
	f.watch(t)
	if !slices.Equal(f.mgr.calls, []string{"reload codeye.service"}) {
		t.Fatalf("calls %v", f.mgr.calls)
	}
	if r := f.record(t).Recoveries; len(r) != 1 || r[0].Outcome != instance.RecoveryRecovered || r[0].UnitResult != "" || !slices.Equal(r[0].Found, []string{"agent"}) {
		t.Fatalf("%+v", r)
	}
}

// TC-1116: a recovery after which a process still does not run is recorded
// as failed, whatever systemctl said; three failures in a row stop the
// automatic recovery, and the watch takes it up again once it sees the
// service running.
func TestServiceWatchRecordsFailuresAndGivesUp(t *testing.T) {
	f := newWatchFixture(t)
	f.mgr.state = unitState{Load: "loaded", Active: "failed", Result: "exit-code"}
	f.dead = []string{"postgres", "controller", "agent"}
	f.watch(t)
	r := f.record(t).Recoveries
	if len(r) != 1 || r[0].Outcome != instance.RecoveryFailed || r[0].RunningAgainAt != nil || !strings.Contains(r[0].Detail, "still not running: postgres, controller, agent") {
		t.Fatalf("a recovery systemctl accepted but that left processes dead: %+v", r)
	}
	// Within the backoff nothing is asked.
	f.now = f.now.Add(time.Minute)
	if out := f.watch(t); !strings.Contains(out, watchBackingOff) || len(f.mgr.calls) != 1 {
		t.Fatalf("%q %v", out, f.mgr.calls)
	}
	f.mgr.err = errors.New("exit 1")
	f.now = f.now.Add(2 * time.Minute)
	f.watch(t)
	if r := f.record(t).Recoveries; len(r) != 2 || r[0].Outcome != instance.RecoveryFailed || !strings.Contains(r[0].Detail, "systemctl --user start failed (exit 1)") {
		t.Fatalf("%+v", r)
	}
	f.now = f.now.Add(5 * time.Minute)
	f.watch(t)
	f.now = f.now.Add(10 * time.Minute)
	out := f.watch(t)
	rec := f.record(t)
	if len(f.mgr.calls) != 3 || rec.GaveUp == nil || rec.GaveUp.Reason != instance.GiveUpRepeatedFailures || !strings.Contains(out, "gave_up") {
		t.Fatalf("calls %v record %+v out %q", f.mgr.calls, rec.GaveUp, out)
	}
	f.now = f.now.Add(time.Hour)
	f.watch(t)
	if len(f.mgr.calls) != 3 {
		t.Fatal("the watch tried again after giving up")
	}
	// The operator fixed it and started the unit: the watch sees it running.
	f.dead = nil
	f.mgr.state = unitState{Load: "loaded", Active: "active", Result: "success"}
	f.watch(t)
	if rec := f.record(t); rec.GaveUp != nil || rec.CountFrom == nil {
		t.Fatalf("giving up was not lifted: %+v", rec)
	}
	f.now = f.now.Add(time.Minute)
	f.dead = []string{"agent"}
	f.mgr.err = nil
	f.watch(t)
	if len(f.mgr.calls) != 4 {
		t.Fatalf("the watch does not recover after being lifted: %v", f.mgr.calls)
	}
}

// TC-1116: a give-up for too frequent recoveries ends an hour after it; one
// for repeated failures does not.
func TestLiftExpiredGiveUp(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		reason string
		ago    time.Duration
		lifted bool
	}{{instance.GiveUpTooFrequent, 30 * time.Minute, false}, {instance.GiveUpTooFrequent, time.Hour, true}, {instance.GiveUpRepeatedFailures, 5 * time.Hour, false}} {
		log := instance.ServiceRecoveryLog{GaveUp: &instance.RecoveryGiveUp{At: now.Add(-c.ago), Reason: c.reason, Attempts: 6}}
		if got := liftExpiredGiveUp(&log, now); got != c.lifted || (log.GaveUp == nil) != c.lifted || (c.lifted && (log.CountFrom == nil || !log.CountFrom.Equal(now))) {
			t.Errorf("%s %v: lifted %v %+v", c.reason, c.ago, got, log)
		}
	}
}

// TC-1112: the probe reads the process records: a recorded live process
// runs, a recorded process that exited and a missing record do not.
func TestServiceRolesNotRunningReadsTheRecords(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process identities are read on Linux")
	}
	base := t.TempDir()
	cfg, err := instance.Load(writeWatchConfig(t, base), knownTools())
	if err != nil {
		t.Fatal(err)
	}
	layout := instance.Layout{Root: filepath.Join(base, "state")}
	if err := layout.Prepare(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if got := serviceRolesNotRunning(ctx, cfg, layout, true); !slices.Equal(got, []string{"controller", "agent"}) {
		t.Fatalf("no records: %v", got)
	}
	id, err := procid.Read(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	// This test process stands in for a running controller.
	if err := layout.WriteRecord(instance.Record{Role: instance.RoleController, PID: os.Getpid(), StartTime: id.StartTime, StartedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	// An agent whose process has exited: same pid, another start time.
	if err := layout.WriteRecord(instance.Record{Role: instance.RoleAgent, PID: os.Getpid(), StartTime: id.StartTime + 1, StartedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	for _, locked := range []bool{true, false} {
		if got := serviceRolesNotRunning(ctx, cfg, layout, locked); !slices.Equal(got, []string{"agent"}) {
			t.Fatalf("locked %v: %v", locked, got)
		}
	}
}

// TC-1117: after codeye stop run by hand (or by the unit's ExecStop during
// systemctl stop) the watch leaves the service stopped; ExecStop after a
// failure leaves no mark; codeye start and up remove the mark.
func TestServiceWatchRespectsTheOperatorStop(t *testing.T) {
	for result, want := range map[string]string{"": instance.StoppedByCommand, "success": instance.StoppedByUnit, "oom-kill": "", "signal": "", "exit-code": ""} {
		if got := operatorStopBy(result); got != want {
			t.Errorf("SERVICE_RESULT=%q: %q, want %q", result, got, want)
		}
	}
	f := newWatchFixture(t)
	f.mgr.state = unitState{Load: "loaded", Active: "active", Result: "success"}
	f.dead = []string{"controller", "agent"}
	t.Setenv("SERVICE_RESULT", "")
	t.Setenv("CODEYE_DATABASE_URL", "")
	var out, errb bytes.Buffer
	run(context.Background(), []string{"stop", "--config", f.cfg}, &out, &errb)
	if rec := f.record(t); rec.OperatorStop == nil || rec.OperatorStop.By != instance.StoppedByCommand {
		t.Fatalf("codeye stop left no mark: %+v (%s)", rec, errb.String())
	}
	if o := f.watch(t); !strings.Contains(o, watchOperatorStopped) || len(f.mgr.calls) != 0 {
		t.Fatalf("%q %v", o, f.mgr.calls)
	}
	// codeye start and up by hand remove it (the database step after it is
	// replaced: nothing is started).
	started := noDatabase(t)
	for _, cmd := range [][]string{{"start", "--config", f.cfg}, {"up", "--config", f.cfg, "--no-open"}} {
		if err := f.layout.MarkOperatorStop(instance.StoppedByCommand, time.Now()); err != nil {
			t.Fatal(err)
		}
		errb.Reset()
		run(context.Background(), cmd, &out, &errb)
		if rec := f.record(t); rec.OperatorStop != nil || *started == 0 {
			t.Fatalf("%v kept the mark or did not go on (%d): %s", cmd, *started, errb.String())
		}
		*started = 0
	}
	// The unit's ExecStop after the OOM kill leaves no mark.
	t.Setenv("SERVICE_RESULT", "oom-kill")
	run(context.Background(), []string{"stop", "--config", f.cfg}, &out, &errb)
	if rec := f.record(t); rec.OperatorStop != nil {
		t.Fatal("ExecStop after a failure counted as the operator's stop")
	}
}

// TC-1118: a watch cut off during its request leaves the recovery
// in_progress; the next watch finishes it truthfully.
func TestServiceWatchFinishesAnInterruptedRecovery(t *testing.T) {
	f := newWatchFixture(t)
	f.mgr.state = unitState{Load: "loaded", Active: "active", Result: "success"}
	if err := f.layout.WriteServiceRecovery(instance.ServiceRecoveryLog{Recoveries: []instance.ServiceRecovery{{NoticedAt: f.now.Add(-time.Minute), Found: []string{"agent"}, Action: instance.RecoveryReloadUnit, Outcome: instance.RecoveryInProgress}}}); err != nil {
		t.Fatal(err)
	}
	f.dead = []string{"agent"}
	f.watch(t)
	r := f.record(t).Recoveries
	if r[0].Outcome != instance.RecoveryInterrupted || r[0].FinishedAt == nil || len(f.mgr.calls) != 0 {
		t.Fatalf("%+v %v", r, f.mgr.calls)
	}
	// One already confirmed running by the next check is recovered.
	if err := f.layout.WriteServiceRecovery(instance.ServiceRecoveryLog{Recoveries: []instance.ServiceRecovery{{NoticedAt: f.now.Add(-time.Minute), Found: []string{"agent"}, Action: instance.RecoveryReloadUnit, Outcome: instance.RecoveryInProgress}}}); err != nil {
		t.Fatal(err)
	}
	f.dead = nil
	f.watch(t)
	if r := f.record(t).Recoveries; r[0].Outcome != instance.RecoveryRecovered || r[0].RunningAgainAt == nil {
		t.Fatalf("%+v", r)
	}
}

// TC-1119: the record keeps the newest 20 recoveries.
func TestServiceRecoveryRecordIsBounded(t *testing.T) {
	l := instance.Layout{Root: t.TempDir()}
	var rs []instance.ServiceRecovery
	base := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 30; i++ {
		rs = append(rs, instance.ServiceRecovery{NoticedAt: base.Add(-time.Duration(i) * time.Minute), Outcome: instance.RecoveryRecovered})
	}
	if err := l.WriteServiceRecovery(instance.ServiceRecoveryLog{Recoveries: rs}); err != nil {
		t.Fatal(err)
	}
	got, err := l.ReadServiceRecovery()
	if err != nil || len(got.Recoveries) != instance.MaxRecoveries || !got.Recoveries[0].NoticedAt.Equal(base) {
		t.Fatalf("%v %d", err, len(got.Recoveries))
	}
	// Windows reports no POSIX mode; elsewhere the record is private.
	if info, err := os.Stat(l.ServiceRecoveryFile()); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("%v %v", err, info.Mode())
	}
	if err := os.WriteFile(l.ServiceRecoveryFile(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ReadServiceRecovery(); err == nil {
		t.Fatal("a corrupt record read as empty")
	}
}

// TC-1120: codeye status shows the recoveries, the operator's stop and giving
// up (text and JSON), with issues for a failed recovery and for giving up.
func TestStatusShowsSelfRecovery(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux paths")
	}
	base := t.TempDir()
	cfg := writeWatchConfig(t, base)
	l := instance.Layout{Root: filepath.Join(base, "state")}
	if err := l.Prepare(); err != nil {
		t.Fatal(err)
	}
	noticed := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	back := noticed.Add(40 * time.Second)
	log := instance.ServiceRecoveryLog{
		Recoveries: []instance.ServiceRecovery{
			{NoticedAt: noticed.Add(time.Hour), Found: []string{"agent"}, Action: instance.RecoveryReloadUnit, Outcome: instance.RecoveryFailed, FinishedAt: &back, Detail: "still not running: agent"},
			{NoticedAt: noticed, Found: []string{"unit_failed", "postgres", "controller", "agent"}, UnitResult: "oom-kill", Action: instance.RecoveryStartUnit, Outcome: instance.RecoveryRecovered, FinishedAt: &back, RunningAgainAt: &back},
		},
		GaveUp: &instance.RecoveryGiveUp{At: noticed.Add(2 * time.Hour), Reason: instance.GiveUpRepeatedFailures, Attempts: 3},
	}
	if err := l.WriteServiceRecovery(log); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEYE_DATABASE_URL", "")
	var out, errb bytes.Buffer
	run(context.Background(), []string{"status", "--config", cfg, "--format", "json"}, &out, &errb)
	var rep struct {
		Issues       []string
		SelfRecovery *instance.ServiceRecoveryLog `json:"self_recovery"`
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.SelfRecovery == nil || len(rep.SelfRecovery.Recoveries) != 2 || rep.SelfRecovery.Recoveries[1].UnitResult != "oom-kill" {
		t.Fatalf("%v %+v\n%s", err, rep.SelfRecovery, out.String())
	}
	if !slices.Contains(rep.Issues, "service_recovery_failed") || !slices.Contains(rep.Issues, "service_recovery_stopped") {
		t.Fatalf("issues %v", rep.Issues)
	}
	out.Reset()
	run(context.Background(), []string{"status", "--config", cfg}, &out, &errb)
	text := out.String()
	for _, want := range []string{"automatic recovery WARNING: stopped trying", "recovery WARNING: noticed", "reload_unit failed (still not running: agent)",
		"not running: unit_failed, postgres, controller, agent (unit result oom-kill); start_unit recovered, running again at"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	// Stopped by the operator: the watch does nothing, so no recovery issue.
	log.OperatorStop = &instance.OperatorStop{At: noticed.Add(3 * time.Hour), By: instance.StoppedByCommand}
	if err := l.WriteServiceRecovery(log); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	run(context.Background(), []string{"status", "--config", cfg, "--format", "json"}, &out, &errb)
	rep.Issues = nil
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || slices.Contains(rep.Issues, "service_recovery_failed") || slices.Contains(rep.Issues, "service_recovery_stopped") {
		t.Fatalf("issues after an operator stop: %v %v", err, rep.Issues)
	}
	// No record: an empty list, no issue.
	if err := os.Remove(l.ServiceRecoveryFile()); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	run(context.Background(), []string{"status", "--config", cfg, "--format", "json"}, &out, &errb)
	rep.SelfRecovery, rep.Issues = nil, nil
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.SelfRecovery == nil || len(rep.SelfRecovery.Recoveries) != 0 || slices.Contains(rep.Issues, "service_recovery_failed") {
		t.Fatalf("%v %+v %v", err, rep.SelfRecovery, rep.Issues)
	}
}

// noDatabase makes the database step of codeye start and up fail at once,
// so a test never starts a service; it counts how often the step was reached.
func noDatabase(t *testing.T) *int {
	t.Helper()
	n := new(int)
	old := openInstanceDatabase
	t.Cleanup(func() { openInstanceDatabase = old })
	openInstanceDatabase = func(context.Context, *instance.Config, instance.Layout, dbOptions) (*instanceDB, error) {
		*n++
		return nil, errors.New("no database in this test")
	}
	return n
}

// TC-1117: an operator's codeye stop made while the watch waits for its
// request is not undone: the start the watch asked for (ExecReload with
// --requested-by-watch, or ExecStart while the requesting watch waits)
// refuses, keeps the mark and starts nothing, and the recovery is recorded as
// failed with the reason. A start whose requesting watch is gone (the start at
// login after an interrupted watch) is the operator's and removes the mark.
func TestWatchRequestedStartKeepsTheOperatorStop(t *testing.T) {
	for _, c := range []struct {
		name   string
		state  unitState
		byFlag bool
	}{
		{"reload of an active unit", unitState{Load: "loaded", Active: "active", Result: "success"}, true},
		{"start of a failed unit", unitState{Load: "loaded", Active: "failed", Result: "oom-kill"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newWatchFixture(t)
			t.Setenv("CODEYE_DATABASE_URL", "")
			t.Setenv("SERVICE_RESULT", "")
			started := noDatabase(t)
			f.mgr.state = c.state
			f.dead = []string{"controller", "agent"}
			var code int
			var errb bytes.Buffer
			f.mgr.onRun = func() {
				var out bytes.Buffer
				// The operator stops the service in the window...
				run(context.Background(), []string{"stop", "--config", f.cfg}, &out, &errb)
				// ...then the unit runs the start the watch asked for.
				args := []string{"start", "--config", f.cfg}
				if c.byFlag {
					args = append(args, "--requested-by-watch")
				}
				code = run(context.Background(), args, &out, &errb)
			}
			f.watch(t)
			rec := f.record(t)
			if code != 1 || *started != 0 || rec.OperatorStop == nil || !strings.Contains(errb.String(), "not starting for the service watch: the operator stopped the service") {
				t.Fatalf("exit %d, database step %d, record %+v: %s", code, *started, rec, errb.String())
			}
			if r := rec.Recoveries[0]; r.Outcome != instance.RecoveryFailed || !strings.Contains(r.Detail, "the operator stopped the service during the request") || rec.Request != nil {
				t.Fatalf("%+v request %+v", r, rec.Request)
			}
		})
	}
	// The requesting watch is gone: the start is the operator's.
	f := newWatchFixture(t)
	t.Setenv("CODEYE_DATABASE_URL", "")
	started := noDatabase(t)
	id, err := procid.Read(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.layout.WriteServiceRecovery(instance.ServiceRecoveryLog{OperatorStop: &instance.OperatorStop{At: time.Now(), By: instance.StoppedByUnit},
		Request: &instance.WatchRequest{PID: os.Getpid(), StartTime: id.StartTime + 1, At: time.Now(), Action: instance.RecoveryStartUnit}}); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	run(context.Background(), []string{"start", "--config", f.cfg}, &out, &errb)
	if rec := f.record(t); rec.OperatorStop != nil || *started != 1 {
		t.Fatalf("a start after the watch ended kept the mark: %+v %s", rec, errb.String())
	}
}

// TC-1113: the steady states take neither the service lock nor the
// PostgreSQL probe: stopped by the operator, unit stopped, unit missing.
func TestServiceWatchStoppedStatesTakeNoLock(t *testing.T) {
	f := newWatchFixture(t)
	watchQuickProbe = func(context.Context, *instance.Config, instance.Layout) []string {
		t.Error("the processes were probed in a stopped state")
		return nil
	}
	watchProbe = watchQuickProbe
	unlock, err := f.layout.Lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := f.layout.MarkOperatorStop(instance.StoppedByCommand, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		state unitState
		want  string
	}{
		{unitState{Load: "loaded", Active: "active", Result: "success"}, watchOperatorStopped},
		{unitState{Load: "loaded", Active: "inactive", Result: "success"}, watchUnitStopped},
		{unitState{Load: "not-found", Active: "inactive"}, watchUnitMissing},
	} {
		f.mgr.state = c.state
		if out := f.watch(t); out != "service watch: "+c.want+"\n" {
			t.Errorf("%+v: %q", c.state, out)
		}
	}
	if len(f.mgr.calls) != 0 {
		t.Fatalf("calls %v", f.mgr.calls)
	}
}

// TC-1113: with the real probes, a running service and a service the
// operator stopped leave the state directory exactly as it was.
func TestServiceWatchRealProbeWritesNothing(t *testing.T) {
	f := newWatchFixture(t)
	watchProbe = func(ctx context.Context, cfg *instance.Config, l instance.Layout) []string {
		return serviceRolesNotRunning(ctx, cfg, l, true)
	}
	watchQuickProbe = func(ctx context.Context, cfg *instance.Config, l instance.Layout) []string {
		return serviceRolesNotRunning(ctx, cfg, l, false)
	}
	f.mgr.state = unitState{Load: "loaded", Active: "active", Result: "success"}
	id, err := procid.Read(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	// This test process stands in for both running processes.
	for _, role := range instance.Roles {
		if err := f.layout.WriteRecord(instance.Record{Role: role, PID: os.Getpid(), StartTime: id.StartTime, StartedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	// The watch lock file is created on the first run; compare from then on.
	f.watch(t)
	for _, stopped := range []bool{false, true} {
		if stopped {
			if err := f.layout.MarkOperatorStop(instance.StoppedByCommand, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		before := treeOf(t, f.layout.Root)
		out := f.watch(t)
		if after := treeOf(t, f.layout.Root); !slices.Equal(before, after) {
			t.Fatalf("stopped %v: the state directory changed\n%v\n%v", stopped, before, after)
		}
		if want := map[bool]string{false: watchRunning, true: watchOperatorStopped}[stopped]; out != "service watch: "+want+"\n" {
			t.Fatalf("%q", out)
		}
	}
}

// treeOf lists every path under root with its size and modification time.
func treeOf(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		out = append(out, path+" "+strconv.FormatInt(info.Size(), 10)+" "+info.ModTime().Format(time.RFC3339Nano))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TC-1119: an unreadable record (or one of an unknown schema) is never read
// as empty: the watch does not recover, says why on stderr and ends non-zero;
// codeye stop (by hand or as ExecStop after a failure) and start rewrite it.
func TestUnreadableRecordStopsTheWatchUntilRewritten(t *testing.T) {
	f := newWatchFixture(t)
	t.Setenv("CODEYE_DATABASE_URL", "")
	noDatabase(t)
	f.mgr.state = unitState{Load: "loaded", Active: "failed", Result: "oom-kill"}
	f.dead = []string{"controller", "agent"}
	for _, raw := range []string{"{", `{"schema_version":"9.9","recoveries":[]}`} {
		if err := os.WriteFile(f.layout.ServiceRecoveryFile(), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, errb bytes.Buffer
		code := run(context.Background(), []string{"service", "watch", "--config", f.cfg}, &out, &errb)
		if code != 1 || len(f.mgr.calls) != 0 || strings.Count(errb.String(), "not recovering") != 1 {
			t.Fatalf("%s: exit %d calls %v stderr %q", raw, code, f.mgr.calls, errb.String())
		}
	}
	for _, c := range []struct {
		args   []string
		result string
		mark   bool
	}{
		{[]string{"stop"}, "", true},
		{[]string{"stop"}, "oom-kill", false},
		{[]string{"start"}, "", false},
	} {
		if err := os.WriteFile(f.layout.ServiceRecoveryFile(), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("SERVICE_RESULT", c.result)
		var out, errb bytes.Buffer
		run(context.Background(), append(c.args, "--config", f.cfg), &out, &errb)
		rec, err := f.layout.ReadServiceRecovery()
		if err != nil || (rec.OperatorStop != nil) != c.mark {
			t.Fatalf("%v %q: %v %+v", c.args, c.result, err, rec)
		}
	}
	// The start the watch asks for refuses over an unreadable record.
	if err := os.WriteFile(f.layout.ServiceRecoveryFile(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"start", "--config", f.cfg, "--requested-by-watch"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "cannot be read") {
		t.Fatalf("exit %d %s", code, errb.String())
	}
}

// TC-1118: a second watch while one waits inside systemctl does not touch
// the first one's in_progress recovery; it prints one line and ends 0.
func TestSecondWatchLeavesTheFirstOnesRequest(t *testing.T) {
	f := newWatchFixture(t)
	f.mgr.state = unitState{Load: "loaded", Active: "active", Result: "success"}
	f.dead = []string{"agent"}
	var second string
	f.mgr.onRun = func() {
		var out, errb bytes.Buffer
		if code := run(context.Background(), []string{"service", "watch", "--config", f.cfg}, &out, &errb); code != 0 {
			t.Errorf("second watch: exit %d %s", code, errb.String())
		}
		second = out.String()
		if r := f.record(t).Recoveries; r[0].Outcome != instance.RecoveryInProgress {
			t.Errorf("the second watch finished the first one's request: %+v", r[0])
		}
		f.dead = nil
	}
	f.watch(t)
	if second != "service watch: another watch is running\n" || f.record(t).Recoveries[0].Outcome != instance.RecoveryRecovered || len(f.mgr.calls) != 1 {
		t.Fatalf("%q %+v %v", second, f.record(t).Recoveries, f.mgr.calls)
	}
}

// TC-1111: a name ending in -watch would collide with another install's
// watch unit and is refused by every action.
func TestServiceNameEndingInWatchIsRefused(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd user units are Linux only")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	for _, action := range []string{"install", "uninstall", "print", "watch"} {
		var out, errb bytes.Buffer
		if code := run(context.Background(), []string{"service", action, "--name", "codeye-watch"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "must not end in -watch") {
			t.Errorf("%s: exit %d %s", action, code, errb.String())
		}
	}
}
