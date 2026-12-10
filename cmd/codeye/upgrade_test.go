package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/backup"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// upgradeUnitName is the tests' unit name (never the real service's).
const upgradeUnitName = "codeye-standin-upgrade"

// upgradeWorld is a fake service for codeye upgrade: the processes, the
// managed PostgreSQL, the database, the user manager and the codeye
// commands. The unit files, the state directory, the configuration and the
// backup directory are real files in temporary directories.
type upgradeWorld struct {
	t                  *testing.T
	base, cfg, unitDir string
	layout             instance.Layout
	oldExe, newExe     string
	oldBuild, newBuild string

	// running: "", "old", "new".
	running string
	pg      bool
	schema  int
	latest  int
	rows    map[string]int64
	// inFlight are this node's attempts.
	inFlight    []attemptReport
	reportsFail bool
	// unitActive is the main unit's ActiveState.
	unitActive  string
	timerActive bool
	// Behaviours.
	backupFails, stopLeavesRunning, newStartFails, newStartMigrates, oldStartFails bool
	// rowsAfter replaces the counts once the new release runs.
	rowsAfter map[string]int64
	// oldInUse lists processes from the previous release after the switch.
	oldInUse []string
	// systemctlFails is the systemctl call (args joined) that fails.
	systemctlFails string
	// during runs inside the fake user manager's start and stop.
	during func(verb string)
	// backupInvalid: codeye backup exits 0 but leaves a set that does not
	// verify.
	backupInvalid bool
	// stopRecoveryRequired: codeye stop stops everything but exits 1 with
	// the outcome recovery_required.
	stopRecoveryRequired bool
	// unitSticky: this many systemctl stops of the main unit leave it active.
	unitSticky int
	// cancel and cancelOn: the call ("old backup", "systemctl stop
	// NAME.service", ...) during which the interrupt arrives.
	cancel   func()
	cancelOn string
	// underArgs are the directories the after-check looked in.
	underArgs [][2]string
	// dbFails: the database cannot be opened; dbStarts counts the starts of
	// a stopped managed PostgreSQL for a read.
	dbFails  bool
	dbStarts int
	// hook runs before each codeye command, user manager call and read of
	// the main unit ("show NAME.service").
	hook func(call string)
	// showFailFrom: the main unit's state cannot be read from this read on
	// (1 is the first).
	showFailFrom, shows int
	// hangupIgnored: the run asked to survive a lost terminal.
	hangupIgnored bool
	// backupTime is the created_at of the sets the fake backup writes.
	backupTime time.Time
	// stopLeavesAgent: the first codeye stop stops the controller only and
	// exits 1; the next one stops the rest.
	stopLeavesAgent bool
	// unitResult is the main unit's Result.
	unitResult string

	calls []string
	envs  [][]string
}

