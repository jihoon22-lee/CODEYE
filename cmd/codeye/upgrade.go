package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/backup"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// `codeye upgrade` (docs/OPERATIONS.md#배포판-업그레이드, A137) moves the
// installed service to the release this executable belongs to. Run from the
// new release's directory, it finds the service (its user unit, or the
// recorded processes), checks everything before it changes anything, backs
// the data up with the previous executable, stops the previous release,
// starts this one (through the user unit when there is one) and checks the
// result. It never deletes anything and never reports a partial upgrade as
// done. A record in <state_dir>/run/upgrade.json lets a second run finish an
// upgrade that was interrupted after the service was touched.

// Exit codes of codeye upgrade.
const (
	upgradeDone         = 0
	upgradeUsage        = 2
	upgradeNothing      = 3
	upgradeFailedBefore = 4
	upgradeFailedAfter  = 5
)

// Outcomes (schemas/upgrade.schema.json).
const (
	outcomeUpgraded     = "upgraded"
	outcomePlanned      = "planned"
	outcomeNothing      = "nothing_to_upgrade"
	outcomeFailedBefore = "failed_before_switch"
	outcomeFailedAfter  = "failed_after_switch"
)

// Step results.
const (
	stepPassed     = "passed"
	stepFailed     = "failed"
	stepSkipped    = "skipped"
	stepNotChecked = "not_checked"
	stepDone       = "done"
)

// Phases of the upgrade record. prepared: backed up, the service not touched
// yet (a later run starts over); switching onward: the first stop has begun.
const (
	phasePrepared    = "prepared"
	phaseSwitching   = "switching"
	phaseStarted     = "started"
	phaseFinished    = "finished"
	phaseRestored    = "restored"
	phaseLeftStopped = "left_stopped"
	// phaseChecksFailed: this release runs, a check after the switch failed;
	// the operator decides (run again to repeat the checks, or accept them).
	phaseChecksFailed = "checks_failed"
	// phaseRestoreIncomplete: the previous release runs, but bringing it
	// back under its unit and the service watch did not hold.
	phaseRestoreIncomplete = "restore_incomplete"
)

// Final states of the service.
const (
	serviceUnchanged  = "unchanged"
	serviceRunningNew = "running_new"
	serviceRunningOld = "running_old"
	serviceStopped    = "stopped"
)

const upgradeRecordFile = "upgrade.json"

type upgradeRelease struct {
	Executable string `json:"executable"`
	Version    string `json:"version"`
	// Exists says whether the executable is still on disk (the previous
	// release's directory may have been removed).
	Exists bool `json:"exists"`
}

type upgradeStep struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Detail string `json:"detail,omitempty"`
}

type upgradeUnitView struct {
	Name string `json:"name"`
	File string `json:"file"`
	// WatchTimer is the ActiveState of NAME-watch.timer after the upgrade
	// ("" before it was asked).
	WatchTimer string `json:"watch_timer,omitempty"`
}

type upgradeSchemaView struct {
	Before *int `json:"before"`
	After  *int `json:"after"`
	Latest int  `json:"latest"`
}

type upgradeBackupView struct {
	Dir string `json:"dir"`
	Set string `json:"set"`
	// MadeWith: previous (the previous executable) or this (it was gone).
	MadeWith string `json:"made_with"`
}

type upgradeRowCount struct {
	Table  string `json:"table"`
	Before int64  `json:"before"`
	After  *int64 `json:"after"`
}

type upgradeDatabaseView struct {
	Source string `json:"source"`
	BinDir string `json:"bin_dir"`
	// Postmaster is the running postmaster's executable ("" when it cannot
	// be read); it decides where the service's PostgreSQL runs from.
	Postmaster string `json:"postmaster"`
}

// upgradeResult is the JSON output (schemas/upgrade.schema.json).
type upgradeResult struct {
	SchemaVersion   string               `json:"schema_version"`
	Outcome         string               `json:"outcome"`
	DryRun          bool                 `json:"dry_run"`
	Resumed         bool                 `json:"resumed"`
	Config          string               `json:"config"`
	Unit            *upgradeUnitView     `json:"unit"`
	From            upgradeRelease       `json:"from"`
	To              upgradeRelease       `json:"to"`
	Steps           []upgradeStep        `json:"steps"`
	Schema          upgradeSchemaView    `json:"schema"`
	Backup          *upgradeBackupView   `json:"backup"`
	Rows            []upgradeRowCount    `json:"rows"`
	Database        *upgradeDatabaseView `json:"database"`
	OldReleaseDir   string               `json:"old_release_dir"`
	OldReleaseInUse []string             `json:"old_release_in_use"`
	State           string               `json:"state"`
	Next            []string             `json:"next"`
}

