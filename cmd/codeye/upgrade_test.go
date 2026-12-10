package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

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
		rows: map[string]int64{"projects": 3, "reports": 7, "runs": 9}, unitActive: "inactive"}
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
		systemctl: func(_ context.Context, args ...string) error {
			w.calls = append(w.calls, "systemctl "+strings.Join(args, " "))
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
		codeye: func(_ context.Context, exe string, env []string, log string, args ...string) (int, error) {
			w.calls = append(w.calls, w.which(exe)+" "+args[0])
			w.envs = append(w.envs, env)
			return w.command(exe, args), nil
		},
		inspect: func(context.Context, *instance.Config, instance.Layout) upgradeProcs { return w.procs() },
		openDB: func(_ context.Context, _ *instance.Config, _ instance.Layout, start bool) (upgradeDB, error) {
			if !w.pg && !start {
				return nil, errors.New("the managed PostgreSQL is not running")
			}
			return &upgradeWorldDB{w: w, started: !w.pg}, nil
		},
		ready: func(string) bool { return w.running == "new" },
		under: func(string) []string {
			if w.running == "old" {
				return []string{"pid 100 " + w.oldExe}
			}
			return w.oldInUse
		},
		now: time.Now, lockWait: 0, readyWait: 0,
		pathEnv: func() string { return "/caller/bin:/usr/bin" },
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
		if err := writePrivateFile(filepath.Join(out, "manifest.json"), []byte("{}")); err != nil {
			w.t.Fatal(err)
		}
		return 0
	case "stop":
		// codeye stop by hand leaves the operator's stop mark (A135).
		if err := w.layout.MarkOperatorStop(instance.StoppedByCommand, time.Now()); err != nil {
			w.t.Fatal(err)
		}
		if w.stopLeavesRunning {
			return 1
		}
		w.running, w.pg = "", false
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
	return unitState{Load: "loaded", Active: w.unitActive}, nil
}

func (m *upgradeWorldManager) run(_ context.Context, verb, unit string) error {
	w := (*upgradeWorld)(m)
	w.calls = append(w.calls, "systemctl "+verb+" "+unit)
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
		if w.unitActive == "active" {
			// ExecStop with SERVICE_RESULT=success: the unit's mark.
			_ = w.layout.MarkOperatorStop(instance.StoppedByUnit, time.Now())
			if !w.stopLeavesRunning {
				w.running, w.pg = "", false
			}
		}
		w.unitActive = "inactive"
	case "start":
		if w.command(exe, []string{"start"}) != 0 {
			w.unitActive = "failed"
			return errors.New("exit 1")
		}
		w.unitActive = "active"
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

func (w *upgradeWorld) upgrade(args ...string) (int, upgradeResult, string) {
	w.t.Helper()
	o := upgradeOptions{name: upgradeUnitName, format: "json"}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dry-run":
			o.dryRun = true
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
	var out, errb bytes.Buffer
	code := runUpgrade(context.Background(), w.deps(), o, &out, &errb)
	var res upgradeResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		w.t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	checkUpgradeSchema(w.t, out.Bytes())
	return code, res, errb.String()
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
	want := []string{"old backup", "systemctl stop " + u + ".service", "systemctl daemon-reload", "systemctl enable " + u + ".service",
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
	code, res, stderr := w.upgrade()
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
	if s := stepOf(res, "rows"); s.Result != stepFailed || !strings.Contains(s.Detail, "projects 3 -> 2") {
		t.Errorf("rows: %+v", s)
	}
	if s := stepOf(res, "old_release"); s.Result != stepFailed || len(res.OldReleaseInUse) != 1 {
		t.Errorf("old release: %+v", s)
	}
	if r := w.record(); r.Phase != phaseStarted {
		t.Errorf("phase %s", r.Phase)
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
	for _, args := range [][]string{{"upgrade", "--format", "yaml"}, {"upgrade", "--name", "x-watch"}, {"upgrade", "--bogus"}} {
		if code := run(context.Background(), args, &out, &errb); code != upgradeUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	out.Reset()
	if code := run(context.Background(), []string{"upgrade", "--help"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "codeye upgrade [--config PATH] [--name codeye] [--dry-run] [--format text|json]") {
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
	w.systemctlFails = "enable " + upgradeUnitName + ".service"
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