func newUpgradeWorld(t *testing.T, withUnit bool) *upgradeWorld {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("codeye upgrade is Linux only")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	w := &upgradeWorld{t: t, base: base, unitDir: filepath.Join(home, ".config", "systemd", "user"),
		oldBuild: "0.1.0+old", newBuild: "0.2.0+new", running: "old", pg: true, schema: 24, latest: 24,
		rows: map[string]int64{"projects": 3, "reports": 7, "runs": 9}, unitActive: "inactive",
		backupTime: time.Now().UTC().Truncate(time.Second)}
	w.oldExe = writeExe(t, filepath.Join(base, "releases", "old"))
	w.newExe = writeExe(t, filepath.Join(base, "releases", "new"))
	w.cfg = filepath.Join(base, "config.json")
	raw := `{"schema_version":"0.1","state_dir":"` + filepath.Join(base, "state") + `","listen":"` + unusedListen(t) + `"}`
	if err := os.WriteFile(w.cfg, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	w.layout = instance.Layout{Root: filepath.Join(base, "state")}
	if err := w.layout.Prepare(); err != nil {
		t.Fatal(err)
	}
	// The local agent has enrolled: its node id is what the in-flight check
	// asks the database about.
	if err := writePrivateFile(w.layout.AgentNodeFile(), []byte(`{"node_id":"node-upgrade"}`)); err != nil {
		t.Fatal(err)
	}
	if withUnit {
		// The previous release's unit, before the watch existed.
		if err := os.MkdirAll(w.unitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		// The stop budget service install derives from the configuration.
		loaded, err := instance.Load(w.cfg, knownTools())
		if err != nil {
			t.Fatal(err)
		}
		stop := time.Duration(loaded.Stop.DrainTimeoutSeconds+loaded.Stop.CancelTimeoutSeconds+60) * time.Second
		main := serviceUnit(w.oldExe, w.cfg, "/usr/local/bin:/usr/bin:/bin", stop)
		if err := os.WriteFile(filepath.Join(w.unitDir, upgradeUnitName+".service"), []byte(main), 0o644); err != nil {
			t.Fatal(err)
		}
		w.unitActive = "active"
	}
	return w
}

func writeExe(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "codeye")
	if err := os.WriteFile(p, []byte("#!/bin/false\n"+dir), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func (w *upgradeWorld) deps() upgradeDeps {
	return upgradeDeps{
		exe:     func() (string, error) { return w.newExe, nil },
		build:   func() string { return w.newBuild },
		unitDir: func() (string, error) { return w.unitDir, nil },
		manager: (*upgradeWorldManager)(w),
		systemctl: func(ctx context.Context, args ...string) error {
			w.calls = append(w.calls, "systemctl "+strings.Join(args, " "))
			if ctx.Err() != nil {
				// systemctl is killed with the context.
				return ctx.Err()
			}
			switch strings.Join(args, " ") {
			case "enable --now " + upgradeUnitName + "-watch.timer":
				w.timerActive = true
			case "disable --now " + upgradeUnitName + "-watch.timer":
				w.timerActive = false
			}
			if w.systemctlFails != "" && strings.Join(args, " ") == w.systemctlFails {
				return errors.New("exit 1")
			}
			return nil
		},
		codeye: func(ctx context.Context, exe string, env []string, log string, args ...string) (int, error) {
			call := w.which(exe) + " " + args[0]
			w.calls = append(w.calls, call)
			w.envs = append(w.envs, env)
			if ctx.Err() != nil {
				// The child is killed with the context before it acts.
				return -1, ctx.Err()
			}
			w.interrupt(call)
			code := w.command(exe, args)
			if args[0] == "stop" && w.stopRecoveryRequired && log != "" {
				_ = os.MkdirAll(filepath.Dir(log), 0o700)
				_ = os.WriteFile(log, []byte("stopping\noutcome: recovery_required\n"), 0o600)
			}
			return code, nil
		},
		inspect: func(context.Context, *instance.Config, instance.Layout) upgradeProcs { return w.procs() },
		openDB: func(_ context.Context, _ *instance.Config, _ instance.Layout, start bool) (upgradeDB, error) {
			if w.dbFails {
				return nil, errors.New("connection refused")
			}
			if !w.pg && !start {
				return nil, errors.New("the managed PostgreSQL is not running")
			}
			if !w.pg {
				w.dbStarts++
			}
			return &upgradeWorldDB{w: w, started: !w.pg}, nil
		},
		ready: func(string) bool { return w.running == "new" },
		under: func(dir, except string) []string {
			w.underArgs = append(w.underArgs, [2]string{dir, except})
			if w.running == "old" {
				return []string{"pid 100 " + w.oldExe}
			}
			return w.oldInUse
		},
		now: time.Now, lockWait: 0, lockPoll: time.Millisecond, readyWait: 0,
		hangup:  func() { w.hangupIgnored = true },
		pathEnv: func() string { return "/caller/bin:/usr/bin" },
	}
}

// interrupt cancels the run's context when call is the one named.
func (w *upgradeWorld) interrupt(call string) {
	if w.hook != nil {
		w.hook(call)
	}
	if w.cancel != nil && call == w.cancelOn {
		w.cancel()
	}
}

func (w *upgradeWorld) which(exe string) string {
	switch exe {
	case w.oldExe:
		return "old"
	case w.newExe:
		return "new"
	}
	return exe
}

func (w *upgradeWorld) procs() upgradeProcs {
	var p upgradeProcs
	switch w.running {
	case "old":
		p.controller = &instance.Record{Role: instance.RoleController, PID: 11, Executable: w.oldExe, Version: w.oldBuild}
		p.agent = &instance.Record{Role: instance.RoleAgent, PID: 12, Executable: w.oldExe, Version: w.oldBuild}
	case "new":
		p.controller = &instance.Record{Role: instance.RoleController, PID: 21, Executable: w.newExe, Version: w.newBuild}
		p.agent = &instance.Record{Role: instance.RoleAgent, PID: 22, Executable: w.newExe, Version: w.newBuild}
	case "oldagent":
		p.agent = &instance.Record{Role: instance.RoleAgent, PID: 12, Executable: w.oldExe, Version: w.oldBuild}
	}
	p.postgres = w.pg
	return p
}

// command is what the codeye command does to the fake service.
func (w *upgradeWorld) command(exe string, args []string) int {
	switch args[0] {
	case "backup":
		if w.backupFails {
			return 1
		}
		out := args[slices.Index(args, "--output")+1]
		if w.backupInvalid {
			// A set whose dump is missing.
			if err := writePrivateFile(filepath.Join(out, "manifest.json"), []byte("{}")); err != nil {
				w.t.Fatal(err)
			}
			return 0
		}
		writeBackupSet(w.t, out, w.schema, w.backupTime)
		return 0
	case "stop":
		// codeye stop by hand leaves the operator's stop mark (A135).
		if err := w.layout.MarkOperatorStop(instance.StoppedByCommand, time.Now()); err != nil {
			w.t.Fatal(err)
		}
		if w.stopLeavesAgent && w.running == "old" {
			w.running = "oldagent"
			return 1
		}
		if w.stopLeavesRunning {
			return 1
		}
		w.running, w.pg = "", false
		if w.stopRecoveryRequired {
			return 1
		}
		return 0
	case "start":
		if exe == w.newExe {
			if w.newStartMigrates {
				w.schema = w.latest
			}
			if w.newStartFails {
				w.running, w.pg = "", false
				return 1
			}
			w.running, w.pg = "new", true
			if w.rowsAfter != nil {
				w.rows = w.rowsAfter
			}
		} else {
			if w.oldStartFails || w.schema > 24 {
				return 1
			}
			w.running, w.pg = "old", true
		}
		_ = w.layout.ClearOperatorStop()
		return 0
	}
	w.t.Fatalf("unexpected codeye command %v", args)
	return 1
}

// upgradeWorldManager is the fake user manager: start and stop run the
// unit file's executable as ExecStart and ExecStop would.
type upgradeWorldManager upgradeWorld

func (m *upgradeWorldManager) show(_ context.Context, unit string) (unitState, error) {
	w := (*upgradeWorld)(m)
	if strings.HasSuffix(unit, "-watch.timer") {
		if w.timerActive {
			return unitState{Load: "loaded", Active: "active"}, nil
		}
		return unitState{Load: "loaded", Active: "inactive"}, nil
	}
	w.interrupt("show " + unit)
	w.shows++
	if w.showFailFrom > 0 && w.shows >= w.showFailFrom {
		return unitState{}, errors.New("Failed to connect to bus")
	}
	return unitState{Load: "loaded", Active: w.unitActive, Result: w.unitResult}, nil
}

func (m *upgradeWorldManager) run(ctx context.Context, verb, unit string) error {
	w := (*upgradeWorld)(m)
	w.calls = append(w.calls, "systemctl "+verb+" "+unit)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	w.interrupt("systemctl " + verb + " " + unit)
	raw, err := os.ReadFile(filepath.Join(w.unitDir, unit))
	if err != nil {
		w.t.Fatalf("no unit file for %s", unit)
	}
	exe := unitExecutable(string(raw))
	if w.during != nil {
		w.during(verb)
	}
	switch verb {
	case "stop":
		if w.unitSticky > 0 {
			w.unitSticky--
			return nil
		}
		if w.unitActive == "active" {
			// ExecStop with SERVICE_RESULT=success: the unit's mark.
			_ = w.layout.MarkOperatorStop(instance.StoppedByUnit, time.Now())
			if !w.stopLeavesRunning {
				w.running, w.pg = "", false
			}
		}
		w.unitActive = "inactive"
		if w.stopRecoveryRequired {
			// ExecStop (codeye stop) exited 1: the unit ends failed.
			w.unitActive, w.unitResult = "failed", "exit-code"
		}
	case "start":
		if w.unitActive == "active" {
			// Type=oneshot, RemainAfterExit=yes: starting an active unit
			// runs nothing.
			return nil
		}
		if w.command(exe, []string{"start"}) != 0 {
			w.unitActive, w.unitResult = "failed", "exit-code"
			return errors.New("exit 1")
		}
		w.unitActive, w.unitResult = "active", "success"
	}
	return nil
}

type upgradeWorldDB struct {
	w       *upgradeWorld
	started bool
	closed  bool
}

func (d *upgradeWorldDB) schema(context.Context) (postgres.SchemaState, error) {
	st := postgres.SchemaState{Applied: d.w.schema, Latest: d.w.latest}
	switch {
	case d.w.schema == d.w.latest:
		st.State = "current"
	case d.w.schema < d.w.latest:
		st.State = "outdated"
	default:
		st.State = "newer"
	}
	return st, nil
}

func (d *upgradeWorldDB) rows(context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	for k, v := range d.w.rows {
		out[k] = v
	}
	return out, nil
}

func (d *upgradeWorldDB) inFlight(context.Context, string) ([]attemptReport, error) {
	return d.w.inFlight, nil
}

func (d *upgradeWorldDB) verifyReports(context.Context) (verifyResult, int) {
	if d.w.reportsFail {
		return verifyResult{Outcome: "failures", Opened: 6, Failed: 1}, verifyFailures
	}
	return verifyResult{Outcome: "all_opened", Opened: 7}, verifyAllOpened
}

func (d *upgradeWorldDB) programs() (string, string, string) {
	dir := filepath.Join(filepath.Dir(d.w.newExe), "postgres", "bin")
	return "bundled", dir, filepath.Join(dir, "postgres")
}

func (d *upgradeWorldDB) close() {
	d.closed = true
	if d.started {
		d.w.pg = false
	}
}

// writeBackupSet writes a backup set that backup.Verify accepts: an empty
// dump file and no artifact contents.
func writeBackupSet(t *testing.T, dir string, migration int, at time.Time) {
	t.Helper()
	dump, list := []byte("PGDMP fake"), []byte("[]")
	for name, data := range map[string][]byte{backup.DumpFile: dump, backup.ArtifactsFile: list} {
		if err := writePrivateFile(filepath.Join(dir, name), data); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(name string, data []byte) backup.FileEntry {
		sum := sha256.Sum256(data)
		return backup.FileEntry{File: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}
	}
	m := backup.Manifest{Format: backup.Format, CreatedAt: at, Consistency: "snapshot", MigrationVersion: migration,
		Database: entry(backup.DumpFile, dump), Artifacts: backup.ArtifactsEntry{List: entry(backup.ArtifactsFile, list)}}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := writePrivateFile(filepath.Join(dir, backup.ManifestFile), raw); err != nil {
		t.Fatal(err)
	}
}

func (w *upgradeWorld) upgrade(args ...string) (int, upgradeResult, string) {
	w.t.Helper()
	return w.upgradeCtx(context.Background(), args...)
}

func (w *upgradeWorld) upgradeCtx(ctx context.Context, args ...string) (int, upgradeResult, string) {
	w.t.Helper()
	o := upgradeOptions{name: upgradeUnitName, format: "json"}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dry-run":
			o.dryRun = true
		case "--accept-checks":
			o.acceptChecks = true
		case "--config":
			o.config = args[i+1]
			i++
		case "--name":
			o.name = args[i+1]
			i++
		}
	}
	if _, err := os.Stat(filepath.Join(w.unitDir, upgradeUnitName+".service")); o.config == "" && err != nil {
		// Without a unit the configuration is named (the default path is not
		// this test's).
		o.config = w.cfg
	}
	var out bytes.Buffer
	errb := &slowWriter{}
	code := runUpgrade(ctx, w.deps(), o, &out, errb)
	var res upgradeResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		w.t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	checkUpgradeSchema(w.t, out.Bytes())
	return code, res, errb.String()
}

// slowWriter is a stderr that takes its time with each write, so a line
// written from another goroutine after the command returned is missed (and
// the race detector sees an unsynchronised one).
type slowWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *slowWriter) Write(p []byte) (int, error) {
	time.Sleep(50 * time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *slowWriter) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

// checkUpgradeSchema compares the output with schemas/upgrade.schema.json
// (scripts/validate_bundle.py validates the example against it): the
// required fields are there and no other, and the outcome, the state and
// each step's name and result are in the schema's closed lists.
func checkUpgradeSchema(t *testing.T, out []byte) {
	t.Helper()
	raw, err := os.ReadFile("../../schemas/upgrade.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	type enum struct {
		Enum []string `json:"enum"`
	}
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	for _, k := range schema.Required {
		if _, ok := doc[k]; !ok {
			t.Errorf("output lacks %s", k)
		}
	}
	for k := range doc {
		if _, ok := schema.Properties[k]; !ok {
			t.Errorf("output has %s, which the schema does not", k)
		}
	}
	in := func(field string, value string) {
		var e enum
		_ = json.Unmarshal(schema.Properties[field], &e)
		if !slices.Contains(e.Enum, value) {
			t.Errorf("%s %q is not in the schema", field, value)
		}
	}
	var res upgradeResult
	_ = json.Unmarshal(out, &res)
	in("outcome", res.Outcome)
	in("state", res.State)
	var steps struct {
		Items struct {
			Properties map[string]enum `json:"properties"`
		} `json:"items"`
	}
	_ = json.Unmarshal(schema.Properties["steps"], &steps)
	for _, s := range res.Steps {
		if !slices.Contains(steps.Items.Properties["name"].Enum, s.Name) || !slices.Contains(steps.Items.Properties["result"].Enum, s.Result) {
			t.Errorf("step %s %s is not in the schema", s.Name, s.Result)
		}
	}
}

func stepOf(res upgradeResult, name string) upgradeStep {
	for _, s := range res.Steps {
		if s.Name == name {
			return s
		}
	}
	return upgradeStep{}
}

func (w *upgradeWorld) record() upgradeRecord {
	w.t.Helper()
	raw, err := os.ReadFile(filepath.Join(w.layout.RunDir(), upgradeRecordFile))
	if err != nil {
		w.t.Fatal(err)
	}
	var r upgradeRecord
	if err := json.Unmarshal(raw, &r); err != nil {
		w.t.Fatal(err)
	}
	return r
}

// TC-1150: the unit is read back exactly as service install writes it, and
// the units the upgrade writes differ from the previous main unit only in the
// executable's path.
func TestUpgradeReadsTheUnitBack(t *testing.T) {
	exe, cfg, path := `/opt/co"deye 1/$x%y\codeye`, "/etc/co deye/c$f%g.json", `/a b:/c$d:/e%f:/g"h\i`
	unit := serviceUnit(exe, cfg, path, time.Minute)
	if got := unitExecArgs(unit); !slices.Equal(got, []string{exe, "start", "--config", cfg}) {
		t.Errorf("argv %q", got)
	}
	if unitExecutable(unit) != exe || unitConfigPath(unit) != cfg || unitPathEnv(unit) != path {
		t.Errorf("read back: %q %q %q", unitExecutable(unit), unitConfigPath(unit), unitPathEnv(unit))
	}
	w := newUpgradeWorld(t, true)
	before, _ := os.ReadFile(filepath.Join(w.unitDir, upgradeUnitName+".service"))
	code, res, stderr := w.upgrade()
	if code != upgradeDone {
		t.Fatalf("exit %d %s %+v", code, stderr, res.Steps)
	}
	after, _ := os.ReadFile(filepath.Join(w.unitDir, upgradeUnitName+".service"))
	// The previous unit had no ExecReload/OOMPolicy lines in older
	// releases; this one was written by the same code, so only the path
	// differs.
	if got := strings.ReplaceAll(string(after), unitQuote(w.newExe), unitQuote(w.oldExe)); got != string(before) {
		t.Errorf("the main unit differs in more than the executable:\n%s\n---\n%s", before, after)
	}
	watch, _ := os.ReadFile(filepath.Join(w.unitDir, upgradeUnitName+"-watch.service"))
	if !strings.Contains(string(watch), `Environment="PATH=/usr/local/bin:/usr/bin:/bin"`) || unitExecutable(string(watch)) != w.newExe {
		t.Errorf("watch unit:\n%s", watch)
	}
}

// TC-1151: a service that already runs this executable and build is left
// alone (exit 3), and the command says when the unit still names another
// executable.
func TestUpgradeNothingToUpgrade(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.running = "new"
	code, res, _ := w.upgrade()
	if code != upgradeNothing || res.Outcome != outcomeNothing || len(w.calls) != 0 {
		t.Fatalf("exit %d %s calls %v", code, res.Outcome, w.calls)
	}
	if len(res.Next) != 1 || !strings.Contains(res.Next[0], "service install") {
		t.Errorf("the unit still names the previous executable: %v", res.Next)
	}
}

// dirState lists every file under the directories with its mode, size,
// modification time and sha256.
func dirState(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, d := range dirs {
		_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			info, err := e.Info()
			if err != nil {
				return nil
			}
			v := fmt.Sprintf("%v %d %d", info.Mode(), info.Size(), info.ModTime().UnixNano())
			if info.Mode().IsRegular() {
				b, _ := os.ReadFile(p)
				sum := sha256.Sum256(b)
				v += " " + hex.EncodeToString(sum[:])
			}
			out[p] = v
			return nil
		})
	}
	return out
}