// upgradeRecord is <state_dir>/run/upgrade.json: what a second run needs
// once the unit no longer names the previous executable.
type upgradeRecord struct {
	SchemaVersion string         `json:"schema_version"`
	StartedAt     time.Time      `json:"started_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	Phase         string         `json:"phase"`
	Config        string         `json:"config"`
	Unit          string         `json:"unit,omitempty"`
	UnitPath      string         `json:"unit_path,omitempty"`
	UnitFiles     []string       `json:"unit_files"`
	From          upgradeRelease `json:"from"`
	To            upgradeRelease `json:"to"`
	Build         string         `json:"build"`
	Dir           string         `json:"dir"`
	Backup        string         `json:"backup_set"`
	BackupWith    string         `json:"backup_made_with"`
	BackupAt      time.Time      `json:"backup_at"`
	// WatchTimerBefore is the watch timer's ActiveState before the upgrade
	// ("" when the install had no watch timer).
	WatchTimerBefore string           `json:"watch_timer_before,omitempty"`
	SchemaBefore     int              `json:"schema_before"`
	RowsBefore       map[string]int64 `json:"rows_before"`
	// FailedChecks are the checks after the switch that failed
	// (checks_failed).
	FailedChecks []string `json:"failed_checks,omitempty"`
	// Problems is what is still wrong when the upgrade ended without the
	// state it wanted (restore_incomplete).
	Problems []string `json:"problems,omitempty"`
}

// upgradeProcs is what runs of the service.
type upgradeProcs struct {
	controller, agent *instance.Record
	postgres          bool
}

func (p upgradeProcs) anyRunning() bool {
	return p.controller != nil || p.agent != nil || p.postgres
}

// runsBuild: both processes run exe in build.
func (p upgradeProcs) runsBuild(exe, build string) bool {
	return p.controller != nil && p.agent != nil && p.controller.Executable == exe && p.agent.Executable == exe &&
		p.controller.Version == build && p.agent.Version == build
}

// upgradeDB is the service database as the upgrade reads it.
type upgradeDB interface {
	schema(ctx context.Context) (postgres.SchemaState, error)
	rows(ctx context.Context) (map[string]int64, error)
	inFlight(ctx context.Context, node string) ([]attemptReport, error)
	verifyReports(ctx context.Context) (verifyResult, int)
	// programs: database.source and the directory of the PostgreSQL programs
	// this process resolves, and the running postmaster's executable ("" when
	// it cannot be read).
	programs() (source, dir, postmaster string)
	close()
}

// upgradeDeps is the world outside the upgrade's decisions (tests replace it).
type upgradeDeps struct {
	exe     func() (string, error)
	build   func() string
	unitDir func() (string, error)
	manager userManager
	// systemctl is one systemctl --user call (daemon-reload, enable...).
	systemctl func(ctx context.Context, args ...string) error
	// codeye runs a codeye executable with env, its output appended to log.
	codeye  func(ctx context.Context, exe string, env []string, log string, args ...string) (int, error)
	inspect func(ctx context.Context, cfg *instance.Config, layout instance.Layout) upgradeProcs
	// openDB opens the service database; start: a stopped managed
	// PostgreSQL is started for the read (closed again by close).
	openDB func(ctx context.Context, cfg *instance.Config, layout instance.Layout, start bool) (upgradeDB, error)
	ready  func(origin string) bool
	// under lists this user's processes whose executable is inside dir and
	// not inside except.
	under    func(dir, except string) []string
	now      func() time.Time
	lockWait time.Duration
	// lockPoll is how often a held watch lock is tried again.
	lockPoll time.Duration
	// hangup makes the process survive a lost terminal for the whole run.
	hangup func()
	// readyWait bounds the wait for the service address after the start.
	readyWait time.Duration
	pathEnv   func() string
}

func realUpgradeDeps() upgradeDeps {
	return upgradeDeps{
		exe: instanceExecutable, build: buildID,
		unitDir: userUnitDir, manager: systemctlManager{},
		systemctl: func(ctx context.Context, args ...string) error {
			var buf strings.Builder
			if err := systemctlCapture(ctx, &buf, 2*time.Minute, args...); err != nil {
				if msg := strings.TrimSpace(firstLine(buf.String())); msg != "" {
					return fmt.Errorf("%w: %s", err, msg)
				}
				return err
			}
			return nil
		},
		codeye: runCodeyeChild, inspect: inspectForUpgrade, openDB: openUpgradeDB,
		ready: func(origin string) bool { _, ok := httpReady(origin); return ok },
		under: processesUnder, now: time.Now, lockWait: 60 * time.Second, lockPoll: time.Second, readyWait: 30 * time.Second,
		hangup:  ignoreHangup,
		pathEnv: func() string { return os.Getenv("PATH") },
	}
}

func cmdUpgrade(ctx context.Context, args []string, out, stderr io.Writer) int {
	var o upgradeOptions
	if !parse("upgrade", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&o.config, "config", "", "")
		fs.StringVar(&o.name, "name", "codeye", "")
		fs.BoolVar(&o.dryRun, "dry-run", false, "")
		fs.StringVar(&o.format, "format", "text", "")
		fs.BoolVar(&o.acceptChecks, "accept-checks", false, "")
	}) {
		return upgradeUsage
	}
	switch {
	case o.acceptChecks && o.dryRun:
		fmt.Fprintln(stderr, "--accept-checks and --dry-run do not go together")
		return upgradeUsage
	case o.format != "text" && o.format != "json":
		fmt.Fprintln(stderr, "--format must be text or json")
		return upgradeUsage
	case !serviceName.MatchString(o.name) || strings.HasSuffix(o.name, "-watch"):
		fmt.Fprintln(stderr, "--name must be lower-case letters, digits and dashes, not ending in -watch")
		return upgradeUsage
	}
	if runtime.GOOS != "linux" {
		fmt.Fprintln(stderr, "codeye upgrade works on Linux only, like the other service commands")
		return upgradeFailedBefore
	}
	return runUpgrade(ctx, realUpgradeDeps(), o, out, stderr)
}

type upgradeOptions struct {
	config, name, format string
	dryRun               bool
	// acceptChecks: the operator accepts the failed checks after the switch
	// of an upgrade that left this release running (phase checks_failed).
	acceptChecks bool
}

// upgrader holds one run of the upgrade.
type upgrader struct {
	d        upgradeDeps
	o        upgradeOptions
	res      *upgradeResult
	progress io.Writer
	stderr   io.Writer

	cfg      *instance.Config
	layout   instance.Layout
	build    string
	unitDir  string
	units    map[string][]byte
	unitPath string
	rec      *upgradeRecord
	// adopted: the record was another release's unfinished upgrade.
	adopted bool
	release func()
	// log is <upgrade dir>/logs/upgrade.log once the directory exists: the
	// steps stay readable when the terminal went away.
	log io.WriteCloser
	// stopNotice ends the interrupt notice of the committed switch;
	// noticeDone is closed once a started notice has been written.
	stopNotice func() bool
	noticeDone chan struct{}
	// errMu orders the writes to stderr: the interrupt notice is written
	// from its own goroutine.
	errMu sync.Mutex
	// timerBefore: the watch timer's ActiveState before ("" without one).
	timerBefore string
	// recordFailed: a write of the record failed after the switch began.
	recordFailed bool
	// stopProblems are what the stops of this run reported although they
	// may have stopped everything (A137: a stop problem leaves the service
	// stopped).
	stopProblems []string
}

func runUpgrade(ctx context.Context, d upgradeDeps, o upgradeOptions, out, stderr io.Writer) int {
	u := &upgrader{d: d, o: o, stderr: stderr, progress: io.Discard,
		res: &upgradeResult{SchemaVersion: "0.1", DryRun: o.dryRun, Steps: []upgradeStep{}, Rows: []upgradeRowCount{}, OldReleaseInUse: []string{}, Next: []string{}, State: serviceUnchanged}}
	if o.format == "text" {
		u.progress = out
	}
	// A dropped terminal must not end the upgrade half way (A137).
	if d.hangup != nil {
		d.hangup()
	}
	u.run(ctx)
	if u.stopNotice != nil && !u.stopNotice() {
		// The notice had begun: it is written before the command returns.
		<-u.noticeDone
	}
	if u.release != nil {
		u.release()
	}
	if u.log != nil {
		fmt.Fprintf(u.log, "outcome %s, service %s\n", u.res.Outcome, u.res.State)
		_ = u.log.Close()
	}
	if o.format == "json" {
		_ = printJSON(out, u.res)
	} else {
		u.printSummary(out)
	}
	switch u.res.Outcome {
	case outcomeUpgraded, outcomePlanned:
		return upgradeDone
	case outcomeNothing:
		return upgradeNothing
	case outcomeFailedAfter:
		return upgradeFailedAfter
	}
	return upgradeFailedBefore
}

// warn writes one line to stderr.
func (u *upgrader) warn(line string) {
	u.errMu.Lock()
	defer u.errMu.Unlock()
	fmt.Fprintln(u.stderr, line)
}

func (u *upgrader) step(name, result, detail string) {
	u.res.Steps = append(u.res.Steps, upgradeStep{Name: name, Result: result, Detail: detail})
	line := fmt.Sprintf("%-18s %s", name, result)
	if detail != "" {
		line += ": " + detail
	}
	fmt.Fprintln(u.progress, line)
	if u.log != nil {
		fmt.Fprintln(u.log, u.d.now().UTC().Format(time.RFC3339), line)
	}
}

func (u *upgrader) failBefore(name, detail string) {
	u.step(name, stepFailed, detail)
	u.res.Outcome = outcomeFailedBefore
}

func (u *upgrader) next(format string, a ...any) {
	u.res.Next = append(u.res.Next, fmt.Sprintf(format, a...))
}

// run decides and acts; the outcome and the state end up in u.res.
func (u *upgrader) run(ctx context.Context) {
	newExe, err := u.d.exe()
	if err != nil {
		u.failBefore("service", "cannot resolve this codeye executable")
		return
	}
	u.build = u.d.build()
	u.res.To = upgradeRelease{Executable: newExe, Version: u.build, Exists: true}
	if !u.findService(newExe) {
		return
	}
	procs := u.d.inspect(ctx, u.cfg, u.layout)
	if u.o.acceptChecks {
		u.accept(procs)
		return
	}
	if rec := u.readRecord(); rec != nil {
		switch {
		case rec.Phase == phasePrepared:
			u.step("record", stepSkipped, fmt.Sprintf("an earlier upgrade prepared at %s did not touch the service; this run starts over with new checks and a new backup", rec.StartedAt.Format(time.RFC3339)))
		case rec.Phase == phaseChecksFailed && rec.To.Executable == newExe && rec.Build == u.build:
			// The checks after the switch are repeated.
			u.rec = rec
		case !upgradeUnfinished(rec.Phase):
		case rec.To.Executable == newExe && rec.Build == u.build:
			u.rec = rec
		case procs.controller == nil && procs.agent == nil:
			// Another release's upgrade left the service stopped (perhaps on
			// a schema it migrated): this release continues it.
			u.step("record", stepPassed, fmt.Sprintf("the upgrade from %s to %s (%s) stopped in phase %s at %s with the service stopped; this release continues it, and the backup %s stays the way back",
				rec.From.Version, rec.To.Version, rec.To.Executable, rec.Phase, rec.UpdatedAt.Format(time.RFC3339), rec.Backup))
			rec.To, rec.Build = u.res.To, u.build
			u.rec = rec
			u.adopted = true
		default:
			u.step("record", stepSkipped, fmt.Sprintf("an earlier upgrade to %s (%s) did not finish; the service runs, so this run starts over from what runs", rec.To.Version, rec.To.Executable))
		}
	}
	if u.rec != nil {
		// Nothing was switched when the previous release still runs in
		// full: the record (its backup, counts and checks) may be old, so
		// the upgrade starts over.
		if p := u.rec.From.Executable; procs.controller != nil && procs.agent != nil && procs.controller.Executable == p && procs.agent.Executable == p && p != newExe {
			u.step("record", stepSkipped, "the previous release still runs; the upgrade recorded at "+u.rec.StartedAt.Format(time.RFC3339)+" starts over")
			u.rec = nil
		} else {
			u.resume(ctx)
			return
		}
	}
	if procs.runsBuild(newExe, u.build) {
		u.res.From = u.res.To
		u.step("service", stepPassed, "the service already runs this executable and build")
		if u.units != nil {
			if exe := unitExecutable(string(u.units[u.o.name+".service"])); exe != newExe {
				u.next("the unit %s still runs %s: %s service install --config %s, then systemctl --user restart %s", u.o.name, exe, newExe, u.res.Config, u.o.name)
			}
		}
		u.res.Outcome = outcomeNothing
		return
	}
	if procs.controller == nil || procs.agent == nil {
		u.failBefore("service", "the service is not running (controller and agent both needed); start it with the release it runs (codeye start or systemctl --user start "+u.o.name+") and run the upgrade again")
		return
	}
	from := procs.controller.Executable
	if procs.agent.Executable != from {
		u.failBefore("service", fmt.Sprintf("the controller runs %s and the agent %s; run codeye up with one of them first", from, procs.agent.Executable))
		return
	}
	// A release unpacked over the previous one replaced its executable: the
	// previous build is gone although the path exists.
	u.res.From = upgradeRelease{Executable: from, Version: versionText(procs.controller.Version), Exists: fileExists(from) && from != newExe}
	u.res.OldReleaseDir = filepath.Dir(from)
	detail := "runs " + from
	if u.units != nil {
		detail += " under the user unit " + u.o.name + ".service"
		if exe := unitExecutable(string(u.units[u.o.name+".service"])); exe != from {
			detail += " (the unit names " + exe + "; the service was started outside it and will run under it)"
		}
	} else {
		detail += " without a user unit"
	}
	switch {
	case from == newExe:
		detail += "; this release was unpacked over the previous one, so the previous executable is gone"
	case !u.res.From.Exists:
		detail += "; the previous executable is gone"
	}
	u.step("service", stepPassed, detail)
	db := u.preChecks(ctx, newExe)
	if u.res.Outcome == "" && u.o.dryRun {
		u.res.Outcome = outcomePlanned
		u.plan()
	}
	if u.res.Outcome != "" {
		if db != nil {
			db.close()
		}
		return
	}
	ok := u.backup(ctx, db)
	// The database connection is closed before the service (and its
	// PostgreSQL) stops.
	db.close()
	if ok {
		u.switchOver(ctx)
	}
}

// findService reads the unit and the configuration.
func (u *upgrader) findService(newExe string) bool {
	dir, err := u.d.unitDir()
	if err != nil {
		u.failBefore("service", "cannot find the user configuration directory")
		return false
	}
	u.unitDir = dir
	units, err := readServiceUnits(dir, u.o.name)
	if err != nil {
		u.failBefore("service", err.Error())
		return false
	}
	main, ok := units[u.o.name+".service"]
	if ok {
		u.units = units
		u.res.Unit = &upgradeUnitView{Name: u.o.name, File: filepath.Join(dir, u.o.name+".service")}
		u.unitPath = unitPathEnv(string(main))
		if u.unitPath == "" || unitExecutable(string(main)) == "" {
			u.failBefore("service", "the unit "+u.res.Unit.File+" has no ExecStart or PATH line codeye wrote; run service install with the release it runs first")
			return false
		}
	}
	config := u.o.config
	switch {
	case config != "":
		if abs, err := filepath.Abs(config); err == nil {
			config = abs
		}
		if ok && unitConfigPath(string(main)) != config {
			u.failBefore("service", fmt.Sprintf("the unit %s runs the configuration %s, not %s; give --name of this installation's unit", u.res.Unit.File, unitConfigPath(string(main)), config))
			return false
		}
	case ok && unitConfigPath(string(main)) != "":
		config = unitConfigPath(string(main))
	default:
		if config, err = instanceConfigPath(""); err != nil {
			u.failBefore("config", err.Error())
			return false
		}
	}
	u.res.Config = config
	cfg, err := instance.Load(config, knownTools())
	if err != nil {
		u.failBefore("config", "this release cannot load "+config+": "+err.Error())
		return false
	}
	u.cfg = cfg
	u.layout = completeConfig(cfg)
	u.step("config", stepPassed, "this release loads "+config)
	if !cfg.Managed() {
		u.failBefore("database", "database.mode external: the schema is migrated by the operator (codeye migrate) and the service environment has no CODEYE_DATABASE_URL; follow the manual procedure in docs/OPERATIONS.md")
		return false
	}
	return true
}

// upgradeUnfinished: the phase of a record whose service was touched and
// whose upgrade did not reach an end (codeye status reports it).
func upgradeUnfinished(phase string) bool {
	return phase == phaseSwitching || phase == phaseStarted || phase == phaseLeftStopped
}

// accept ends an upgrade whose checks after the switch failed, on the
// operator's word: this release must run and the record must be this
// release's checks_failed one. Nothing else is changed.
func (u *upgrader) accept(procs upgradeProcs) {
	rec := u.readRecord()
	switch {
	case rec == nil:
		u.failBefore("record", "there is no upgrade record to accept")
		return
	case rec.Phase != phaseChecksFailed || rec.To.Executable != u.res.To.Executable || rec.Build != u.build:
		u.failBefore("record", fmt.Sprintf("the upgrade record (to %s, phase %s) is not this release's upgrade with failed checks; nothing to accept", rec.To.Executable, rec.Phase))
		return
	case !procs.runsBuild(u.res.To.Executable, u.build):
		u.failBefore("service", "this release does not run; run "+u.res.To.Executable+" upgrade to continue instead")
		return
	case len(unacceptable(rec.FailedChecks)) > 0:
		u.failBefore("record", fmt.Sprintf("the failed checks %s cannot be accepted (%s: the schema and the stored reports are not for an operator to wave through); fix the cause or restore the backup, then run %s upgrade again", strings.Join(rec.FailedChecks, ", "), strings.Join(unacceptable(rec.FailedChecks), ", "), u.res.To.Executable))
		return
	}
	u.rec = rec
	u.res.From = rec.From
	u.res.From.Exists = fileExists(rec.From.Executable)
	u.res.Backup = &upgradeBackupView{Dir: rec.Dir, Set: rec.Backup, MadeWith: rec.BackupWith}
	if err := u.writeRecord(phaseFinished); err != nil {
		u.failBefore("record", "cannot write the upgrade record: "+err.Error())
		return
	}
	u.step("record", stepPassed, fmt.Sprintf("the operator accepted the checks that failed at %s (%s); the upgrade to %s is finished", rec.UpdatedAt.Format(time.RFC3339), orNone(strings.Join(rec.FailedChecks, ", ")), u.res.To.Version))
	u.res.State = serviceRunningNew
	u.res.Outcome = outcomeUpgraded
}

// unacceptable lists the failed checks --accept-checks refuses: a schema
// that is not current, stored reports this release does not open, and a
// record that could not be written (its state is unknown). The others (rows,
// the address, the PostgreSQL programs, the previous release's directory, the
// watch timer, the processes) are for the operator to judge.
func unacceptable(failed []string) []string {
	var out []string
	for _, f := range failed {
		if f == "schema" || f == "reports_after" || f == "record" {
			out = append(out, f)
		}
	}
	return out
}

func (u *upgrader) readRecord() *upgradeRecord {
	raw, err := os.ReadFile(filepath.Join(u.layout.RunDir(), upgradeRecordFile))
	if err != nil {
		return nil
	}
	var r upgradeRecord
	if json.Unmarshal(raw, &r) != nil || r.SchemaVersion != "0.1" {
		u.step("record", stepSkipped, "the upgrade record "+filepath.Join(u.layout.RunDir(), upgradeRecordFile)+" cannot be read; this run starts over")
		return nil
	}
	return &r
}

func (u *upgrader) writeRecord(phase string) error {
	u.rec.Phase, u.rec.UpdatedAt = phase, u.d.now().UTC()
	raw, err := json.MarshalIndent(u.rec, "", "  ")
	if err != nil {
		return err
	}
	return u.layout.WriteRunFile(upgradeRecordFile, append(raw, '\n'))
}

// preChecks runs every check that changes nothing. It returns the open
// database (nil when it could not be opened).
func (u *upgrader) preChecks(ctx context.Context, newExe string) upgradeDB {
	failed := false
	fail := func(name, detail string) { u.step(name, stepFailed, detail); failed = true }
	newDir, oldDir := filepath.Dir(newExe), filepath.Dir(u.res.From.Executable)
	// This release's files.
	switch n, err := verifySums(newDir); {
	case errors.Is(err, os.ErrNotExist):
		u.step("checksums", stepNotChecked, "no SHA256SUMS beside "+newExe)
	case err != nil:
		fail("checksums", err.Error())
	default:
		u.step("checksums", stepPassed, fmt.Sprintf("%d files match SHA256SUMS", n))
	}
	// Paths of the configuration inside the previous release.
	var inside []string
	if oldDir != newDir {
		if u.cfg.WebDir != "" && pathWithin(u.cfg.WebDir, oldDir) {
			inside = append(inside, "web_dir "+u.cfg.WebDir)
		}
		if p := u.cfg.Database.PostgresBinDir; p != "" && pathWithin(p, oldDir) {
			inside = append(inside, "database.postgres_bin_dir "+p)
		}
	}
	if len(inside) > 0 {
		fail("release_paths", "the configuration points into the previous release ("+strings.Join(inside, ", ")+"); point it at this release (or remove web_dir) and run again")
	} else {
		u.step("release_paths", stepPassed, "the configuration names no path inside the previous release")
	}
	dbCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	db, err := u.d.openDB(dbCtx, u.cfg, u.layout, false)
	cancel()
	if err != nil {
		fail("database", "cannot read the service database: "+err.Error())
		u.step("in_flight", stepSkipped, "")
		u.step("reports", stepSkipped, "")
	} else {
		st, err := db.schema(ctx)
		switch {
		case err != nil:
			fail("database", "cannot read the schema: "+err.Error())
		case st.State == "newer":
			fail("database", fmt.Sprintf("the schema (migration %d) is newer than this release (%d); this would be a downgrade", st.Applied, st.Latest))
		case st.State != "current" && st.State != "outdated":
			fail("database", fmt.Sprintf("the schema is %s (applied %d, this release %d)", st.State, st.Applied, st.Latest))
		default:
			before := st.Applied
			u.res.Schema = upgradeSchemaView{Before: &before, Latest: st.Latest}
			what := "no migration"
			if st.Applied < st.Latest {
				what = fmt.Sprintf("the start migrates %d -> %d", st.Applied, st.Latest)
			}
			u.step("database", stepPassed, fmt.Sprintf("schema %d, this release %d (%s)", st.Applied, st.Latest, what))
		}
		node, nodeErr := u.layout.AgentNodeID()
		if node == "" {
			reason := "this installation's agent has no node id yet"
			if nodeErr != nil {
				reason = "the agent's node id cannot be read: " + nodeErr.Error()
			}
			u.step("in_flight", stepNotChecked, reason+"; the work in flight was not checked")
		} else if a, err := db.inFlight(ctx, node); err != nil {
			fail("in_flight", "cannot read the work in flight: "+err.Error())
		} else if len(a) > 0 {
			ids := []string{}
			for _, x := range a {
				ids = append(ids, x.RunID)
			}
			fail("in_flight", fmt.Sprintf("%d attempt(s) in flight (runs %s); run the upgrade when codeye status shows none", len(a), strings.Join(ids, ", ")))
		} else {
			u.step("in_flight", stepPassed, "no work in flight")
		}
		if failed {
			u.step("reports", stepSkipped, "")
		} else if r, code := db.verifyReports(ctx); code != verifyAllOpened {
			detail := fmt.Sprintf("this release does not open every stored report (%s: %d opened, %d failed)", r.Outcome, r.Opened, r.Failed)
			if r.RefusedBecause != "" {
				detail += " refused: " + r.RefusedBecause
			}
			fail("reports", detail+"; see codeye report verify --config "+u.res.Config)
		} else {
			u.step("reports", stepPassed, fmt.Sprintf("this release opens all %d stored report revisions", r.Opened))
		}
	}
	if !failed && u.o.dryRun {
		// A dry run creates no file, the lock file included.
		switch free, err := u.layout.WatchLockFree(); {
		case err != nil:
			fail("watch_lock", err.Error())
		case !free:
			u.step("watch_lock", stepPassed, "a service watch runs now; the upgrade waits up to "+u.d.lockWait.String()+" for it")
		default:
			u.step("watch_lock", stepPassed, "free")
		}
	} else if !failed {
		release, err := u.watchLock(ctx)
		if err != nil {
			fail("watch_lock", err.Error())
		} else {
			u.release = release
			u.step("watch_lock", stepPassed, "held until the upgrade ends; the service watch does nothing meanwhile")
		}
	}
	if failed {
		u.res.Outcome = outcomeFailedBefore
		u.next("nothing was changed; fix the failed check and run the upgrade again")
	}
	return db
}

// watchLock takes the service watch's lock (A135), waiting for a running
// watch up to lockWait.
func (u *upgrader) watchLock(ctx context.Context) (func(), error) {
	deadline := u.d.now().Add(u.d.lockWait)
	for {
		if ctx.Err() != nil {
			return nil, errors.New("interrupted while waiting for the service watch; nothing was changed")
		}
		release, err := u.layout.WatchLock()
		if err == nil {
			return release, nil
		}
		if !errors.Is(err, instance.ErrBusy) {
			return nil, err
		}
		if !u.d.now().Before(deadline) {
			return nil, errors.New("a service watch held its lock for longer than " + u.d.lockWait.String() + " (it may be recovering the service); run the upgrade again later")
		}
		select {
		case <-ctx.Done():
		case <-time.After(u.d.lockPoll):
		}
	}
}

func (u *upgrader) plan() {
	from, to := u.res.From.Executable, u.res.To.Executable
	backupWith := from
	if !u.res.From.Exists {
		backupWith = to + " (the previous executable is gone)"
	}
	u.next("back up with %s into %s/codeye-upgrade-<UTC>/, with copies of the configuration and the unit files", backupWith, backupDirOf(u.cfg))
	if u.units != nil {
		u.next("systemctl --user stop %s (the previous release's codeye stop), then write the unit files for %s and systemctl --user start %s", u.o.name, to, u.o.name)
	} else {
		u.next("%s stop, then %s start (without a user unit)", from, to)
	}
	u.next("then check the processes, the schema, the stored reports, the row counts and the address")
}

// backup writes the backup set with the previous executable (this one when
// it is gone), the copies of the configuration and the unit files, counts the
// rows and writes the upgrade record.
func (u *upgrader) backup(ctx context.Context, db upgradeDB) bool {
	stamp := u.d.now().UTC().Format("20060102T150405Z")
	dir := filepath.Join(backupDirOf(u.cfg), "codeye-upgrade-"+stamp)
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		u.failBefore("backup", "cannot create "+filepath.Dir(dir))
		return false
	}
	// A second run within the same second gets its own directory.
	base := dir
	err := os.Mkdir(dir, 0o700)
	for n := 2; errors.Is(err, os.ErrExist) && n < 100; n++ {
		dir = base + "-" + strconv.Itoa(n)
		err = os.Mkdir(dir, 0o700)
	}
	if err != nil {
		u.failBefore("backup", "cannot create "+dir)
		return false
	}
	if f, err := openAppend(u.logFile(dir, "upgrade")); err == nil {
		u.log = f
		for _, st := range u.res.Steps {
			fmt.Fprintf(u.log, "%s %-18s %s: %s\n", u.d.now().UTC().Format(time.RFC3339), st.Name, st.Result, st.Detail)
		}
	}
	set := filepath.Join(dir, "backup")
	with, made := u.res.From.Executable, "previous"
	if !u.res.From.Exists {
		with, made = u.res.To.Executable, "this"
	}
	u.res.Backup = &upgradeBackupView{Dir: dir, Set: set, MadeWith: made}
	bctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	code, err := u.d.codeye(bctx, with, u.childEnv(), u.logFile(dir, "backup"), "backup", "--config", u.res.Config, "--output", set, "--format", "json")
	cancel()
	if err != nil || code != 0 {
		u.failBefore("backup", fmt.Sprintf("%s backup failed (exit %d%s); see %s", with, code, errText(err), u.logFile(dir, "backup")))
		u.next("nothing was changed in the service")
		return false
	}
	// The exit code alone is not the backup: the set must be there and pass
	// the check codeye restore makes before it restores (every release since
	// v0.1.0 writes the same set format, which this release reads).
	verified, err := backup.Verify(set)
	if err != nil {
		u.failBefore("backup", fmt.Sprintf("%s backup exited 0 but the set %s does not verify: %v; see %s", with, set, err, u.logFile(dir, "backup")))
		u.next("nothing was changed in the service")
		return false
	}
	backupAt := verified.Manifest.CreatedAt
	if err := copyPrivate(u.res.Config, filepath.Join(dir, "config", filepath.Base(u.res.Config))); err != nil {
		u.failBefore("backup", "cannot copy the configuration: "+err.Error())
		return false
	}
	var saved []string
	for f, data := range u.units {
		if err := writePrivateFile(filepath.Join(dir, "systemd", f), data); err != nil {
			u.failBefore("backup", "cannot copy the unit file "+f+": "+err.Error())
			return false
		}
		saved = append(saved, f)
	}
	sort.Strings(saved)
	detail := fmt.Sprintf("set %s made with %s at %s, verified (dump and %d artifact contents by sha256)", set, with, backupAt.Format(time.RFC3339), len(verified.Blobs))
	if made == "this" {
		detail += " (the previous executable is gone: restore it with this release or a later one; its schema is the one before the upgrade)"
	}
	u.step("backup", stepDone, detail)
	rows, err := db.rows(ctx)
	if err != nil {
		u.failBefore("counts", "cannot count the rows: "+err.Error())
		return false
	}
	for _, t := range sortedTables(rows) {
		u.res.Rows = append(u.res.Rows, upgradeRowCount{Table: t, Before: rows[t]})
	}
	u.step("counts", stepDone, fmt.Sprintf("%d tables counted", len(rows)))
	before := 0
	if u.res.Schema.Before != nil {
		before = *u.res.Schema.Before
	}
	u.rec = &upgradeRecord{SchemaVersion: "0.1", StartedAt: u.d.now().UTC(), Config: u.res.Config, UnitFiles: saved,
		From: u.res.From, To: u.res.To, Build: u.build, Dir: dir, Backup: set, BackupWith: made, BackupAt: backupAt, SchemaBefore: before, RowsBefore: rows}
	if u.units != nil {
		u.rec.Unit, u.rec.UnitPath = u.o.name, u.unitPath
		if _, ok := u.units[u.o.name+"-watch.timer"]; ok {
			st, err := u.d.manager.show(ctx, u.o.name+"-watch.timer")
			if err != nil {
				u.failBefore("units", "cannot read the state of "+u.o.name+"-watch.timer: "+err.Error())
				return false
			}
			u.rec.WatchTimerBefore = st.Active
		}
	}
	if err := u.writeRecord(phasePrepared); err != nil {
		u.failBefore("record", "cannot write the upgrade record: "+err.Error())
		return false
	}
	return true
}

// resume continues an upgrade whose record names this executable.
func (u *upgrader) resume(ctx context.Context) {
	r := u.rec
	u.res.Resumed = true
	u.res.From = r.From
	u.res.From.Exists = fileExists(r.From.Executable)
	u.res.OldReleaseDir = filepath.Dir(r.From.Executable)
	before := r.SchemaBefore
	u.res.Schema.Before = &before
	u.res.Backup = &upgradeBackupView{Dir: r.Dir, Set: r.Backup, MadeWith: r.BackupWith}
	for _, t := range sortedTables(r.RowsBefore) {
		u.res.Rows = append(u.res.Rows, upgradeRowCount{Table: t, Before: r.RowsBefore[t]})
	}
	if r.Unit != "" {
		u.unitPath = r.UnitPath
		if u.res.Unit == nil {
			u.res.Unit = &upgradeUnitView{Name: u.o.name, File: filepath.Join(u.unitDir, u.o.name+".service")}
		}
	}
	age := u.d.now().Sub(r.StartedAt).Round(time.Second)
	u.step("record", stepPassed, fmt.Sprintf("continuing the upgrade from %s started at %s (%s ago, phase %s since %s); the backup %s was made at %s",
		r.From.Version, r.StartedAt.Format(time.RFC3339), age, r.Phase, r.UpdatedAt.Format(time.RFC3339), r.Backup, r.BackupAt.Format(time.RFC3339)))
	if !u.o.dryRun {
		if f, err := openAppend(u.logFile(r.Dir, "upgrade")); err == nil {
			u.log = f
		}
	}
	stopped := !u.d.inspect(ctx, u.cfg, u.layout).anyRunning()
	if u.o.dryRun {
		if stopped {
			// A dry run starts no server: the real run reads the database
			// before it changes anything.
			u.step("database", stepNotChecked, "a dry run does not start the managed PostgreSQL to read the schema, the work in flight and the reports; the upgrade reads them before it changes anything")
		}
		u.res.Outcome = outcomePlanned
		u.next("continue: stop what does not run this release, start this release, then check")
		return
	}
	// The lock first: the checks below may start the managed PostgreSQL,
	// which a service watch must not take for the service coming back.
	release, err := u.watchLock(ctx)
	if err != nil {
		u.step("watch_lock", stepFailed, err.Error())
		u.res.Outcome = outcomeFailedAfter
		u.res.State = u.currentState(ctx)
		return
	}
	u.release = release
	if stopped && !u.resumeChecks(ctx) {
		return
	}
	u.switchOver(ctx)
}

// upgradeBackupMaxAge bounds the age of the record's backup a resumed
// upgrade starts this release over: an older one is made again first.
const upgradeBackupMaxAge = 6 * time.Hour

// resumeChecks repeats, with the service stopped, the checks that change
// nothing (the managed PostgreSQL is started for the reads and stopped
// again), and makes a fresh backup when the record's one may be stale: it is
// older than upgradeBackupMaxAge, or the service may have run since the
// record was written (no operator stop mark, or one set after it). Nothing
// of the service is changed when a check fails.
func (u *upgrader) resumeChecks(ctx context.Context) bool {
	r := u.rec
	switch n, err := verifySums(filepath.Dir(u.res.To.Executable)); {
	case errors.Is(err, os.ErrNotExist):
		u.step("checksums", stepNotChecked, "no SHA256SUMS beside "+u.res.To.Executable)
	case err != nil:
		u.failBefore("checksums", err.Error())
		return false
	default:
		u.step("checksums", stepPassed, fmt.Sprintf("%d files match SHA256SUMS", n))
	}
	dctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	db, err := u.d.openDB(dctx, u.cfg, u.layout, true)
	cancel()
	if err != nil {
		u.failBefore("database", "cannot read the schema: "+err.Error())
		return false
	}
	defer db.close()
	st, err := db.schema(ctx)
	switch {
	case err != nil:
		u.failBefore("database", "cannot read the schema: "+err.Error())
		return false
	case st.State == "newer" || st.State == "inconsistent":
		u.failBefore("database", fmt.Sprintf("the schema is %s (applied %d, this release %d); use the release %s or a later one", st.State, st.Applied, st.Latest, u.res.To.Executable))
		return false
	}
	u.res.Schema.Latest = st.Latest
	u.step("database", stepPassed, fmt.Sprintf("schema %d, this release %d", st.Applied, st.Latest))
	switch node, nodeErr := u.layout.AgentNodeID(); {
	case node == "":
		reason := "this installation's agent has no node id yet"
		if nodeErr != nil {
			reason = "the agent's node id cannot be read: " + nodeErr.Error()
		}
		u.step("in_flight", stepNotChecked, reason+"; the work in flight was not checked")
	default:
		a, err := db.inFlight(ctx, node)
		if err != nil {
			u.failBefore("in_flight", "cannot read the work in flight: "+err.Error())
			return false
		}
		if len(a) > 0 {
			ids := []string{}
			for _, x := range a {
				ids = append(ids, x.RunID+" "+x.Status)
			}
			u.failBefore("in_flight", fmt.Sprintf("%d attempt(s) of this node are not finished (runs %s); for a recovery_required run check on its node that no process of it is left, then codeye run recover --id RUN_ID --confirm-cleanup --config %s, and run the upgrade again", len(a), strings.Join(ids, ", "), u.res.Config))
			return false
		}
		u.step("in_flight", stepPassed, "no work in flight")
	}
	if res, code := db.verifyReports(ctx); code != verifyAllOpened {
		u.failBefore("reports", fmt.Sprintf("this release does not open every stored report (%s: %d opened, %d failed); see codeye report verify --config %s", res.Outcome, res.Opened, res.Failed, u.res.Config))
		return false
	} else {
		u.step("reports", stepPassed, fmt.Sprintf("this release opens all %d stored report revisions", res.Opened))
	}
	// A fresh backup when the record's one may be stale. On a migrated
	// schema the previous release cannot have run (it refuses the schema),
	// and the record's backup stays the way back to it.
	var why []string
	if age := u.d.now().Sub(r.BackupAt); age > upgradeBackupMaxAge {
		why = append(why, fmt.Sprintf("the backup is %s old (more than %s)", age.Round(time.Minute), upgradeBackupMaxAge))
	}
	if log, err := u.layout.ReadServiceRecovery(); err != nil || log.OperatorStop == nil || log.OperatorStop.At.After(r.UpdatedAt) {
		why = append(why, "the service may have run since the record was written (no operator stop mark from before it)")
	}
	if len(why) == 0 || st.Applied != r.SchemaBefore {
		if len(why) > 0 {
			u.step("backup", stepSkipped, strings.Join(why, "; ")+", but the schema was migrated (applied "+strconv.Itoa(st.Applied)+", before "+strconv.Itoa(r.SchemaBefore)+"): the previous release cannot have run on it, and the backup "+r.Backup+" stays the way back")
		}
		return true
	}
	with, made := u.res.From.Executable, "previous"
	if !u.res.From.Exists {
		with, made = u.res.To.Executable, "this"
	}
	set := filepath.Join(r.Dir, "backup-"+u.d.now().UTC().Format("20060102T150405Z"))
	bctx, bcancel := context.WithTimeout(ctx, 2*time.Hour)
	code, err := u.d.codeye(bctx, with, u.childEnv(), u.logFile(r.Dir, "backup-again"), "backup", "--config", u.res.Config, "--output", set, "--format", "json")
	bcancel()
	if err != nil || code != 0 {
		u.failBefore("backup", fmt.Sprintf("a fresh backup (%s) failed: %s backup exit %d%s; see %s", strings.Join(why, "; "), with, code, errText(err), u.logFile(r.Dir, "backup-again")))
		return false
	}
	verified, err := backup.Verify(set)
	if err != nil {
		u.failBefore("backup", fmt.Sprintf("a fresh backup (%s): %s backup exited 0 but the set %s does not verify: %v", strings.Join(why, "; "), with, set, err))
		return false
	}
	rows, err := db.rows(ctx)
	if err != nil {
		u.failBefore("counts", "cannot count the rows: "+err.Error())
		return false
	}
	r.Backup, r.BackupWith, r.BackupAt, r.RowsBefore = set, made, verified.Manifest.CreatedAt, rows
	if err := u.writeRecord(r.Phase); err != nil {
		u.failBefore("record", "cannot write the upgrade record: "+err.Error())
		return false
	}
	u.res.Backup = &upgradeBackupView{Dir: r.Dir, Set: set, MadeWith: made}
	u.res.Rows = u.res.Rows[:0]
	for _, t := range sortedTables(rows) {
		u.res.Rows = append(u.res.Rows, upgradeRowCount{Table: t, Before: rows[t]})
	}
	u.step("backup", stepDone, fmt.Sprintf("a fresh backup because %s: set %s made with %s at %s, verified; the rows were counted again", strings.Join(why, "; "), set, with, verified.Manifest.CreatedAt.Format(time.RFC3339)))
	return true
}

// commit marks the point of no return: from the first stop on the switch is
// finished whatever arrives, so it runs on a context an interrupt does not
// cancel, and an interrupt is answered once on stderr.
func (u *upgrader) commit(ctx context.Context) context.Context {
	u.noticeDone = make(chan struct{})
	u.stopNotice = context.AfterFunc(ctx, func() {
		defer close(u.noticeDone)
		u.warn("codeye upgrade: interrupt received; the switch is past the point of stopping and is finished and checked first")
	})
	return context.WithoutCancel(ctx)
}

// switchOver stops what does not run this release, starts this release and
// checks the result.
func (u *upgrader) switchOver(ctx context.Context) {
	newExe := u.res.To.Executable
	if ctx.Err() != nil {
		u.failBefore("stop", "interrupted before the service was touched; nothing was changed")
		return
	}
	procs := u.d.inspect(ctx, u.cfg, u.layout)
	u.timerBefore = u.rec.WatchTimerBefore
	if !procs.runsBuild(newExe, u.build) {
		var unitBefore unitState
		if u.rec.Unit != "" {
			st, err := u.d.manager.show(ctx, u.o.name+".service")
			if err != nil {
				u.failBefore("stop", "cannot read the state of "+u.o.name+".service before stopping it: "+err.Error())
				return
			}
			unitBefore = st
		}
		ctx = u.commit(ctx)
		if err := u.writeRecord(phaseSwitching); err != nil {
			// Nothing was touched yet; a record that does not say the
			// switch began would mislead codeye status and the next run.
			u.failBefore("record", "cannot write the upgrade record before the switch: "+err.Error()+"; nothing was changed")
			return
		}
		// A oneshot unit stays active (exited) after a codeye stop by hand:
		// it is stopped too, or the later start would do nothing.
		if (procs.anyRunning() || (u.rec.Unit != "" && busyUnit(unitBefore.Active))) && !u.stopService(ctx, procs, unitBefore) {
			return
		}
		if u.rec.Unit != "" && !u.writeUnits(ctx) {
			return
		}
		if err := u.writeRecord(phaseStarted); err != nil {
			u.step("record", stepFailed, "cannot write the upgrade record: "+err.Error())
			u.recordFailed = true
		}
		if !u.startNew(ctx) {
			return
		}
	} else {
		u.step("start", stepSkipped, "the service already runs this release")
	}
	u.verifyAfter(ctx)
}

// stopService stops the running service (the previous release). unitBefore
// is the main unit's state read before the switch began.
func (u *upgrader) stopService(ctx context.Context, procs upgradeProcs, unitBefore unitState) bool {
	var notes, problems []string
	unit := u.o.name + ".service"
	if u.rec.Unit != "" {
		if busyUnit(unitBefore.Active) {
			u.unitStop(ctx, &notes)
		}
		// A oneshot unit left active would make the later start a no-op:
		// it is stopped again, and a unit that cannot be read or stays
		// active is a failed stop.
		st, err := u.d.manager.show(ctx, unit)
		if err == nil && busyUnit(st.Active) {
			u.unitStop(ctx, &notes)
			st, err = u.d.manager.show(ctx, unit)
		}
		switch {
		case err != nil:
			problems = append(problems, "the state of "+unit+" cannot be read after the stop: "+err.Error())
		case busyUnit(st.Active):
			problems = append(problems, unit+" is still "+st.Active+" after systemctl --user stop")
		case st.Active == "failed" && st.Result != "success" && unitBefore.Active != "failed":
			// ExecStop (the previous release's codeye stop) reported a
			// problem: drain timeout and cancelled work, recovery_required.
			problems = append(problems, fmt.Sprintf("%s ended failed (result %s): its ExecStop, codeye stop, reported a problem (see journalctl --user -u %s)", unit, st.Result, u.o.name))
		}
		procs = u.d.inspect(ctx, u.cfg, u.layout)
	}
	if procs.anyRunning() {
		with := u.res.From.Executable
		if !u.res.From.Exists {
			with = u.res.To.Executable
		}
		if stopExeRunning(procs, u.res.To.Executable) {
			// The interrupted run had started this release already.
			with = u.res.To.Executable
		}
		sctx, cancel := context.WithTimeout(ctx, u.stopBudget()+time.Minute)
		log := u.logFile(u.rec.Dir, "stop")
		code, err := u.d.codeye(sctx, with, u.childEnv(), log, "stop", "--config", u.res.Config)
		cancel()
		notes = append(notes, fmt.Sprintf("%s stop (exit %d%s)", with, code, errText(err)))
		if code != 0 || err != nil {
			problems = append(problems, fmt.Sprintf("%s stop exited %d (outcome %s; see %s)", with, code, orUnknown(stopOutcome(log)), log))
		}
		procs = u.d.inspect(ctx, u.cfg, u.layout)
	}
	u.stopProblems = append(u.stopProblems, problems...)
	if procs.anyRunning() {
		u.step("stop", stepFailed, "the service did not stop: "+strings.Join(append(append(notes, problems...), "still running: "+procsText(procs)), "; "))
		u.res.Outcome = outcomeFailedAfter
		if u.runsPrevious(procs) {
			u.protectPrevious(ctx, "the previous release did not stop")
		} else {
			u.rollback(ctx, false, "the previous release did not stop")
		}
		return false
	}
	if len(problems) > 0 {
		// Everything stopped, but the stop said something went wrong (for
		// example work cancelled without a confirmed cleanup): this release
		// is not started over it.
		u.step("stop", stepFailed, "the previous release stopped, but: "+strings.Join(problems, "; ")+"; this release was not started")
		u.res.Outcome = outcomeFailedAfter
		u.res.State = serviceStopped
		u.recoveryNext("stop")
		u.recordPhase(phaseLeftStopped)
		return false
	}
	u.step("stop", stepDone, strings.Join(notes, "; "))
	return true
}

// recoveryNext names what to do after a stop that stopped everything but
// reported a problem; log is the name of the upgrade's stop log.
func (u *upgrader) recoveryNext(log string) {
	where := u.logFile(u.rec.Dir, log)
	if u.rec.Unit != "" {
		where = "journalctl --user -u " + u.o.name + " (the unit's codeye stop) and " + where
	}
	// The previous executable knows the schema as it is; this one might
	// migrate it when it opens the database.
	recoverWith := u.res.From.Executable
	if !u.res.From.Exists {
		recoverWith = u.res.To.Executable
	}
	u.next("the stop's output (%s) lists each attempt and its run; for a run left recovery_required, check on its node that no process of it is left, then %s run recover --id RUN_ID --confirm-cleanup --config %s (it starts the stopped database for the command)", where, recoverWith, u.res.Config)
	u.next("then run %s upgrade again to start this release, or start the previous one: %s", u.res.To.Executable, u.startPreviousCommand())
}

// busyUnit: the unit is (or is going) up; a start would not run ExecStart.
func busyUnit(active string) bool {
	return active == "active" || active == "activating" || active == "deactivating" || active == "reloading"
}

func (u *upgrader) unitStop(ctx context.Context, notes *[]string) {
	sctx, cancel := context.WithTimeout(ctx, u.stopBudget()+time.Minute)
	defer cancel()
	if err := u.d.manager.run(sctx, "stop", u.o.name+".service"); err != nil {
		*notes = append(*notes, "systemctl --user stop: "+err.Error())
		return
	}
	*notes = append(*notes, "systemctl --user stop "+u.o.name)
}

// runsPrevious: controller and agent both run the previous executable.
func (u *upgrader) runsPrevious(p upgradeProcs) bool {
	from := u.res.From.Executable
	return p.controller != nil && p.agent != nil && p.controller.Executable == from && p.agent.Executable == from && from != u.res.To.Executable
}

func (u *upgrader) startPreviousCommand() string {
	if u.rec != nil && u.rec.Unit != "" {
		return "systemctl --user start " + u.o.name
	}
	return u.res.From.Executable + " start --config " + u.res.Config
}

// protectPrevious answers a stop that left the previous release running: its
// codeye stop already left the operator's stop mark (and the unit is
// inactive or failed), so the watch would no longer start it again if it
// died. The previous release's own start (through its unit, which is still
// the previous one) clears the mark and reports it already running; the
// result is checked, not assumed.
func (u *upgrader) protectPrevious(ctx context.Context, why string) {
	from := u.res.From.Executable
	var notes []string
	sctx, cancel := context.WithTimeout(ctx, time.Duration(unitStartTimeoutSeconds+60)*time.Second)
	if u.rec.Unit != "" {
		if err := u.d.manager.run(sctx, "start", u.o.name+".service"); err != nil {
			notes = append(notes, "systemctl --user start: "+err.Error())
		} else {
			notes = append(notes, "systemctl --user start "+u.o.name)
		}
	} else {
		code, err := u.d.codeye(sctx, from, u.childEnv(), u.logFile(u.rec.Dir, "start-previous"), "start", "--config", u.res.Config)
		notes = append(notes, fmt.Sprintf("%s start (exit %d%s)", from, code, errText(err)))
	}
	cancel()
	procs := u.d.inspect(ctx, u.cfg, u.layout)
	var missing []string
	if !u.runsPrevious(procs) {
		missing = append(missing, "the previous release no longer runs in full ("+orNone(procsText(procs))+")")
	}
	watch := false
	for _, f := range u.rec.UnitFiles {
		watch = watch || f == u.o.name+"-watch.timer"
	}
	if log, err := u.layout.ReadServiceRecovery(); err != nil || log.OperatorStop != nil {
		if watch {
			missing = append(missing, "the operator stop mark remains, so the service watch will not start it again if it dies ("+u.startPreviousCommand()+" clears it)")
		} else {
			notes = append(notes, "the stop mark remains; it has no effect, this install has no service watch")
		}
	}
	if u.rec.Unit != "" {
		if st, err := u.d.manager.show(ctx, u.o.name+".service"); err != nil {
			missing = append(missing, "the state of "+u.o.name+".service cannot be read: "+err.Error())
		} else if st.Active != "active" {
			missing = append(missing, u.o.name+".service is "+st.Active+" (systemctl --user start "+u.o.name+")")
		}
	}
	u.res.State = u.currentState(ctx)
	if len(missing) > 0 {
		// codeye status reports this phase until an upgrade or the operator
		// sets it right.
		u.rec.Problems = missing
		u.recordPhase(phaseRestoreIncomplete)
		u.step("rollback", stepFailed, why+"; "+strings.Join(append(notes, missing...), "; "))
		u.next("%s", strings.Join(missing, "; "))
		return
	}
	u.rec.Problems = nil
	u.recordPhase(phaseRestored)
	u.step("rollback", stepDone, why+"; the previous release keeps running and is looked after again: "+strings.Join(notes, "; "))
	u.next("check codeye status --config %s (work in flight keeps the agent from stopping) and run the upgrade again; nothing was switched", u.res.Config)
}

// stopExeRunning: a recorded process runs exe.
func stopExeRunning(p upgradeProcs, exe string) bool {
	return (p.controller != nil && p.controller.Executable == exe) || (p.agent != nil && p.agent.Executable == exe)
}

func procsText(p upgradeProcs) string {
	var parts []string
	if p.controller != nil {
		parts = append(parts, "controller pid "+strconv.Itoa(p.controller.PID))
	}
	if p.agent != nil {
		parts = append(parts, "agent pid "+strconv.Itoa(p.agent.PID))
	}
	if p.postgres {
		parts = append(parts, "postgres")
	}
	return strings.Join(parts, ", ")
}

func (u *upgrader) stopBudget() time.Duration {
	return time.Duration(u.cfg.Stop.DrainTimeoutSeconds+u.cfg.Stop.CancelTimeoutSeconds+60) * time.Second
}

// writeUnits writes the unit trio for this executable with the previous
// unit's PATH and configuration.
func (u *upgrader) writeUnits(ctx context.Context) bool {
	path := u.unitPath
	if path == "" {
		path = u.d.pathEnv()
	}
	sysctl := func(args ...string) error {
		if err := u.d.systemctl(ctx, args...); err != nil {
			return fmt.Errorf("systemctl --user %s: %w", strings.Join(args, " "), err)
		}
		return nil
	}
	// The files are rewritten in place, so the main unit keeps its enabled
	// state (the operator's); a watch timer the install already had keeps
	// its state too, and only a new one is enabled and started.
	err := writeServiceUnitFiles(u.unitDir, u.res.To.Executable, u.res.Config, path, u.o.name, u.stopBudget(), io.Discard)
	if err == nil {
		err = sysctl("daemon-reload")
	}
	timer := "the watch timer kept as it was (" + u.timerBefore + ")"
	if err == nil && u.timerBefore == "" {
		err = sysctl("enable", "--now", u.o.name+"-watch.timer")
		timer = "the new watch timer enabled and started"
	}
	if err != nil {
		u.step("units", stepFailed, err.Error())
		u.res.Outcome = outcomeFailedAfter
		u.rollback(ctx, false, "the unit files could not be written")
		return false
	}
	u.step("units", stepDone, fmt.Sprintf("wrote %s.service, %s-watch.service and %s-watch.timer for %s (PATH and configuration of the previous unit); the main unit's enabled state left as it was; %s", u.o.name, u.o.name, u.o.name, u.res.To.Executable, timer))
	return true
}

// startNew starts this release and confirms it runs.
func (u *upgrader) startNew(ctx context.Context) bool {
	newExe := u.res.To.Executable
	var how string
	var err error
	code := 0
	sctx, cancel := context.WithTimeout(ctx, time.Duration(unitStartTimeoutSeconds+60)*time.Second)
	if u.rec.Unit != "" {
		how = "systemctl --user start " + u.o.name
		err = u.d.manager.run(sctx, "start", u.o.name+".service")
	} else {
		how = newExe + " start"
		code, err = u.d.codeye(sctx, newExe, u.childEnv(), u.logFile(u.rec.Dir, "start"), "start", "--config", u.res.Config)
	}
	cancel()
	procs := u.d.inspect(ctx, u.cfg, u.layout)
	if err == nil && code == 0 && procs.runsBuild(newExe, u.build) && procs.postgres {
		u.step("start", stepDone, how)
		return true
	}
	detail := fmt.Sprintf("%s did not bring this release up (exit %d%s; running: %s)", how, code, errText(err), orNone(procsText(procs)))
	if u.rec.Unit == "" {
		detail += "; see " + u.logFile(u.rec.Dir, "start")
	} else {
		detail += "; see journalctl --user -u " + u.o.name
	}
	u.step("start", stepFailed, detail)
	u.res.Outcome = outcomeFailedAfter
	u.rollback(ctx, true, "this release did not start")
	return false
}

// rollback decides what to do after the service was touched and this
// release does not run: bring the previous release back when the schema was
// not migrated and its executable exists, else leave the service stopped with
// the operator's stop mark.
func (u *upgrader) rollback(ctx context.Context, started bool, why string) {
	migrated, known := false, true
	if started {
		migrated, known = u.migrated(ctx)
	}
	// Whatever runs now is stopped first (this release's codeye stop also
	// leaves the operator's stop mark).
	if u.rec.Unit != "" {
		if st, err := u.d.manager.show(ctx, u.o.name+".service"); err == nil && st.Active != "inactive" && st.Active != "failed" {
			sctx, cancel := context.WithTimeout(ctx, u.stopBudget()+time.Minute)
			_ = u.d.manager.run(sctx, "stop", u.o.name+".service")
			cancel()
		}
	}
	stopWith := u.res.To.Executable
	if !started && u.res.From.Exists {
		stopWith = u.res.From.Executable
	}
	sctx, cancel := context.WithTimeout(ctx, u.stopBudget()+time.Minute)
	stopLog := u.logFile(u.rec.Dir, "stop-after-failure")
	stopCode, stopErr := u.d.codeye(sctx, stopWith, u.childEnv(), stopLog, "stop", "--config", u.res.Config)
	cancel()
	if stopCode != 0 || stopErr != nil {
		u.stopProblems = append(u.stopProblems, fmt.Sprintf("%s stop exited %d (outcome %s; see %s)", stopWith, stopCode, orUnknown(stopOutcome(stopLog)), stopLog))
	}
	procs := u.d.inspect(ctx, u.cfg, u.layout)
	restore := fmt.Sprintf("to go back to %s with the data of the backup: %s restore --config <a configuration with a new, empty state_dir> --from %s, then start %s with that configuration (the upgrade never rolls data back by itself)",
		u.res.From.Version, u.res.From.Executable, u.backupSet(), u.res.From.Executable)
	switch {
	case !started && u.runsPrevious(procs):
		// The previous release did not stop and still runs in full:
		// nothing was switched; it is put back under the watch.
		u.protectPrevious(ctx, fmt.Sprintf("%s; the previous release still runs (%s stop exit %d%s)", why, stopWith, stopCode, errText(stopErr)))
	case procs.anyRunning():
		u.step("rollback", stepFailed, fmt.Sprintf("%s; stopping what runs failed (%s stop exit %d%s; running: %s)", why, stopWith, stopCode, errText(stopErr), procsText(procs)))
		u.res.State = u.currentState(ctx)
		u.next("check codeye status --config %s and stop the service by hand", u.res.Config)
		u.next("%s", restore)
		u.recordPhase(phaseLeftStopped)
	case migrated || !u.res.From.Exists:
		reason := "the schema was migrated, so the previous executable would refuse it"
		switch {
		case !u.res.From.Exists:
			reason = "the previous executable is gone"
		case !known:
			reason = "the schema could not be read, so it may have been migrated and the previous executable may refuse it"
		}
		u.step("rollback", stepDone, fmt.Sprintf("%s; the previous release was not started (%s); the service is stopped and the service watch leaves it stopped", why, reason))
		u.res.State = serviceStopped
		u.next("fix the cause (see the start's output) and run %s upgrade again: it continues from here", u.res.To.Executable)
		if !known && u.res.From.Exists {
			u.next("or try the previous release first: %s (it refuses with \"database schema is newer\" when the schema was migrated); if it refuses, restore the backup", u.startPreviousCommand())
		}
		u.next("%s", restore)
		u.recordPhase(phaseLeftStopped)
	case len(u.stopProblems) > 0:
		// A stop reported a problem (work cancelled without a confirmed
		// cleanup, for example): no release is started over it.
		notes := []string{}
		if u.rec.Unit != "" && !started {
			put, err := u.putBackUnits(ctx)
			if err != nil {
				put = append(put, err.Error())
			}
			notes = append(notes, put...)
		}
		detail := fmt.Sprintf("%s; everything stopped, but: %s; no release was started", why, strings.Join(u.stopProblems, "; "))
		if len(notes) > 0 {
			detail += " (" + strings.Join(notes, "; ") + ")"
		}
		u.step("rollback", stepDone, detail)
		u.res.State = serviceStopped
		u.recoveryNext("stop-after-failure")
		u.recordPhase(phaseLeftStopped)
	default:
		u.startPrevious(ctx, why)
	}
}

// startPrevious puts the previous unit files back and starts the previous
// release (the schema was not migrated).
func (u *upgrader) startPrevious(ctx context.Context, why string) {
	from := u.res.From.Executable
	var notes []string
	if u.rec.Unit != "" {
		put, err := u.putBackUnits(ctx)
		if err != nil {
			u.step("rollback", stepFailed, why+"; "+err.Error())
			u.res.State = serviceStopped
			u.next("copy %s back to %s, systemctl --user daemon-reload and systemctl --user start %s", filepath.Join(u.rec.Dir, "systemd"), u.unitDir, u.o.name)
			u.recordPhase(phaseLeftStopped)
			return
		}
		notes = append(notes, put...)
		sctx, cancel := context.WithTimeout(ctx, time.Duration(unitStartTimeoutSeconds+60)*time.Second)
		if err := u.d.manager.run(sctx, "start", u.o.name+".service"); err != nil {
			notes = append(notes, "systemctl --user start: "+err.Error())
		}
		cancel()
	} else {
		sctx, cancel := context.WithTimeout(ctx, time.Duration(unitStartTimeoutSeconds+60)*time.Second)
		code, err := u.d.codeye(sctx, from, u.childEnv(), u.logFile(u.rec.Dir, "start-previous"), "start", "--config", u.res.Config)
		cancel()
		notes = append(notes, fmt.Sprintf("%s start (exit %d%s)", from, code, errText(err)))
	}
	procs := u.d.inspect(ctx, u.cfg, u.layout)
	if procs.controller != nil && procs.agent != nil && procs.controller.Executable == from && procs.agent.Executable == from {
		u.step("rollback", stepDone, why+"; the schema was not migrated, so the previous release runs again: "+strings.Join(notes, "; "))
		u.res.State = serviceRunningOld
		u.next("the previous release %s runs again with the data it had; fix the cause and run the upgrade again", u.res.From.Version)
		u.recordPhase(phaseRestored)
		return
	}
	u.step("rollback", stepFailed, why+"; the previous release did not start again either: "+strings.Join(append(notes, "running: "+orNone(procsText(procs))), "; "))
	u.res.State = u.currentState(ctx)
	u.next("start the previous release by hand (%s start --config %s, or systemctl --user start %s) and check codeye status", from, u.res.Config, u.o.name)
	u.recordPhase(phaseLeftStopped)
}

// putBackUnits writes the saved unit files of the previous release back,
// turns the new watch timer off when the previous install had none (its files
// stay: nothing is deleted) and reloads the user manager.
func (u *upgrader) putBackUnits(ctx context.Context) ([]string, error) {
	var notes []string
	watchBefore := false
	for _, f := range u.rec.UnitFiles {
		data, err := os.ReadFile(filepath.Join(u.rec.Dir, "systemd", f))
		if err == nil {
			err = writeUnitFile(filepath.Join(u.unitDir, f), data)
		}
		if err != nil {
			return notes, errors.New("cannot put the previous unit file " + f + " back: " + err.Error())
		}
		if f == u.o.name+"-watch.timer" {
			watchBefore = true
		}
	}
	notes = append(notes, "put the previous unit files back")
	if !watchBefore {
		if err := u.d.systemctl(ctx, "disable", "--now", u.o.name+"-watch.timer"); err != nil {
			notes = append(notes, "could not turn the new watch timer off: "+err.Error())
		} else {
			notes = append(notes, "turned the new watch timer off (the previous release has no watch; its files stay)")
		}
	}
	if err := u.d.systemctl(ctx, "daemon-reload"); err != nil {
		notes = append(notes, "systemctl --user daemon-reload: "+err.Error())
	}
	return notes, nil
}

func (u *upgrader) recordPhase(phase string) {
	if u.rec == nil {
		return
	}
	if err := u.writeRecord(phase); err != nil {
		u.warn("cannot write the upgrade record: " + err.Error())
	}
}

func (u *upgrader) backupSet() string {
	if u.res.Backup != nil {
		return u.res.Backup.Set
	}
	return "<the backup set>"
}

// migrated says whether the schema moved past the one before the switch;
// known is false when it could not be read, which counts as migrated (the
// previous executable is then not started).
func (u *upgrader) migrated(ctx context.Context) (migrated, known bool) {
	if u.res.Schema.Before != nil && *u.res.Schema.Before >= u.res.Schema.Latest && u.res.Schema.Latest > 0 {
		return false, true
	}
	dctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	db, err := u.d.openDB(dctx, u.cfg, u.layout, true)
	if err != nil {
		return true, false
	}
	defer db.close()
	st, err := db.schema(dctx)
	if err != nil {
		return true, false
	}
	after := st.Applied
	u.res.Schema.After = &after
	if u.res.Schema.Latest == 0 {
		u.res.Schema.Latest = st.Latest
	}
	return u.res.Schema.Before == nil || st.Applied != *u.res.Schema.Before, true
}

func (u *upgrader) currentState(ctx context.Context) string {
	procs := u.d.inspect(ctx, u.cfg, u.layout)
	switch {
	case procs.runsBuild(u.res.To.Executable, u.build):
		return serviceRunningNew
	case !procs.anyRunning():
		return serviceStopped
	case procs.controller != nil && procs.controller.Executable == u.res.From.Executable:
		return serviceRunningOld
	}
	return "partly_running"
}

// verifyAfter checks the upgraded service; the service stays running
// whatever the result.
func (u *upgrader) verifyAfter(ctx context.Context) {
	// The new controller may have moved to another free port.
	completeConfig(u.cfg)
	newExe, newDir, oldDir := u.res.To.Executable, filepath.Dir(u.res.To.Executable), u.res.OldReleaseDir
	u.res.State = serviceRunningNew
	failed := u.recordFailed
	var failedNames []string
	if u.recordFailed {
		failedNames = append(failedNames, "record")
	}
	fail := func(name, detail string) {
		u.step(name, stepFailed, detail)
		failed = true
		failedNames = append(failedNames, name)
	}
	procs := u.d.inspect(ctx, u.cfg, u.layout)
	if procs.runsBuild(newExe, u.build) && procs.postgres {
		u.step("processes", stepPassed, fmt.Sprintf("controller pid %d and agent pid %d run %s, PostgreSQL runs", procs.controller.PID, procs.agent.PID, u.build))
	} else {
		fail("processes", "not everything runs this release: "+orNone(procsText(procs)))
		u.res.State = u.currentState(ctx)
	}
	dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	db, err := u.d.openDB(dctx, u.cfg, u.layout, false)
	cancel()
	if err != nil {
		fail("schema", "cannot read the database: "+err.Error())
	} else {
		defer db.close()
		if st, err := db.schema(ctx); err != nil {
			fail("schema", err.Error())
		} else {
			after := st.Applied
			u.res.Schema.After, u.res.Schema.Latest = &after, st.Latest
			if st.State == "current" {
				u.step("schema", stepPassed, fmt.Sprintf("current (migration %d)", st.Applied))
			} else {
				fail("schema", fmt.Sprintf("%s (applied %d, this release %d)", st.State, st.Applied, st.Latest))
			}
		}
		if r, code := db.verifyReports(ctx); code != verifyAllOpened {
			fail("reports_after", fmt.Sprintf("%s: %d opened, %d failed; see codeye report verify --config %s", r.Outcome, r.Opened, r.Failed, u.res.Config))
		} else {
			u.step("reports_after", stepPassed, fmt.Sprintf("all %d stored report revisions open", r.Opened))
		}
		if rows, err := db.rows(ctx); err != nil {
			fail("rows", err.Error())
		} else {
			var fewer, more []string
			for i := range u.res.Rows {
				r := &u.res.Rows[i]
				n, ok := rows[r.Table]
				if !ok {
					fewer = append(fewer, r.Table+" (not counted)")
					continue
				}
				r.After = &n
				switch {
				case n < r.Before:
					fewer = append(fewer, fmt.Sprintf("%s %d -> %d", r.Table, r.Before, n))
				case n > r.Before:
					more = append(more, fmt.Sprintf("%s +%d", r.Table, n-r.Before))
				}
			}
			switch {
			case len(fewer) > 0:
				// Kept a failure: a lost row is what the count is for. The
				// message says exactly what shrank and that the service runs.
				fail("rows", "fewer rows than counted before the switch in "+strings.Join(fewer, ", ")+"; this release runs. A deletion by a user (a project and its runs) or another operator command during the upgrade also lowers a count; compare with the backup set before deciding")
			case len(more) > 0:
				u.step("rows", stepPassed, "no table lost rows; grown since the count before the switch (use or schedules meanwhile): "+strings.Join(more, ", "))
			default:
				u.step("rows", stepPassed, fmt.Sprintf("the %d counted tables have the rows they had before", len(u.res.Rows)))
			}
		}
		source, dir, postmaster := db.programs()
		u.res.Database = &upgradeDatabaseView{Source: source, BinDir: dir, Postmaster: postmaster}
		if postmaster != "" && filepath.Dir(postmaster) != dir {
			// The service resolved its programs with the unit's PATH; the
			// running postmaster is what counts.
			u.res.Database.Source, u.res.Database.BinDir, dir = "running postmaster", filepath.Dir(postmaster), filepath.Dir(postmaster)
			source = u.res.Database.Source
		}
		where := "outside both releases"
		switch {
		case dir != "" && pathWithin(dir, newDir):
			where = "inside this release"
		case dir != "" && oldDir != "" && pathWithin(dir, oldDir):
			where = "inside the previous release"
		}
		if where == "inside the previous release" && oldDir != newDir {
			fail("postgres_programs", fmt.Sprintf("%s (%s) is %s", dir, source, where))
		} else {
			u.step("postgres_programs", stepPassed, fmt.Sprintf("%s (%s), %s", dir, source, where))
		}
	}
	if u.waitReady() {
		u.step("ready", stepPassed, u.cfg.Origin()+" answers")
	} else {
		fail("ready", u.cfg.Origin()+" does not answer /api/v1/ready")
	}
	if oldDir != "" && oldDir != newDir {
		// A new release unpacked inside the previous one's directory is not
		// the previous release.
		in := u.d.under(oldDir, newDir)
		u.res.OldReleaseInUse = append(u.res.OldReleaseInUse, in...)
		if len(in) > 0 {
			fail("old_release", "processes still run from "+oldDir+": "+strings.Join(in, ", "))
		} else {
			u.step("old_release", stepPassed, "no process of this user runs from "+oldDir+" (the service no longer uses it)")
		}
	} else {
		u.step("old_release", stepSkipped, "the previous executable is in this release's directory")
	}
	if u.rec.Unit != "" {
		exe := ""
		if data, err := os.ReadFile(filepath.Join(u.unitDir, u.o.name+".service")); err == nil {
			exe = unitExecutable(string(data))
		}
		st, err := u.d.manager.show(ctx, u.o.name+"-watch.timer")
		switch {
		case exe != newExe:
			fail("watch_timer", "the unit runs "+exe+", not this executable")
		case err != nil:
			fail("watch_timer", "cannot read "+u.o.name+"-watch.timer: "+err.Error())
		default:
			u.res.Unit.WatchTimer = st.Active
			switch {
			case st.Active == "active":
				u.step("watch_timer", stepPassed, u.o.name+"-watch.timer is active and the units run this executable")
			case u.timerBefore != "" && u.timerBefore != "active":
				u.step("watch_timer", stepPassed, u.o.name+"-watch.timer is "+st.Active+" as it was before the upgrade (the operator's choice; systemctl --user enable --now "+u.o.name+"-watch.timer turns the watch on); the units run this executable")
			default:
				fail("watch_timer", u.o.name+"-watch.timer is "+st.Active+"; systemctl --user enable --now "+u.o.name+"-watch.timer")
			}
		}
	}
	u.next("roll back (data as of the backup): stop the service, then %s restore --config <a configuration with a new, empty state_dir> --from %s and start %s with it; the upgrade never rolls data back by itself", u.res.From.Executable, u.backupSet(), u.res.From.Executable)
	phase := phaseFinished
	u.rec.FailedChecks = nil
	if failed {
		phase = phaseChecksFailed
		u.rec.FailedChecks = failedNames
	}
	if err := u.writeRecord(phase); err != nil {
		fail("record", "cannot write the upgrade record: "+err.Error()+"; codeye status may report the upgrade as unfinished")
	}
	if failed {
		u.res.Outcome = outcomeFailedAfter
		if blocked := unacceptable(failedNames); len(blocked) > 0 {
			u.next("this release runs, but checks after the switch failed (%s); %s cannot be accepted: fix the cause (or restore the backup) and run %s upgrade again to repeat the checks", strings.Join(failedNames, ", "), strings.Join(blocked, ", "), newExe)
		} else {
			u.next("this release runs, but checks after the switch failed (%s); see the failed steps. Run %s upgrade again to repeat the checks, or, once you judged them, %s upgrade --accept-checks", strings.Join(failedNames, ", "), newExe, newExe)
		}
		return
	}
	u.res.Outcome = outcomeUpgraded
}

func (u *upgrader) waitReady() bool {
	deadline := u.d.now().Add(u.d.readyWait)
	for {
		if u.d.ready(u.cfg.Origin()) {
			return true
		}
		if !u.d.now().Before(deadline) {
			return false
		}
		time.Sleep(time.Second)
	}
}

func (u *upgrader) logFile(dir, name string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "logs", name+".log")
}

// childEnv is the environment of the codeye commands the upgrade runs: a
// fixed list of the caller's variables and the unit's PATH (the caller's
// without a unit). Model keys, Git tokens, CODEYE_DATABASE_URL and PG* are
// not passed, so the service gets the environment a unit gives it and no key
// of the shell is stored during the upgrade.
func (u *upgrader) childEnv() []string {
	path := u.unitPath
	if path == "" {
		path = u.d.pathEnv()
	}
	return upgradeChildEnv(path)
}

// upgradeChildEnvKeys are the caller's variables the commands receive: the
// account's directories and locale, and the proxy and CA variables a
// service started from the shell had for its Git and model connections.
var upgradeChildEnvKeys = []string{"HOME", "USER", "LOGNAME", "LANG", "TZ", "TMPDIR",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR"}

func upgradeChildEnv(path string) []string {
	env := []string{"PATH=" + path}
	for _, k := range upgradeChildEnvKeys {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

func (u *upgrader) printSummary(out io.Writer) {
	fmt.Fprintln(out)
	fmt.Fprintln(out, "outcome:", u.res.Outcome)
	if u.res.From.Executable != "" {
		fmt.Fprintf(out, "release: %s (%s) -> %s (%s)\n", u.res.From.Version, u.res.From.Executable, u.res.To.Version, u.res.To.Executable)
	}
	if s := u.res.Schema; s.Before != nil {
		after := "-"
		if s.After != nil {
			after = strconv.Itoa(*s.After)
		}
		fmt.Fprintf(out, "schema: %d -> %s (this release %d)\n", *s.Before, after, s.Latest)
	}
	if b := u.res.Backup; b != nil {
		fmt.Fprintf(out, "backup: %s (made with the %s executable; copies of the configuration and unit files beside it)\n", b.Set, b.MadeWith)
	}
	if d := u.res.Database; d != nil {
		fmt.Fprintf(out, "postgres programs: %s (%s)\n", d.BinDir, d.Source)
	}
	if u.res.Unit != nil && u.res.Unit.WatchTimer != "" {
		fmt.Fprintf(out, "watch timer: %s-watch.timer %s\n", u.res.Unit.Name, u.res.Unit.WatchTimer)
	}
	if u.res.Outcome == outcomeUpgraded && u.res.OldReleaseDir != "" && u.res.OldReleaseDir != filepath.Dir(u.res.To.Executable) {
		fmt.Fprintf(out, "previous release directory %s: no longer used by the running service (kept; nothing was deleted)\n", u.res.OldReleaseDir)
	}
	fmt.Fprintln(out, "service:", u.res.State)
	for _, n := range u.res.Next {
		fmt.Fprintln(out, "next:", n)
	}
}

// verifySums checks every file SHA256SUMS in dir lists; os.ErrNotExist when
// there is no SHA256SUMS.
func verifySums(dir string) (int, error) {
	f, err := os.Open(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, os.ErrNotExist
		}
		return 0, errors.New("cannot read SHA256SUMS")
	}
	defer f.Close()
	n := 0
	var bad []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		sum, name, ok := strings.Cut(line, " ")
		name = strings.TrimPrefix(strings.TrimPrefix(name, " "), "*")
		clean := filepath.Clean(name)
		if !ok || len(sum) != 64 || clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			return n, errors.New("SHA256SUMS has a line that is not a sha256 and a relative path")
		}
		got, err := fileSHA256(filepath.Join(dir, clean))
		if err != nil || got != strings.ToLower(sum) {
			bad = append(bad, name)
		}
		n++
	}
	if err := sc.Err(); err != nil {
		return n, errors.New("cannot read SHA256SUMS")
	}
	if n == 0 {
		return 0, errors.New("SHA256SUMS lists no file")
	}
	if len(bad) > 0 {
		if len(bad) > 5 {
			bad = append(bad[:5], fmt.Sprintf("and %d more", len(bad)-5))
		}
		return n, errors.New("files missing or changed against SHA256SUMS: " + strings.Join(bad, ", "))
	}
	return n, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func sortedTables(m map[string]int64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return ", " + err.Error()
}

func orNone(s string) string {
	if s == "" {
		return "nothing"
	}
	return s
}

// copyPrivate copies src to dst (0600, parents 0700).
func copyPrivate(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writePrivateFile(dst, data)
}

func writePrivateFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// runCodeyeChild runs exe with args and env; stdout and stderr are appended
// to log (a file, not a pipe: codeye start's children must not hold a pipe
// of this process).
func runCodeyeChild(ctx context.Context, exe string, env []string, log string, args ...string) (int, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = env
	ownProcessGroup(cmd)
	if log != "" {
		if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
			return -1, err
		}
		f, err := os.OpenFile(log, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
		if err != nil {
			return -1, err
		}
		defer f.Close()
		cmd.Stdout, cmd.Stderr = f, f
	}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// inspectForUpgrade reads the process records (without the service lock) and
// whether the managed PostgreSQL runs.
func inspectForUpgrade(ctx context.Context, cfg *instance.Config, layout instance.Layout) upgradeProcs {
	var p upgradeProcs
	state := layout.Inspect(probedListen(cfg), false)
	for _, pr := range state.Processes {
		if pr.State != instance.ProcRunning || pr.Record == nil {
			continue
		}
		switch pr.Role {
		case instance.RoleController:
			p.controller = pr.Record
		case instance.RoleAgent:
			p.agent = pr.Record
		}
	}
	p.postgres = postmasterAlive(layout.PostgresData())
	return p
}

// postmasterAlive says whether the postmaster postmaster.pid in dataDir names
// runs. Only certainty counts as stopped: no pid file, or no process with that
// pid, or a process with that pid that is not postgres (the pid was reused
// after a crash). A pid file that cannot be read or a process whose
// executable cannot be read count as running.
func postmasterAlive(dataDir string) bool {
	raw, err := os.ReadFile(filepath.Join(dataDir, "postmaster.pid"))
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		return true
	}
	first, _, _ := strings.Cut(string(raw), "\n")
	pid, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil || pid <= 1 {
		return true
	}
	if _, err := os.Stat(filepath.Join("/proc", strconv.Itoa(pid))); err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	exe, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "exe"))
	if err != nil {
		return true
	}
	return filepath.Base(strings.TrimSuffix(exe, " (deleted)")) == "postgres"
}

// realUpgradeDB is the service database opened by this process.
type realUpgradeDB struct {
	db    *instanceDB
	store *postgres.Store
}

func openUpgradeDB(ctx context.Context, cfg *instance.Config, layout instance.Layout, start bool) (upgradeDB, error) {
	db, err := instanceDatabase(ctx, cfg, layout, dbOptions{start: start, notices: io.Discard})
	if err != nil {
		return nil, err
	}
	if !db.running {
		return nil, errors.New("the managed PostgreSQL is not running")
	}
	store, err := openStore(ctx)
	if err != nil {
		stopStartedDB(db)
		return nil, err
	}
	return &realUpgradeDB{db: db, store: store}, nil
}

func (r *realUpgradeDB) schema(ctx context.Context) (postgres.SchemaState, error) {
	return r.store.SchemaStatus(ctx)
}

func (r *realUpgradeDB) rows(ctx context.Context) (map[string]int64, error) {
	st, err := r.store.ReadRestoredState(ctx)
	return st.Rows, err
}

func (r *realUpgradeDB) inFlight(ctx context.Context, node string) ([]attemptReport, error) {
	if node == "" {
		return nil, nil
	}
	a, err := r.store.NodeAttempts(ctx, node, nil)
	return attemptReports(a), err
}

func (r *realUpgradeDB) verifyReports(ctx context.Context) (verifyResult, int) {
	return verifyStoredReports(ctx, r.store, verifyOptions{failures: defaultVerifyFailures, revisionTimeout: defaultRevisionTimeout})
}

func (r *realUpgradeDB) programs() (string, string, string) {
	return r.db.cluster.Bin.Source, r.db.cluster.Bin.Dir, postmasterExecutable(r.db.cluster.Layout.PostgresData())
}

// postmasterExecutable is the executable of the postmaster that
// postmaster.pid in dataDir names ("" when it cannot be read).
func postmasterExecutable(dataDir string) string {
	raw, err := os.ReadFile(filepath.Join(dataDir, "postmaster.pid"))
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(string(raw), "\n")
	pid, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil || pid <= 1 {
		return ""
	}
	exe, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "exe"))
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(exe, " (deleted)")
}

func (r *realUpgradeDB) close() {
	if r == nil {
		return
	}
	if r.store != nil {
		r.store.Close()
		r.store = nil
	}
	stopStartedDB(r.db)
}

// processesUnder lists this user's processes whose executable lies inside
// dir ("pid N path"), read from /proc. This process is left out.
func processesUnder(dir, except string) []string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	uid := os.Getuid()
	var out []string
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		if !ownedBy(filepath.Join("/proc", e.Name(), "status"), uid) {
			continue
		}
		exe, err := os.Readlink(filepath.Join("/proc", e.Name(), "exe"))
		if err != nil {
			continue
		}
		exe = strings.TrimSuffix(exe, " (deleted)")
		if pathWithin(exe, dir) && (except == "" || !pathWithin(exe, except)) {
			out = append(out, "pid "+strconv.Itoa(pid)+" "+exe)
		}
	}
	return out
}

// ownedBy reads the real uid from a /proc/PID/status file.
func ownedBy(status string, uid int) bool {
	raw, err := os.ReadFile(status)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "Uid:"); ok {
			f := strings.Fields(rest)
			return len(f) > 0 && f[0] == strconv.Itoa(uid)
		}
	}
	return false
}

// openAppend opens a log file for appending (0600, parents 0700).
func openAppend(path string) (io.WriteCloser, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
}

// stopOutcome is the last "outcome: X" line codeye stop wrote to log ("" when
// there is none).
func stopOutcome(log string) string {
	raw, err := os.ReadFile(log)
	if err != nil {
		return ""
	}
	out := ""
	for _, line := range strings.Split(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "outcome: "); ok {
			out = strings.TrimSpace(rest)
		}
	}
	return out
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}