// TC-1152: each check before the switch that fails stops the upgrade with
// exit 4: no codeye command and no systemctl call ran, nothing in the state,
// configuration, unit or backup directories changed, and the reason is
// plain.
func TestUpgradeStopsBeforeTheSwitch(t *testing.T) {
	cases := []struct {
		name, step, want string
		unit             bool
		setup            func(w *upgradeWorld)
	}{
		{"schema newer", "database", "downgrade", true, func(w *upgradeWorld) { w.schema = 25 }},
		{"work in flight", "in_flight", "1 attempt(s) in flight", true, func(w *upgradeWorld) {
			w.inFlight = []attemptReport{{ID: "a1", RunID: "r1", Status: "leased"}}
		}},
		{"stored reports", "reports", "does not open every stored report", false, func(w *upgradeWorld) { w.reportsFail = true }},
		{"checksums", "checksums", "missing or changed", false, func(w *upgradeWorld) {
			dir := filepath.Dir(w.newExe)
			line := strings.Repeat("0", 64) + "  codeye\n"
			if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(line), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"web_dir in the previous release", "release_paths", "points into the previous release", false, func(w *upgradeWorld) {
			raw := `{"schema_version":"0.1","state_dir":"` + filepath.Join(w.base, "state") + `","listen":"` + unusedListen(t) + `","web_dir":"` + filepath.Join(filepath.Dir(w.oldExe), "web", "dist") + `"}`
			if err := os.WriteFile(w.cfg, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"not running", "service", "not running", true, func(w *upgradeWorld) { w.running, w.pg = "", false }},
		{"PostgreSQL stopped", "database", "cannot read the service database", false, func(w *upgradeWorld) { w.pg = false }},
		{"external database", "database", "database.mode external", false, func(w *upgradeWorld) {
			raw := `{"schema_version":"0.1","state_dir":"` + filepath.Join(w.base, "state") + `","listen":"` + unusedListen(t) + `","database":{"mode":"external"}}`
			if err := os.WriteFile(w.cfg, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"a foreign file with the unit's name", "service", "was not written by codeye", true, func(w *upgradeWorld) {
			if err := os.WriteFile(filepath.Join(w.unitDir, upgradeUnitName+"-watch.timer"), []byte("[Timer]\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"a running watch holds its lock", "watch_lock", "held its lock", true, func(w *upgradeWorld) {
			release, err := w.layout.WatchLock()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(release)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newUpgradeWorld(t, c.unit)
			c.setup(w)
			before := dirState(t, w.base)
			code, res, _ := w.upgrade()
			if code != upgradeFailedBefore || res.Outcome != outcomeFailedBefore || res.State != serviceUnchanged {
				t.Fatalf("exit %d outcome %s state %s steps %+v", code, res.Outcome, res.State, res.Steps)
			}
			if s := stepOf(res, c.step); s.Result != stepFailed || !strings.Contains(s.Detail, c.want) {
				t.Errorf("step %s: %+v", c.step, s)
			}
			if len(w.calls) != 0 {
				t.Errorf("the service was touched: %v", w.calls)
			}
			if after := dirState(t, w.base); !mapsEqual(before, after) {
				t.Errorf("files changed:\n%v\n%v", before, after)
			}
		})
	}
	// A --config that is not the unit's: another installation's unit.
	w := newUpgradeWorld(t, true)
	other := filepath.Join(w.base, "other.json")
	if err := os.WriteFile(other, []byte(`{"schema_version":"0.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, res, _ := w.upgrade("--config", other); code != upgradeFailedBefore || !strings.Contains(stepOf(res, "service").Detail, "give --name") {
		t.Errorf("another installation's unit: %d %+v", code, res.Steps)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// TC-1153: a dry run checks and plans, changes no file in the state,
// configuration, unit and backup directories, runs no codeye command and asks
// the user manager nothing.
func TestUpgradeDryRunChangesNothing(t *testing.T) {
	for _, unit := range []bool{true, false} {
		w := newUpgradeWorld(t, unit)
		w.schema = 23
		before := dirState(t, w.base)
		code, res, _ := w.upgrade("--dry-run")
		if code != upgradeDone || res.Outcome != outcomePlanned || !res.DryRun || len(res.Next) < 3 {
			t.Fatalf("exit %d %+v", code, res)
		}
		if len(w.calls) != 0 || w.running != "old" || w.schema != 23 {
			t.Errorf("a dry run touched the service: %v", w.calls)
		}
		if after := dirState(t, w.base); !mapsEqual(before, after) {
			t.Errorf("files changed:\n%v\n%v", before, after)
		}
		if d := stepOf(res, "database").Detail; !strings.Contains(d, "migrates 23 -> 24") {
			t.Errorf("plan: %s", d)
		}
	}
}

// TC-1154: with a user unit the upgrade backs up with the previous
// executable, stops the previous release through the unit, writes the unit
// trio for this executable, starts the unit, and checks: both processes run
// this build, schema current, reports open, rows kept, the watch timer
// active. The backup directory holds the set and copies of the
// configuration and the previous unit file.
func TestUpgradeWithAUnit(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.schema = 23
	w.newStartMigrates = true
	w.rowsAfter = map[string]int64{"projects": 3, "reports": 8, "runs": 9}
	code, res, stderr := w.upgrade()
	if code != upgradeDone || res.Outcome != outcomeUpgraded || res.State != serviceRunningNew {
		t.Fatalf("exit %d %s %+v", code, stderr, res)
	}
	u := upgradeUnitName
	// The main unit is rewritten in place and keeps its enabled state: no
	// systemctl enable of it.
	want := []string{"old backup", "systemctl stop " + u + ".service", "systemctl daemon-reload",
		"systemctl enable --now " + u + "-watch.timer", "systemctl start " + u + ".service"}
	if !slices.Equal(w.calls, want) {
		t.Errorf("calls\n%v\nwant\n%v", w.calls, want)
	}
	if *res.Schema.Before != 23 || *res.Schema.After != 24 || res.Unit.WatchTimer != "active" {
		t.Errorf("schema %v -> %v, timer %q", *res.Schema.Before, *res.Schema.After, res.Unit.WatchTimer)
	}
	if s := stepOf(res, "rows"); s.Result != stepPassed || !strings.Contains(s.Detail, "reports +1") {
		t.Errorf("rows: %+v", s)
	}
	for _, p := range []string{"backup/manifest.json", "config/config.json", "systemd/" + upgradeUnitName + ".service"} {
		if _, err := os.Stat(filepath.Join(res.Backup.Dir, p)); err != nil {
			t.Errorf("backup dir lacks %s", p)
		}
	}
	if res.Backup.MadeWith != "previous" || res.Database.Source != "bundled" || len(res.OldReleaseInUse) != 0 {
		t.Errorf("result: %+v %+v %v", res.Backup, res.Database, res.OldReleaseInUse)
	}
	if r := w.record(); r.Phase != phaseFinished || r.From.Executable != w.oldExe || r.Backup != res.Backup.Set {
		t.Errorf("record: %+v", r)
	}
	// The unit's start was the operator's: the stop mark is gone.
	if log, _ := w.layout.ReadServiceRecovery(); log.OperatorStop != nil {
		t.Error("the stop mark stayed after the new start")
	}
	if !strings.Contains(strings.Join(res.Next, " "), "restore") {
		t.Errorf("no rollback instructions: %v", res.Next)
	}
}

// TC-1155: without a unit the previous executable's codeye stop and this
// executable's codeye start run with the fixed environment: no model key, Git
// token, database URL or PG* variable of the caller reaches them.
func TestUpgradeWithoutAUnitScrubsTheEnvironment(t *testing.T) {
	w := newUpgradeWorld(t, false)
	secret := "sk-" + "upgrade" + "-test-" + "value"
	for _, k := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "CODEYE_PLATFORM_GITHUB_TOKEN", "GITHUB_TOKEN", "PGPASSWORD", "CODEYE_DATABASE_URL"} {
		t.Setenv(k, secret)
	}
	t.Setenv("HOME", filepath.Join(w.base, "home"))
	// The proxy and CA variables a service started from the shell had are
	// kept (TC-1169).
	kept := map[string]string{"HTTPS_PROXY": "http://proxy.example:3128", "https_proxy": "http://proxy.example:3128", "HTTP_PROXY": "http://proxy.example:3128",
		"http_proxy": "http://proxy.example:3128", "NO_PROXY": "localhost", "no_proxy": "localhost", "SSL_CERT_FILE": "/etc/ssl/ca.pem", "SSL_CERT_DIR": "/etc/ssl/certs"}
	for k, v := range kept {
		t.Setenv(k, v)
	}
	code, res, stderr := w.upgrade()
	for _, env := range w.envs {
		for k, v := range kept {
			if !slices.Contains(env, k+"="+v) {
				t.Errorf("%s was not kept: %v", k, env)
			}
		}
	}
	if code != upgradeDone || res.Unit != nil {
		t.Fatalf("exit %d %s %+v", code, stderr, res.Steps)
	}
	if want := []string{"old backup", "old stop", "new start"}; !slices.Equal(w.calls, want) {
		t.Errorf("calls %v", w.calls)
	}
	for _, env := range w.envs {
		joined := strings.Join(env, "\n")
		if strings.Contains(joined, secret) || strings.Contains(joined, "PG") && strings.Contains(joined, "PGPASSWORD") {
			t.Errorf("a caller's secret reached a command: %v", env)
		}
		if !slices.Contains(env, "PATH=/caller/bin:/usr/bin") || !slices.Contains(env, "HOME="+filepath.Join(w.base, "home")) {
			t.Errorf("env lacks PATH or HOME: %v", env)
		}
	}
}

// TC-1156: a failed backup stops the upgrade before the service is touched.
func TestUpgradeBackupFailureStops(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.backupFails = true
	code, res, _ := w.upgrade()
	if code != upgradeFailedBefore || stepOf(res, "backup").Result != stepFailed || w.running != "old" {
		t.Fatalf("exit %d %+v", code, res.Steps)
	}
	if !slices.Equal(w.calls, []string{"old backup"}) {
		t.Errorf("calls %v", w.calls)
	}
	if _, err := os.Stat(filepath.Join(w.layout.RunDir(), upgradeRecordFile)); !errors.Is(err, os.ErrNotExist) {
		t.Error("a record was written although nothing was switched")
	}
}

// TC-1157: when this release does not start and the schema was not
// migrated, the previous unit files are put back byte for byte, the new
// watch timer is turned off (the previous install had none; its files stay)
// and the previous release runs again; exit 5.
func TestUpgradeStartFailureBeforeMigrationBringsThePreviousBack(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.newStartFails = true
	before, _ := os.ReadFile(filepath.Join(w.unitDir, upgradeUnitName+".service"))
	code, res, _ := w.upgrade()
	if code != upgradeFailedAfter || res.Outcome != outcomeFailedAfter || res.State != serviceRunningOld || w.running != "old" {
		t.Fatalf("exit %d state %s %+v", code, res.State, res.Steps)
	}
	after, _ := os.ReadFile(filepath.Join(w.unitDir, upgradeUnitName+".service"))
	if !bytes.Equal(before, after) {
		t.Errorf("the previous unit was not put back:\n%s", after)
	}
	if w.timerActive {
		t.Error("the new watch timer still runs the new executable's watch against the previous release")
	}
	if _, err := os.Stat(filepath.Join(w.unitDir, upgradeUnitName+"-watch.timer")); err != nil {
		t.Error("the upgrade deleted a file")
	}
	if r := w.record(); r.Phase != phaseRestored {
		t.Errorf("phase %s", r.Phase)
	}
	// Without a unit: the previous executable's codeye start.
	w = newUpgradeWorld(t, false)
	w.newStartFails = true
	code, res, _ = w.upgrade()
	if code != upgradeFailedAfter || res.State != serviceRunningOld {
		t.Fatalf("without a unit: exit %d %+v", code, res.Steps)
	}
	if want := []string{"old backup", "old stop", "new start", "new stop", "old start"}; !slices.Equal(w.calls, want) {
		t.Errorf("calls %v", w.calls)
	}
}

// TC-1158: when this release migrated the schema and then failed, the
// previous executable (which refuses the newer schema) is not started: the
// service stays stopped with the operator's stop mark, so the watch leaves it
// alone, and the output names the backup to restore; exit 5.
func TestUpgradeStartFailureAfterMigrationLeavesItStopped(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.schema = 23
	w.newStartMigrates, w.newStartFails = true, true
	code, res, _ := w.upgrade()
	if code != upgradeFailedAfter || res.State != serviceStopped || w.running != "" {
		t.Fatalf("exit %d state %s %+v", code, res.State, res.Steps)
	}
	for _, c := range w.calls {
		if c == "old start" {
			t.Error("the previous executable was started on a newer schema")
		}
	}
	if log, _ := w.layout.ReadServiceRecovery(); log.OperatorStop == nil {
		t.Error("no stop mark: the watch would start the failing release again")
	}
	if r := w.record(); r.Phase != phaseLeftStopped {
		t.Errorf("phase %s", r.Phase)
	}
	next := strings.Join(res.Next, "\n")
	if !strings.Contains(next, "restore") || !strings.Contains(next, res.Backup.Set) || !strings.Contains(next, "upgrade again") {
		t.Errorf("next: %s", next)
	}
	if *res.Schema.After != 24 {
		t.Errorf("schema after: %v", res.Schema.After)
	}
	// The previous executable is gone: the same, without trying it.
	w = newUpgradeWorld(t, false)
	w.newStartFails = true
	if err := os.Remove(w.oldExe); err != nil {
		t.Fatal(err)
	}
	code, res, _ = w.upgrade()
	if code != upgradeFailedAfter || res.State != serviceStopped || res.Backup.MadeWith != "this" {
		t.Fatalf("previous gone: exit %d %+v %+v", code, res.State, res.Backup)
	}
	if want := []string{"new backup", "new stop", "new start", "new stop"}; !slices.Equal(w.calls, want) {
		t.Errorf("calls %v", w.calls)
	}
}

// TC-1159: a second run finishes an interrupted upgrade from its record
// without a second backup: after the switch it only checks, with nothing
// running it starts this release, and after a failure that left the service
// stopped it starts this release again.
func TestUpgradeRerunContinues(t *testing.T) {
	// Interrupted after the unit was written, before the start.
	w := newUpgradeWorld(t, true)
	w.schema = 23
	w.newStartMigrates, w.newStartFails = true, true
	if code, _, _ := w.upgrade(); code != upgradeFailedAfter {
		t.Fatal("setup")
	}
	w.newStartFails = false
	w.calls = nil
	code, res, _ := w.upgrade()
	if code != upgradeDone || !res.Resumed || res.State != serviceRunningNew {
		t.Fatalf("after left_stopped: exit %d %+v", code, res.Steps)
	}
	if slices.Contains(w.calls, "old backup") || slices.Contains(w.calls, "new backup") {
		t.Errorf("a second backup: %v", w.calls)
	}
	if *res.Schema.Before != 23 || len(res.Rows) != 3 {
		t.Errorf("the record's counts were not used: %+v %+v", res.Schema, res.Rows)
	}
	// Interrupted after the start: only the checks run.
	rec := w.record()
	rec.Phase = phaseStarted
	raw, _ := json.Marshal(rec)
	if err := w.layout.WriteRunFile(upgradeRecordFile, raw); err != nil {
		t.Fatal(err)
	}
	w.calls = nil
	code, res, _ = w.upgrade()
	if code != upgradeDone || len(w.calls) != 0 || stepOf(res, "start").Result != stepSkipped {
		t.Fatalf("after the start: exit %d calls %v", code, w.calls)
	}
	// Interrupted after the backup, before the stop (the previous release
	// still runs in full): nothing was switched, so the record is not
	// trusted and the upgrade starts over with a new backup and new checks.
	w = newUpgradeWorld(t, false)
	w.backupFails = false
	w.stopLeavesRunning = true
	if code, _, _ := w.upgrade(); code != upgradeFailedAfter {
		t.Fatal("setup")
	}
	if w.running != "old" {
		t.Fatal("setup: the previous release should still run")
	}
	rec = w.record()
	rec.Phase = phaseSwitching
	raw, _ = json.Marshal(rec)
	_ = w.layout.WriteRunFile(upgradeRecordFile, raw)
	w.stopLeavesRunning = false
	w.calls = nil
	code, res, _ = w.upgrade()
	if code != upgradeDone || res.Resumed || !slices.Equal(w.calls, []string{"old backup", "old stop", "new start"}) {
		t.Fatalf("before the stop: exit %d calls %v %+v", code, w.calls, res.Steps)
	}
	// A finished upgrade: nothing to do.
	w.calls = nil
	if code, _, _ := w.upgrade(); code != upgradeNothing || len(w.calls) != 0 {
		t.Errorf("finished: exit %d calls %v", code, w.calls)
	}
}

// TC-1160: while the upgrade stops and starts the unit, a service watch run
// by the timer takes no action: it cannot take the watch lock, prints one
// line, exits 0, asks the user manager nothing and records no recovery.
func TestUpgradeKeepsTheWatchOff(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.newStartFails = true // the failed unit start is the case the lock covers
	// Without the lock this watch would act: the unit failed and the
	// controller is dead.
	fake := &fakeManager{state: unitState{Load: "loaded", Active: "failed", Result: "exit-code", MainStatus: "1"}}
	prev, prevProbe, prevQuick := watchManager, watchProbe, watchQuickProbe
	watchManager = fake
	watchProbe = func(context.Context, *instance.Config, instance.Layout) []string {
		return []string{instance.RoleController}
	}
	watchQuickProbe = watchProbe
	t.Cleanup(func() { watchManager, watchProbe, watchQuickProbe = prev, prevProbe, prevQuick })
	var watched []string
	w.during = func(verb string) {
		var out, errb bytes.Buffer
		code := run(context.Background(), []string{"service", "watch", "--config", w.cfg, "--name", upgradeUnitName}, &out, &errb)
		watched = append(watched, verb+": "+strings.TrimSpace(out.String()))
		if code != 0 || !strings.Contains(out.String(), "another watch is running") {
			t.Errorf("watch during %s: exit %d %q %q", verb, code, out.String(), errb.String())
		}
	}
	code, _, _ := w.upgrade()
	if code != upgradeFailedAfter {
		t.Fatalf("exit %d", code)
	}
	if len(watched) < 3 { // stop, start (new), start (previous)
		t.Errorf("the watch ran %d times: %v", len(watched), watched)
	}
	if len(fake.calls) != 0 {
		t.Errorf("the watch asked the user manager: %v", fake.calls)
	}
	if log, _ := w.layout.ReadServiceRecovery(); len(log.Recoveries) != 0 {
		t.Errorf("a recovery was recorded: %+v", log.Recoveries)
	}
	// After the upgrade the lock is free again.
	release, err := w.layout.WatchLock()
	if err != nil {
		t.Fatalf("the watch lock stayed held: %v", err)
	}
	release()
}

// TC-1161: a check after the switch that fails is exit 5 with the new
// release left running: a table with fewer rows, a process still running from
// the previous release's directory, the watch timer not active.
func TestUpgradeChecksAfterTheSwitch(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.rowsAfter = map[string]int64{"projects": 2, "reports": 7, "runs": 9}
	w.oldInUse = []string{"pid 300 " + w.oldExe}
	code, res, _ := w.upgrade()
	if code != upgradeFailedAfter || res.State != serviceRunningNew {
		t.Fatalf("exit %d %+v", code, res.Steps)
	}
	if s := stepOf(res, "rows"); s.Result != stepFailed || !strings.Contains(s.Detail, "in projects 3 -> 2; this release runs") || !strings.Contains(s.Detail, "compare with the backup set") {
		t.Errorf("rows: %+v", s)
	}
	if s := stepOf(res, "old_release"); s.Result != stepFailed || len(res.OldReleaseInUse) != 1 {
		t.Errorf("old release: %+v", s)
	}
	if r := w.record(); r.Phase != phaseChecksFailed {
		t.Errorf("phase %s", r.Phase)
	}
	if next := strings.Join(res.Next, "\n"); !strings.Contains(next, "--accept-checks") {
		t.Errorf("next: %s", next)
	}
	// A second run repeats the checks (the same counts: the same failure).
	w.calls = nil
	if code, res, _ := w.upgrade(); code != upgradeFailedAfter || !res.Resumed || len(w.calls) != 0 || stepOf(res, "rows").Result != stepFailed {
		t.Errorf("repeat: exit %d calls %v %+v", code, w.calls, res.Steps)
	}
	// --accept-checks ends it: the record is finished, nothing else changes.
	before := dirState(t, w.unitDir)
	code, res, _ = w.upgrade("--accept-checks")
	if code != upgradeDone || res.Outcome != outcomeUpgraded || len(w.calls) != 0 || w.record().Phase != phaseFinished || !mapsEqual(before, dirState(t, w.unitDir)) {
		t.Errorf("accept: exit %d calls %v %+v", code, w.calls, res.Steps)
	}
	if code, _, _ := w.upgrade("--accept-checks"); code != upgradeFailedBefore {
		t.Errorf("accept with nothing to accept: exit %d", code)
	}
	// The timer is not active.
	w = newUpgradeWorld(t, true)
	deps := w.deps()
	inner := deps.systemctl
	deps.systemctl = func(ctx context.Context, args ...string) error {
		err := inner(ctx, args...)
		w.timerActive = false
		return err
	}
	var out, errb bytes.Buffer
	if code := runUpgrade(context.Background(), deps, upgradeOptions{name: upgradeUnitName, format: "text"}, &out, &errb); code != upgradeFailedAfter ||
		!strings.Contains(out.String(), upgradeUnitName+"-watch.timer is inactive") {
		t.Errorf("timer: exit %d\n%s", code, out.String())
	}
}

// TC-1162: SHA256SUMS beside the executable is checked file by file.
func TestUpgradeChecksSums(t *testing.T) {
	dir := t.TempDir()
	if _, err := verifySums(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no SHA256SUMS: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "codeye"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("x"))
	good := hex.EncodeToString(sum[:]) + "  codeye\n"
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, err := verifySums(dir); err != nil || n != 1 {
		t.Errorf("good: %d %v", n, err)
	}
	for _, bad := range []string{good + hex.EncodeToString(sum[:]) + "  missing\n", hex.EncodeToString(sum[:]) + "  ../codeye\n", "nonsense\n"} {
		if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := verifySums(dir); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// TC-1165: the command's flags and the help text.
func TestUpgradeUsage(t *testing.T) {
	var out, errb bytes.Buffer
	for _, args := range [][]string{{"upgrade", "--format", "yaml"}, {"upgrade", "--name", "x-watch"}, {"upgrade", "--bogus"}, {"upgrade", "--dry-run", "--accept-checks"}} {
		if code := run(context.Background(), args, &out, &errb); code != upgradeUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	out.Reset()
	if code := run(context.Background(), []string{"upgrade", "--help"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "codeye upgrade [--config PATH] [--name codeye] [--dry-run | --accept-checks] [--format text|json]") {
		t.Errorf("help: %s", out.String())
	}
}

// TC-1150: units the released versions wrote (no ExecReload, no watch pair,
// "$" doubled in Environment=, which systemd takes literally) are read as
// their service ran: the executable, the configuration and the PATH value
// systemd passed.
func TestUpgradeReadsUnitsOfEarlierReleases(t *testing.T) {
	// The text serviceUnit of v0.1.0 to v0.2.1 wrote for these values.
	unit := unitMarker + " Remove with codeye service uninstall.\n[Unit]\nDescription=CODEYE web service (PostgreSQL, controller, agent)\n\n[Service]\nType=oneshot\nRemainAfterExit=yes\n" +
		`Environment="PATH=/opt/a b/bin:/p$$x:/q%%r:/usr/bin"` + "\nEnvironment=LANG=C.UTF-8\n" +
		`ExecStart="/opt/co deye/codeye-0.2.1/co$$deye" start --config "/home/u/.config/codeye/con%%fig.json"` + "\n" +
		`ExecStop="/opt/co deye/codeye-0.2.1/co$$deye" stop --config "/home/u/.config/codeye/con%%fig.json"` + "\nTimeoutStartSec=300\nTimeoutStopSec=450\n\n[Install]\nWantedBy=default.target\n"
	if got := unitExecutable(unit); got != "/opt/co deye/codeye-0.2.1/co$deye" {
		t.Errorf("executable %q", got)
	}
	if got := unitConfigPath(unit); got != "/home/u/.config/codeye/con%fig.json" {
		t.Errorf("config %q", got)
	}
	if got := unitPathEnv(unit); got != "/opt/a b/bin:/p$$x:/q%r:/usr/bin" {
		t.Errorf("PATH %q (systemd passes $$ in Environment= as two characters)", got)
	}
	// A unit without the PATH line codeye writes is refused before anything.
	w := newUpgradeWorld(t, true)
	main := filepath.Join(w.unitDir, upgradeUnitName+".service")
	raw, _ := os.ReadFile(main)
	if err := os.WriteFile(main, []byte(strings.Replace(string(raw), "Environment=\"PATH=", "Environment=\"XPATH=", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, res, _ := w.upgrade(); code != upgradeFailedBefore || !strings.Contains(stepOf(res, "service").Detail, "no ExecStart or PATH") || len(w.calls) != 0 {
		t.Errorf("unit without PATH: exit %d %+v", code, res.Steps)
	}
}

// TC-1157: the unit files cannot be loaded (daemon-reload fails) or the
// previous release does not stop through its unit: the previous release runs
// again (or still), exit 5, and nothing of this release was started.
func TestUpgradeUnitStepFailures(t *testing.T) {
	w := newUpgradeWorld(t, true)
	before, _ := os.ReadFile(filepath.Join(w.unitDir, upgradeUnitName+".service"))
	w.systemctlFails = "daemon-reload"
	code, res, _ := w.upgrade()
	if code != upgradeFailedAfter || res.State != serviceRunningOld || stepOf(res, "units").Result != stepFailed || slices.Contains(w.calls, "new start") {
		t.Fatalf("unit write: exit %d state %s calls %v %+v", code, res.State, w.calls, res.Steps)
	}
	after, _ := os.ReadFile(filepath.Join(w.unitDir, upgradeUnitName+".service"))
	if !bytes.Equal(before, after) {
		t.Error("the previous unit was not put back")
	}
	// The previous release does not stop (work keeps the agent busy).
	w = newUpgradeWorld(t, true)
	w.stopLeavesRunning = true
	code, res, _ = w.upgrade()
	if code != upgradeFailedAfter || res.State != serviceRunningOld || stepOf(res, "stop").Result != stepFailed {
		t.Fatalf("stop: exit %d state %s %+v", code, res.State, res.Steps)
	}
	if r := w.record(); r.Phase != phaseRestored {
		t.Errorf("phase %s: a second run must start over", r.Phase)
	}
	for _, c := range w.calls {
		if strings.HasPrefix(c, "systemctl enable") || c == "new start" {
			t.Errorf("this release was installed or started although the previous one runs: %v", w.calls)
		}
	}
}

// TC-1158: a release unpacked over the previous one (same path, another
// build) counts as the previous executable gone: the backup is made with this
// executable and a failed start does not start "the previous" one.
func TestUpgradeOverThePreviousDirectory(t *testing.T) {
	w := newUpgradeWorld(t, false)
	w.oldExe = w.newExe
	w.newStartFails = true
	code, res, _ := w.upgrade()
	if code != upgradeFailedAfter || res.Backup == nil || res.Backup.MadeWith != "this" || res.State != serviceStopped {
		t.Fatalf("exit %d %+v %+v", code, res.Backup, res.Steps)
	}
	if !strings.Contains(stepOf(res, "service").Detail, "unpacked over the previous one") {
		t.Errorf("service: %s", stepOf(res, "service").Detail)
	}
}

// TC-1166: an interrupt before the first stop ends the upgrade with nothing
// changed in the service (exit 4, the record only "prepared"), and the next
// run starts over with new checks and a new backup; an interrupt after the
// first stop does not cancel the switch: it is finished and checked, and the
// command says so once on stderr.
func TestUpgradeInterrupt(t *testing.T) {
	w := newUpgradeWorld(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.cancel, w.cancelOn = cancel, "old backup"
	code, res, _ := w.upgradeCtx(ctx)
	if code != upgradeFailedBefore || res.State != serviceUnchanged || w.running != "old" || w.unitActive != "active" {
		t.Fatalf("interrupt during the backup: exit %d state %s %+v", code, res.State, res.Steps)
	}
	if s := stepOf(res, "stop"); s.Result != stepFailed || !strings.Contains(s.Detail, "nothing was changed") {
		t.Errorf("stop: %+v", s)
	}
	if !slices.Equal(w.calls, []string{"old backup"}) {
		t.Errorf("calls %v", w.calls)
	}
	if r := w.record(); r.Phase != phasePrepared {
		t.Errorf("phase %s", r.Phase)
	}
	// The prepared record is not continued: new checks and a new backup.
	w.cancel, w.calls = nil, nil
	code, res, _ = w.upgrade()
	if code != upgradeDone || res.Resumed || !slices.Contains(w.calls, "old backup") {
		t.Fatalf("after a prepared record: exit %d resumed %v calls %v", code, res.Resumed, w.calls)
	}
	if s := stepOf(res, "record"); s.Result != stepSkipped || !strings.Contains(s.Detail, "starts over") {
		t.Errorf("record: %+v", s)
	}
	// After the first stop: with and without a unit.
	for _, unit := range []bool{true, false} {
		w := newUpgradeWorld(t, unit)
		ctx, cancel := context.WithCancel(context.Background())
		w.cancel, w.cancelOn = cancel, "old stop"
		if unit {
			w.cancelOn = "systemctl stop " + upgradeUnitName + ".service"
		}
		code, res, stderr := w.upgradeCtx(ctx)
		cancel()
		if code != upgradeDone || res.State != serviceRunningNew || w.running != "new" {
			t.Fatalf("unit %v: interrupt after the stop: exit %d state %s %+v", unit, code, res.State, res.Steps)
		}
		if strings.Count(stderr, "past the point of stopping") != 1 {
			t.Errorf("unit %v: stderr %q", unit, stderr)
		}
		if r := w.record(); r.Phase != phaseFinished {
			t.Errorf("unit %v: phase %s", unit, r.Phase)
		}
	}
}

// TC-1166: codeye status reports an upgrade that touched the service and
// reached no end (phase and time, text and JSON) as the issue
// upgrade_unfinished, one whose checks after the switch failed as
// upgrade_checks_failed; a prepared, restored or finished one is no issue.
func TestStatusShowsUnfinishedUpgrade(t *testing.T) {
	w := newUpgradeWorld(t, false)
	t.Setenv("CODEYE_DATABASE_URL", "")
	at := time.Date(2026, 12, 10, 4, 5, 6, 0, time.UTC)
	for _, phase := range []string{phaseSwitching, phaseStarted, phaseLeftStopped, phaseChecksFailed, phasePrepared, phaseFinished, phaseRestored} {
		rec := upgradeRecord{SchemaVersion: "0.1", StartedAt: at, UpdatedAt: at, Phase: phase, Backup: "/b/set", Dir: "/b",
			From: upgradeRelease{Executable: w.oldExe}, To: upgradeRelease{Executable: w.newExe}}
		raw, _ := json.Marshal(rec)
		if err := w.layout.WriteRunFile(upgradeRecordFile, raw); err != nil {
			t.Fatal(err)
		}
		var out, errb bytes.Buffer
		run(context.Background(), []string{"status", "--config", w.cfg, "--format", "json"}, &out, &errb)
		var rep struct {
			Issues  []string
			Upgrade *upgradeStatus `json:"upgrade"`
		}
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		unfinished, checks := upgradeUnfinished(phase), phase == phaseChecksFailed
		if slices.Contains(rep.Issues, "upgrade_unfinished") != unfinished || slices.Contains(rep.Issues, "upgrade_checks_failed") != checks || (rep.Upgrade != nil) != (unfinished || checks) {
			t.Errorf("phase %s: issues %v upgrade %+v", phase, rep.Issues, rep.Upgrade)
		}
		if (unfinished || checks) && (rep.Upgrade.Phase != phase || !rep.Upgrade.UpdatedAt.Equal(at) || rep.Upgrade.To != w.newExe || rep.Upgrade.Backup != "/b/set" || rep.Upgrade.Log != "/b/logs/upgrade.log") {
			t.Errorf("phase %s: %+v", phase, rep.Upgrade)
		}
		out.Reset()
		run(context.Background(), []string{"status", "--config", w.cfg}, &out, &errb)
		if has := strings.Contains(out.String(), "upgrade WARNING: the upgrade from "+w.oldExe+" to "+w.newExe+" stopped in phase "+phase); has != unfinished {
			t.Errorf("phase %s text:\n%s", phase, out.String())
		}
		if has := strings.Contains(out.String(), "upgrade WARNING: "+w.newExe+" runs, but the checks after the switch") && strings.Contains(out.String(), "--accept-checks"); has != checks {
			t.Errorf("phase %s text:\n%s", phase, out.String())
		}
	}
	if !upgradeUnfinished(phaseSwitching) || upgradeUnfinished(phasePrepared) {
		t.Error("the phases that count as unfinished")
	}
}

// TC-1167: a stop that leaves the previous release running puts it back
// under the operator's care: its own start (the unit, or its codeye start)
// clears the stop mark its codeye stop left, the unit is active again, and
// the result is checked.
func TestUpgradeFailedStopProtectsThePrevious(t *testing.T) {
	for _, unit := range []bool{true, false} {
		w := newUpgradeWorld(t, unit)
		w.stopLeavesRunning = true
		code, res, _ := w.upgrade()
		if code != upgradeFailedAfter || res.State != serviceRunningOld || w.running != "old" {
			t.Fatalf("unit %v: exit %d state %s %+v", unit, code, res.State, res.Steps)
		}
		if log, _ := w.layout.ReadServiceRecovery(); log.OperatorStop != nil {
			t.Errorf("unit %v: the stop mark stayed: the watch would not restart the previous release", unit)
		}
		if unit && w.unitActive != "active" {
			t.Errorf("the unit is %s", w.unitActive)
		}
		if s := stepOf(res, "rollback"); s.Result != stepDone || !strings.Contains(s.Detail, "looked after again") {
			t.Errorf("unit %v: rollback %+v", unit, s)
		}
		if want := "old start"; !unit && !slices.Contains(w.calls, want) {
			t.Errorf("calls %v", w.calls)
		}
	}
	// The previous release's start does not clear the mark (it fails): said
	// so, not reported as done.
	w := newUpgradeWorld(t, true)
	w.stopLeavesRunning, w.oldStartFails = true, true
	if err := writeServiceUnitFiles(w.unitDir, w.oldExe, w.cfg, "/usr/local/bin:/usr/bin:/bin", upgradeUnitName, time.Minute, io.Discard); err != nil {
		t.Fatal(err)
	}
	code, res, _ := w.upgrade()
	if s := stepOf(res, "rollback"); code != upgradeFailedAfter || s.Result != stepFailed || !strings.Contains(s.Detail, "stop mark remains") || !strings.Contains(s.Detail, "is failed") {
		t.Errorf("start failed: exit %d %+v", code, s)
	}
	// Not "restored": codeye status reports it although the previous
	// release runs.
	r := w.record()
	if r.Phase != phaseRestoreIncomplete || len(r.Problems) == 0 {
		t.Errorf("record: phase %s problems %v", r.Phase, r.Problems)
	}
	up := unfinishedUpgrade(w.layout, map[string]string{instance.RoleController: w.oldExe, instance.RoleAgent: w.oldExe})
	if up == nil || upgradeIssue(up) != "upgrade_restore_incomplete" || len(up.Problems) == 0 {
		t.Errorf("status: %+v", up)
	}
}

// TC-1167: a stop that stopped everything but did not end cleanly (codeye
// stop exit 1 with recovery_required, the unit failed by its ExecStop, or the
// unit still active after two stops) does not start this release over it:
// exit 5, the service stopped, the record left_stopped and the way on named.
// One extra stop of a unit that stayed active is enough when it then stops.
func TestUpgradeStopProblems(t *testing.T) {
	for _, unit := range []bool{false, true} {
		w := newUpgradeWorld(t, unit)
		w.stopRecoveryRequired = true
		code, res, _ := w.upgrade()
		if code != upgradeFailedAfter || res.State != serviceStopped || slices.Contains(w.calls, "new start") || slices.Contains(w.calls, "systemctl start "+upgradeUnitName+".service") {
			t.Fatalf("unit %v: exit %d state %s calls %v %+v", unit, code, res.State, w.calls, res.Steps)
		}
		want := "recovery_required"
		if unit {
			want = "ended failed (result exit-code)"
		}
		if s := stepOf(res, "stop"); s.Result != stepFailed || !strings.Contains(s.Detail, want) || !strings.Contains(s.Detail, "this release was not started") {
			t.Errorf("unit %v: stop %+v", unit, s)
		}
		if r := w.record(); r.Phase != phaseLeftStopped {
			t.Errorf("unit %v: phase %s", unit, r.Phase)
		}
		if next := strings.Join(res.Next, "\n"); !strings.Contains(next, "run recover") || !strings.Contains(next, "upgrade again") {
			t.Errorf("unit %v: next %s", unit, next)
		}
		// After the recovery the next run continues from the record.
		w.stopRecoveryRequired, w.calls = false, nil
		if code, res, _ := w.upgrade(); code != upgradeDone || !res.Resumed || res.State != serviceRunningNew {
			t.Errorf("unit %v: rerun exit %d %+v", unit, code, res.Steps)
		}
	}
	stops := func(calls []string) int {
		n := 0
		for _, c := range calls {
			if c == "systemctl stop "+upgradeUnitName+".service" {
				n++
			}
		}
		return n
	}
	w := newUpgradeWorld(t, true)
	w.unitSticky = 1
	if code, _, _ := w.upgrade(); code != upgradeDone || stops(w.calls) != 2 {
		t.Errorf("active once more: exit %d calls %v", code, w.calls)
	}
	w = newUpgradeWorld(t, true)
	w.unitSticky = 2
	code, res, _ := w.upgrade()
	if s := stepOf(res, "stop"); code != upgradeFailedAfter || !strings.Contains(s.Detail, "still active after systemctl --user stop") || slices.Contains(w.calls, "systemctl start "+upgradeUnitName+".service") {
		t.Errorf("still active: exit %d %+v calls %v", code, s, w.calls)
	}
}

// TC-1168: a backup whose command exits 0 but whose set does not verify
// (the check codeye restore makes) stops the upgrade before anything is
// stopped: exit 4, no record.
func TestUpgradeVerifiesTheBackup(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.backupInvalid = true
	code, res, _ := w.upgrade()
	if code != upgradeFailedBefore || w.running != "old" || !slices.Equal(w.calls, []string{"old backup"}) {
		t.Fatalf("exit %d calls %v %+v", code, w.calls, res.Steps)
	}
	if s := stepOf(res, "backup"); s.Result != stepFailed || !strings.Contains(s.Detail, "exited 0 but the set") || !strings.Contains(s.Detail, "does not verify") {
		t.Errorf("backup: %+v", s)
	}
	if _, err := os.Stat(filepath.Join(w.layout.RunDir(), upgradeRecordFile)); !errors.Is(err, os.ErrNotExist) {
		t.Error("a record was written")
	}
	// A good set: the step names its time from the manifest.
	w = newUpgradeWorld(t, true)
	if code, res, _ := w.upgrade(); code != upgradeDone || !strings.Contains(stepOf(res, "backup").Detail, "at "+w.backupTime.Format(time.RFC3339)+", verified") {
		t.Errorf("good set: exit %d %+v", code, stepOf(res, "backup"))
	}
	if r := w.record(); !r.BackupAt.Equal(w.backupTime) {
		t.Errorf("record backup_at %v", r.BackupAt)
	}
}

// TC-1168: a record another release's upgrade left with the service stopped
// (left_stopped) is continued by a later release, without a new backup, when
// it reads the schema; a schema newer than it knows stops it with nothing
// changed. A resumed run says how old the record and the backup are.
func TestUpgradeContinuesAnotherReleasesRecord(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.schema = 23
	w.newStartMigrates, w.newStartFails = true, true
	if code, _, _ := w.upgrade(); code != upgradeFailedAfter || w.record().Phase != phaseLeftStopped {
		t.Fatal("setup")
	}
	failed := w.newExe
	// The operator unpacks the next release and runs its upgrade.
	w.newExe = writeExe(t, filepath.Join(w.base, "releases", "next"))
	w.newBuild = "0.3.0+next"
	w.newStartFails = false
	// A schema newer than the next release knows: refused, nothing touched.
	w.schema, w.calls = 25, nil
	code, res, _ := w.upgrade()
	if code != upgradeFailedBefore || len(w.calls) != 0 || !strings.Contains(stepOf(res, "database").Detail, "the schema is newer") {
		t.Fatalf("newer schema: exit %d calls %v %+v", code, w.calls, res.Steps)
	}
	if r := w.record(); r.Phase != phaseLeftStopped || r.To.Executable != failed {
		t.Errorf("the record changed: %+v", r)
	}
	w.schema = 24
	code, res, _ = w.upgrade()
	if code != upgradeDone || !res.Resumed || res.State != serviceRunningNew || w.running != "new" {
		t.Fatalf("continued: exit %d %+v", code, res.Steps)
	}
	if slices.Contains(w.calls, "old backup") || slices.Contains(w.calls, "new backup") {
		t.Errorf("a second backup: %v", w.calls)
	}
	var record []string
	for _, s := range res.Steps {
		if s.Name == "record" {
			record = append(record, s.Detail)
		}
	}
	joined := strings.Join(record, "\n")
	if !strings.Contains(joined, "this release continues it") || !strings.Contains(joined, " ago, phase left_stopped since ") || !strings.Contains(joined, "was made at "+w.backupTime.Format(time.RFC3339)) {
		t.Errorf("record steps:\n%s", joined)
	}
	if r := w.record(); r.Phase != phaseFinished || r.To.Executable != w.newExe || r.Build != w.newBuild {
		t.Errorf("record: %+v", r)
	}
	if exe := unitExecutable(readFile(t, filepath.Join(w.unitDir, upgradeUnitName+".service"))); exe != w.newExe {
		t.Errorf("the unit runs %s", exe)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TC-1169: an install whose watch timer the operator turned off keeps it off
// (no systemctl enable of the timer or of the main unit), the check after the
// switch accepts it and says so; the main unit is never enabled by the
// upgrade.
func TestUpgradeKeepsTheUnitStates(t *testing.T) {
	w := newUpgradeWorld(t, true)
	if err := writeServiceUnitFiles(w.unitDir, w.oldExe, w.cfg, "/usr/local/bin:/usr/bin:/bin", upgradeUnitName, time.Minute, io.Discard); err != nil {
		t.Fatal(err)
	}
	w.timerActive = false
	code, res, _ := w.upgrade()
	if code != upgradeDone || w.timerActive {
		t.Fatalf("exit %d timer %v %+v", code, w.timerActive, res.Steps)
	}
	for _, c := range w.calls {
		if strings.HasPrefix(c, "systemctl enable") {
			t.Errorf("enabled: %v", w.calls)
		}
	}
	if s := stepOf(res, "watch_timer"); s.Result != stepPassed || !strings.Contains(s.Detail, "as it was before the upgrade") {
		t.Errorf("watch_timer: %+v", s)
	}
	if s := stepOf(res, "units"); !strings.Contains(s.Detail, "kept as it was (inactive)") || !strings.Contains(s.Detail, "enabled state left as it was") {
		t.Errorf("units: %+v", s)
	}
	if r := w.record(); r.WatchTimerBefore != "inactive" {
		t.Errorf("record: %q", r.WatchTimerBefore)
	}
	// An active timer stays active without a new enable.
	w = newUpgradeWorld(t, true)
	if err := writeServiceUnitFiles(w.unitDir, w.oldExe, w.cfg, "/usr/local/bin:/usr/bin:/bin", upgradeUnitName, time.Minute, io.Discard); err != nil {
		t.Fatal(err)
	}
	w.timerActive = true
	if code, res, _ := w.upgrade(); code != upgradeDone || res.Unit.WatchTimer != "active" || slices.Contains(w.calls, "systemctl enable --now "+upgradeUnitName+"-watch.timer") {
		t.Errorf("active timer: exit %d calls %v", code, w.calls)
	}
}

// TC-1169: the schema cannot be read after a failed start: the previous
// release is not started, and the output names the command to try first and
// what its refusal means.
func TestUpgradeRollbackWithAnUnreadableSchema(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.schema = 23
	w.newStartFails = true
	w.during = func(verb string) {
		if verb == "start" {
			w.dbFails = true
		}
	}
	code, res, _ := w.upgrade()
	if code != upgradeFailedAfter || res.State != serviceStopped || slices.Contains(w.calls, "old start") {
		t.Fatalf("exit %d state %s calls %v", code, res.State, w.calls)
	}
	if s := stepOf(res, "rollback"); !strings.Contains(s.Detail, "the schema could not be read") {
		t.Errorf("rollback: %+v", s)
	}
	if next := strings.Join(res.Next, "\n"); !strings.Contains(next, "try the previous release first: systemctl --user start "+upgradeUnitName) || !strings.Contains(next, "database schema is newer") {
		t.Errorf("next: %s", next)
	}
}

// TC-1169: a release unpacked inside the previous release's directory is not
// counted as the previous release in the check after the switch.
func TestUpgradeNewReleaseInsideThePrevious(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.newExe = writeExe(t, filepath.Join(filepath.Dir(w.oldExe), "next"))
	if code, res, _ := w.upgrade(); code != upgradeDone || stepOf(res, "old_release").Result != stepPassed {
		t.Fatalf("exit %d %+v", code, res.Steps)
	}
	if len(w.underArgs) != 1 || w.underArgs[0] != [2]string{filepath.Dir(w.oldExe), filepath.Dir(w.newExe)} {
		t.Errorf("under %v", w.underArgs)
	}
	// processesUnder leaves out what lies inside except: a live process
	// whose executable is a copy of sleep inside dir/inner.
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep program")
	}
	dir := t.TempDir()
	inner := filepath.Join(dir, "inner")
	raw, err := os.ReadFile(sleep)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(inner, "sleep")
	if err := os.WriteFile(exe, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "60")
	if err := cmd.Start(); err != nil {
		t.Skip("cannot run a program from the temporary directory: ", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	want := "pid " + strconv.Itoa(cmd.Process.Pid) + " " + exe
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Contains(processesUnder(dir, ""), want) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if got := processesUnder(dir, ""); !slices.Contains(got, want) {
		t.Fatalf("without except: %v, want %s", got, want)
	}
	if got := processesUnder(dir, inner); slices.Contains(got, want) {
		t.Errorf("with except: %v", got)
	}
}

// TC-1169: the wait for a running service watch ends when the upgrade is
// interrupted, not only after the wait.
func TestUpgradeWatchLockWaitEndsOnInterrupt(t *testing.T) {
	w := newUpgradeWorld(t, true)
	release, err := w.layout.WatchLock()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	deps := w.deps()
	// Without the interrupt the wait would last an hour.
	deps.lockWait, deps.lockPoll = time.Hour, time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	var out, errb bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runUpgrade(ctx, deps, upgradeOptions{name: upgradeUnitName, format: "json"}, &out, &errb)
	}()
	select {
	case code := <-done:
		if code != upgradeFailedBefore || len(w.calls) != 0 || !strings.Contains(out.String(), "interrupted while waiting for the service watch") {
			t.Fatalf("exit %d calls %v\n%s", code, w.calls, out.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the wait for the watch lock did not end on the interrupt")
	}
}

// TC-1169: the managed PostgreSQL counts as stopped only when that is
// certain: no postmaster.pid, or no process (or another program) with its
// pid. A pid file that cannot be read counts as running.
func TestPostmasterAlive(t *testing.T) {
	dir := t.TempDir()
	if postmasterAlive(dir) {
		t.Error("no pid file")
	}
	pidFile := filepath.Join(dir, "postmaster.pid")
	write := func(s string) {
		if err := os.WriteFile(pidFile, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("garbage\n")
	if !postmasterAlive(dir) {
		t.Error("an unreadable pid counts as running")
	}
	write("2147483646\n/data\n")
	if postmasterAlive(dir) {
		t.Error("no such process")
	}
	write(strconv.Itoa(os.Getpid()) + "\n/data\n")
	if postmasterAlive(dir) {
		t.Error("the pid is another program's")
	}
	if err := os.Remove(pidFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(pidFile, 0o700); err != nil {
		t.Fatal(err)
	}
	if !postmasterAlive(dir) {
		t.Error("a pid file that cannot be read counts as running")
	}
}

// TC-1166: the run asks to survive a lost terminal before it does anything.
func TestUpgradeAsksToIgnoreHangup(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.hook = func(string) {
		if !w.hangupIgnored {
			t.Error("a command ran before the hang-up was ignored")
		}
	}
	if code, _, _ := w.upgrade(); code != upgradeDone || !w.hangupIgnored {
		t.Fatalf("exit %d ignored %v", code, w.hangupIgnored)
	}
}

// TC-1166: the record cannot be written when the switch begins: nothing is
// stopped (exit 4) and the record still says prepared.
func TestUpgradeRecordWriteFailsBeforeTheSwitch(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anyway")
	}
	w := newUpgradeWorld(t, true)
	run := w.layout.RunDir()
	w.hook = func(call string) {
		if call == "show "+upgradeUnitName+".service" {
			_ = os.Chmod(run, 0o500)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(run, 0o700) })
	code, res, _ := w.upgrade()
	_ = os.Chmod(run, 0o700)
	if code != upgradeFailedBefore || res.State != serviceUnchanged || w.running != "old" || w.unitActive != "active" || slices.Contains(w.calls, "systemctl stop "+upgradeUnitName+".service") {
		t.Fatalf("exit %d state %s calls %v %+v", code, res.State, w.calls, res.Steps)
	}
	if s := stepOf(res, "record"); s.Result != stepFailed || !strings.Contains(s.Detail, "nothing was changed") {
		t.Errorf("record: %+v", s)
	}
	if r := w.record(); r.Phase != phasePrepared {
		t.Errorf("phase %s", r.Phase)
	}
}

// TC-1167: the main unit's state cannot be read: before the stop the
// upgrade ends with nothing changed (exit 4); after the stop this release is
// not started over a unit whose state is unknown (exit 5, stopped).
func TestUpgradeUnitStateUnreadable(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.showFailFrom = 1
	code, res, _ := w.upgrade()
	if s := stepOf(res, "stop"); code != upgradeFailedBefore || w.running != "old" || !strings.Contains(s.Detail, "before stopping it") {
		t.Fatalf("before: exit %d %+v calls %v", code, s, w.calls)
	}
	w = newUpgradeWorld(t, true)
	w.showFailFrom = 2
	code, res, _ = w.upgrade()
	if s := stepOf(res, "stop"); code != upgradeFailedAfter || res.State != serviceStopped || !strings.Contains(s.Detail, "cannot be read after the stop") || slices.Contains(w.calls, "systemctl start "+upgradeUnitName+".service") {
		t.Fatalf("after: exit %d state %s %+v calls %v", code, res.State, s, w.calls)
	}
}

// TC-1168: a dry run over another release's record starts no database to
// read the schema and changes no file.
func TestUpgradeDryRunOverAnotherReleasesRecord(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.schema = 23
	w.newStartMigrates, w.newStartFails = true, true
	if code, _, _ := w.upgrade(); code != upgradeFailedAfter {
		t.Fatal("setup")
	}
	w.newExe = writeExe(t, filepath.Join(w.base, "releases", "next"))
	w.newBuild = "0.3.0+next"
	w.calls, w.dbStarts = nil, 0
	before := dirState(t, w.base)
	code, res, _ := w.upgrade("--dry-run")
	if code != upgradeDone || res.Outcome != outcomePlanned || w.dbStarts != 0 || len(w.calls) != 0 || stepOf(res, "database").Result != stepNotChecked {
		t.Fatalf("exit %d starts %d calls %v %+v", code, w.dbStarts, w.calls, res.Steps)
	}
	if after := dirState(t, w.base); !mapsEqual(before, after) {
		t.Error("a dry run changed files")
	}
}

// TC-1167: after a codeye stop by hand the oneshot unit stays active
// (exited); a resumed upgrade stops the unit before it starts this release
// through it, or the start would do nothing.
func TestUpgradeResumeStopsAnActiveUnit(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.stopRecoveryRequired = true
	if code, _, _ := w.upgrade(); code != upgradeFailedAfter || w.record().Phase != phaseLeftStopped {
		t.Fatal("setup")
	}
	// The operator: systemctl --user start, then codeye stop by hand.
	w.stopRecoveryRequired, w.unitActive, w.unitResult, w.calls = false, "active", "success", nil
	code, res, _ := w.upgrade()
	if code != upgradeDone || res.State != serviceRunningNew || w.running != "new" {
		t.Fatalf("exit %d state %s calls %v %+v", code, res.State, w.calls, res.Steps)
	}
	stop, start := slices.Index(w.calls, "systemctl stop "+upgradeUnitName+".service"), slices.Index(w.calls, "systemctl start "+upgradeUnitName+".service")
	if stop < 0 || start < stop {
		t.Errorf("calls %v", w.calls)
	}
}

// TC-1167: a first stop that left part of the service running and reported
// a problem, then a second stop that succeeds: no release is started over it
// (the stop's problem is carried forward), the service stays stopped.
func TestUpgradeStopProblemsCarryToTheRollback(t *testing.T) {
	w := newUpgradeWorld(t, false)
	w.stopLeavesAgent = true
	code, res, _ := w.upgrade()
	if code != upgradeFailedAfter || res.State != serviceStopped || w.running != "" || slices.Contains(w.calls, "old start") || slices.Contains(w.calls, "new start") {
		t.Fatalf("exit %d state %s calls %v %+v", code, res.State, w.calls, res.Steps)
	}
	if s := stepOf(res, "rollback"); !strings.Contains(s.Detail, "no release was started") || !strings.Contains(s.Detail, "old") {
		t.Errorf("rollback: %+v", s)
	}
	if r := w.record(); r.Phase != phaseLeftStopped {
		t.Errorf("phase %s", r.Phase)
	}
	if next := strings.Join(res.Next, "\n"); !strings.Contains(next, "run recover --id RUN_ID --confirm-cleanup") {
		t.Errorf("next: %s", next)
	}
}

// TC-1168: a resumed upgrade with the service stopped repeats the checks
// that change nothing (reports, work left of this node) before it touches the
// service, and makes a fresh backup when the record's one is older than the
// bound or the service may have run since the record; on a migrated schema
// it keeps the record's backup.
func TestUpgradeResumeRepeatsTheChecks(t *testing.T) {
	stopped := func(t *testing.T) *upgradeWorld {
		w := newUpgradeWorld(t, false)
		w.stopRecoveryRequired = true
		if code, _, _ := w.upgrade(); code != upgradeFailedAfter || w.record().Phase != phaseLeftStopped {
			t.Fatal("setup")
		}
		w.stopRecoveryRequired, w.calls = false, nil
		return w
	}
	w := stopped(t)
	w.reportsFail = true
	if code, res, _ := w.upgrade(); code != upgradeFailedBefore || len(w.calls) != 0 || stepOf(res, "reports").Result != stepFailed {
		t.Errorf("reports: exit %d calls %v %+v", code, w.calls, res.Steps)
	}
	w.reportsFail = false
	w.inFlight = []attemptReport{{ID: "a1", RunID: "r1", Status: "recovery_required"}}
	if code, res, _ := w.upgrade(); code != upgradeFailedBefore || len(w.calls) != 0 || !strings.Contains(stepOf(res, "in_flight").Detail, "r1 recovery_required") {
		t.Errorf("in flight: exit %d calls %v %+v", code, w.calls, res.Steps)
	}
	if w.record().Phase != phaseLeftStopped {
		t.Error("a failed check changed the record")
	}
	w.inFlight = nil
	// A fresh record: no new backup.
	if code, res, _ := w.upgrade(); code != upgradeDone || slices.Contains(w.calls, "old backup") {
		t.Errorf("fresh: exit %d calls %v %+v", code, w.calls, stepOf(res, "backup"))
	}
	// An old backup: made again before the switch.
	w = stopped(t)
	rec := w.record()
	old := rec.Backup
	rec.BackupAt = time.Now().Add(-7 * time.Hour)
	raw, _ := json.Marshal(rec)
	if err := w.layout.WriteRunFile(upgradeRecordFile, raw); err != nil {
		t.Fatal(err)
	}
	code, res, _ := w.upgrade()
	if code != upgradeDone || !slices.Equal(w.calls[:1], []string{"old backup"}) || res.Backup.Set == old || !strings.Contains(stepOf(res, "backup").Detail, "a fresh backup because the backup is 7h0m0s old") {
		t.Errorf("old backup: exit %d calls %v %+v", code, w.calls, stepOf(res, "backup"))
	}
	if r := w.record(); r.Backup == old || r.Backup != res.Backup.Set {
		t.Errorf("record backup %s", r.Backup)
	}
	// The previous release ran since (its start removed the stop mark).
	w = stopped(t)
	if err := w.layout.ClearOperatorStop(); err != nil {
		t.Fatal(err)
	}
	if code, res, _ := w.upgrade(); code != upgradeDone || !strings.Contains(stepOf(res, "backup").Detail, "the service may have run since") {
		t.Errorf("ran since: exit %d %+v", code, stepOf(res, "backup"))
	}
	// A migrated schema keeps the record's backup.
	w = newUpgradeWorld(t, true)
	w.schema = 23
	w.newStartMigrates, w.newStartFails = true, true
	if code, _, _ := w.upgrade(); code != upgradeFailedAfter {
		t.Fatal("setup")
	}
	w.newStartFails, w.calls = false, nil
	_ = w.layout.ClearOperatorStop()
	if code, res, _ := w.upgrade(); code != upgradeDone || slices.Contains(w.calls, "old backup") || slices.Contains(w.calls, "new backup") || stepOf(res, "backup").Result != stepSkipped {
		t.Errorf("migrated: exit %d calls %v %+v", code, w.calls, stepOf(res, "backup"))
	}
}

// TC-1168: taking over another release's record takes the watch lock before
// it starts the managed PostgreSQL for the checks.
func TestUpgradeTakeoverLocksFirst(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.schema = 23
	w.newStartMigrates, w.newStartFails = true, true
	if code, _, _ := w.upgrade(); code != upgradeFailedAfter {
		t.Fatal("setup")
	}
	w.newExe = writeExe(t, filepath.Join(w.base, "releases", "next"))
	w.newBuild = "0.3.0+next"
	release, err := w.layout.WatchLock()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	w.calls, w.dbStarts = nil, 0
	if code, res, _ := w.upgrade(); code == upgradeDone || w.dbStarts != 0 || len(w.calls) != 0 || stepOf(res, "watch_lock").Result != stepFailed {
		t.Errorf("exit %d starts %d calls %v %+v", code, w.dbStarts, w.calls, res.Steps)
	}
}

// TC-1169: without the agent's node id the in-flight check is not made and
// says why; the upgrade goes on.
func TestUpgradeInFlightWithoutANodeID(t *testing.T) {
	w := newUpgradeWorld(t, true)
	if err := os.Remove(w.layout.AgentNodeFile()); err != nil {
		t.Fatal(err)
	}
	code, res, _ := w.upgrade()
	if s := stepOf(res, "in_flight"); code != upgradeDone || s.Result != stepNotChecked || !strings.Contains(s.Detail, "no node id") {
		t.Errorf("exit %d %+v", code, s)
	}
}

// TC-1161: the failed checks are stored and named; a failed schema (or
// reports) check cannot be accepted.
func TestUpgradeAcceptChecksRefusesTheSchema(t *testing.T) {
	w := newUpgradeWorld(t, true)
	w.latest = 25 // the start does not migrate: the schema stays outdated
	code, res, _ := w.upgrade()
	if code != upgradeFailedAfter || stepOf(res, "schema").Result != stepFailed {
		t.Fatalf("exit %d %+v", code, res.Steps)
	}
	if r := w.record(); r.Phase != phaseChecksFailed || !slices.Equal(r.FailedChecks, []string{"schema"}) {
		t.Errorf("record %s %v", r.Phase, r.FailedChecks)
	}
	if next := strings.Join(res.Next, "\n"); strings.Contains(next, "--accept-checks") || !strings.Contains(next, "schema cannot be accepted") {
		t.Errorf("next: %s", next)
	}
	code, res, _ = w.upgrade("--accept-checks")
	if s := stepOf(res, "record"); code != upgradeFailedBefore || !strings.Contains(s.Detail, "cannot be accepted") || w.record().Phase != phaseChecksFailed {
		t.Errorf("accept: exit %d %+v", code, s)
	}
}

// TC-1166: an upgrade record whose previous release runs in full again is
// shown as information, without an issue; the other phases keep theirs.
func TestStatusUpgradeIssueWhenThePreviousRuns(t *testing.T) {
	w := newUpgradeWorld(t, false)
	for _, phase := range []string{phaseLeftStopped, phaseChecksFailed, phaseRestoreIncomplete} {
		rec := upgradeRecord{SchemaVersion: "0.1", Phase: phase, From: upgradeRelease{Executable: w.oldExe}, To: upgradeRelease{Executable: w.newExe}, FailedChecks: []string{"rows"}}
		raw, _ := json.Marshal(rec)
		if err := w.layout.WriteRunFile(upgradeRecordFile, raw); err != nil {
			t.Fatal(err)
		}
		prev := map[string]string{instance.RoleController: w.oldExe, instance.RoleAgent: w.oldExe}
		up := unfinishedUpgrade(w.layout, prev)
		want := ""
		if phase == phaseRestoreIncomplete {
			want = "upgrade_restore_incomplete"
		}
		if up == nil || upgradeIssue(up) != want {
			t.Errorf("%s with the previous release running: %+v", phase, up)
		}
		if up := unfinishedUpgrade(w.layout, map[string]string{}); up == nil || upgradeIssue(up) == "" || up.PreviousRuns {
			t.Errorf("%s with nothing running: %+v", phase, up)
		}
	}
}
