package python

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// mypy identity: an extra-depth type checker, the alternative of pyright
// (docs/ANALYZERS.md#python-팩).
const (
	MypyID             = "python.mypy"
	MypyName           = "mypy"
	MypyTool           = "mypy"
	MypyAdapterVersion = "1"
	MypyParserID       = "mypy-json-lines-v1"
	MypyParserVersion  = "1"
	MypyRulePackID     = "codeye-python-mypy"
	MypyRulePackVer    = "1"
	MypyTestedSeries   = "2.4"
	// mypy 2.4 rejects target versions below 3.10 (measured).
	mypyMinMinor = 10
	mypyMaxMinor = 15
)

// MypyDisabledCodes are the error codes that report the same construct as
// a selected ruff rule on the same line (measured with mypy 2.4.1 and ruff
// 0.16.3 on one fixture, docs/ANALYZERS.md#python-엔진-중복): name-defined F821, no-redef F811,
// str-format F50x/F52x, await-not-async PLE1142.
var MypyDisabledCodes = []string{"await-not-async", "name-defined", "no-redef", "str-format"}

// MypySelection is the rule-pack part of the mypy argv. --config-file= (an
// empty name) disables every configuration file, so repository plugins are
// never imported (measured with a canary plugin) and no repository option
// applies. --no-site-packages: no interpreter is asked for installed
// packages. --no-native-parser: the legacy parser's columns are UTF-8 bytes
// (the native parser's are not, measured).
var MypySelection = func() []string {
	s := []string{"--config-file=", "--no-site-packages", "--explicit-package-bases", "--follow-imports=silent", "--check-untyped-defs", "--no-native-parser"}
	for _, c := range MypyDisabledCodes {
		s = append(s, "--disable-error-code="+c)
	}
	return s
}()

// mypy execution names, in run order.
const (
	execMypyVersion = "mypy.version"
	execMypyCheck   = "mypy.check"
	// execMypyTyped is the run without --check-untyped-defs that tells the
	// results only that option reports (mypyTypedPass).
	execMypyTyped = "mypy.check.typed"
)

// MypyDescriptor is mypy's pack identity (extra depth, not required).
func MypyDescriptor() pack.Descriptor {
	return pack.Descriptor{ID: MypyID, Slots: 1, Name: MypyName, Ecosystem: Ecosystem, Required: false, Tool: MypyTool, VersionArgs: []string{"--version"}, ParseVersion: ParseMypyVersion}
}

// MypyPlan is mypy's tool-independent planner.
var MypyPlan = planFor(MypyDescriptor())

var mypyVersion = regexp.MustCompile(`^mypy ([0-9]+\.[0-9]+\.[0-9]+) \(compiled: (?:yes|no)\)$`)

// ParseMypyVersion reads `mypy --version` ("mypy 2.4.1 (compiled: yes)").
// Development builds ("+dev") are not recognized.
func ParseMypyVersion(stdout []byte) (string, bool) {
	m := mypyVersion.FindStringSubmatch(strings.TrimSpace(string(stdout)))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// Mypy is the configured mypy adapter.
type Mypy struct{ base }

var _ pack.Analyzer = (*Mypy)(nil)

// NewMypy validates the configuration without running anything.
func NewMypy(cfg Config) (*Mypy, error) {
	b, err := newBase(MypyDescriptor(), cfg)
	if err != nil {
		return nil, err
	}
	return &Mypy{base: b}, nil
}

// Run implements pack.Analyzer.
func (a *Mypy) Run(ctx context.Context, job analysis.Job, task analysis.TaskSpec, runner executor.Runner) analysis.TaskResult {
	return a.run(ctx, job, task, runner, mypyRun{})
}

type mypyRun struct{}

// mypyPlatform is the --platform value of the node's operating system.
func mypyPlatform() string {
	switch runtime.GOOS {
	case "windows":
		return "win32"
	case "darwin":
		return "darwin"
	}
	return "linux"
}

// usesSrc reports a src layout: module files under src/ get their module
// names relative to src (MYPYPATH), as pyright resolves them.
func usesSrc(moduleDir string, files []string) bool {
	for _, f := range files {
		if strings.HasPrefix(pack.RelTo(f, moduleDir), "src/") {
			return true
		}
	}
	return false
}

// MypyArgs is the mypy argv after the executable for a target minor; cache,
// report and the file list live in task scratch. skipConfig, when set, is
// the scratch configuration of a rerun that skips the unparsable modules.
func MypyArgs(minor int, cacheDir, reportDir, filesList, skipConfig string) []string {
	return mypyArgs(minor, cacheDir, reportDir, filesList, skipConfig, "")
}

// mypyPreparedSelection is the selection recorded when mypy read a prepared
// package tree: --python-executable at the task's shim replaces
// --no-site-packages (the path is the shim's, never recorded).
func mypyPreparedSelection() []string {
	s := append([]string{}, MypySelection...)
	for i, a := range s {
		if a == "--no-site-packages" {
			s[i] = "--python-executable=codeye-prepared"
		}
	}
	return s
}

// mypyArgs is MypyArgs with the interpreter of a prepared package tree
// ("" keeps --no-site-packages).
func mypyArgs(minor int, cacheDir, reportDir, filesList, skipConfig, pythonExe string) []string {
	args := append([]string{}, MypySelection...)
	if pythonExe != "" {
		for i, a := range args {
			if a == "--no-site-packages" {
				args[i] = "--python-executable=" + pythonExe
			}
		}
	}
	args = append(args, "--python-version", "3."+strconv.Itoa(minor), "--platform", mypyPlatform(), "--cache-dir", cacheDir,
		"-O", "json", "--lineprecision-report", reportDir)
	if skipConfig != "" {
		args = append(args, "--config-file", skipConfig)
	}
	return append(args, "@"+filesList)
}

// mypySkipModule is a module name a configuration section header can hold.
var mypySkipModule = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// mypySkipConfig is the configuration of a rerun: only per-module sections
// that make mypy skip the unparsable modules a remaining file imports
// (follow_imports = skip; measured with 2.4.1, an import of a left-out
// module otherwise stops the rerun at the same syntax error). The global
// options stay the command line's.
func mypySkipConfig(modules []string) []string {
	lines := []string{"[mypy]"}
	for _, mod := range modules {
		lines = append(lines, "", "[mypy-"+mod+"]", "follow_imports = skip")
	}
	return lines
}

// MypyMaxReruns bounds the reruns without unparsable files: mypy stops at
// the first file it cannot parse (exit 2, one syntax record, measured with
// 2.4.1), so each rerun leaves out the files reported so far.
const MypyMaxReruns = 32

// mypyCheckName is the execution of check run i (0: the first run).
func mypyCheckName(i int) string {
	if i == 0 {
		return execMypyCheck
	}
	return fmt.Sprintf("%s.r%02d", execMypyCheck, i)
}

func (mypyRun) execute(rc *runCtx) {
	m := rc.p.Module
	minor, _ := clampMinor(rc.target.Minor, mypyMinMinor, mypyMaxMinor)
	if usesSrc(m.Dir, m.Files) {
		rc.extraEnv["MYPYPATH"] = filepath.Join(rc.moduleAbs, "src")
	}
	// A source next to its stub is not passed: mypy stops at the pair
	// ("Duplicate module named", exit 2) and reads the stub for imports.
	files, _ := mypyStubShadowed(m.Files)
	src := usesSrc(m.Dir, m.Files)
	pythonExe := ""
	if rc.deps != nil {
		if exe, ok := mypyShim(filepath.Join(rc.dirs["cfg"], "venv"), rc.b.cfg.Interpreter, rc.deps); ok {
			pythonExe, rc.depsUsed = exe, true
		} else {
			rc.depsUnused = true
		}
	}
	var skipped []string
	var lastArgs []string
	// The first run and its reruns share the task's one time limit: each
	// rerun gets only what is left.
	rc.deadline = time.Now().Add(rc.b.cfg.Timeout)
checks:
	for i := 0; i <= MypyMaxReruns; i++ {
		name := "files.txt"
		if i > 0 {
			name = fmt.Sprintf("files.r%02d.txt", i)
		}
		list := filepath.Join(rc.dirs["cfg"], name)
		var rels []string
		for _, f := range files {
			// Every line of the @file list is an argument: "./" keeps a name
			// like -x.py from reading as an option.
			rels = append(rels, "./"+pack.RelTo(f, m.Dir))
		}
		if err := writeLines(list, rels); err != nil {
			rc.writeFail = true
			return
		}
		skipConfig := ""
		if len(skipped) > 0 {
			skipConfig = filepath.Join(rc.dirs["cfg"], fmt.Sprintf("mypy.r%02d.ini", i))
			if err := writeLines(skipConfig, mypySkipConfig(skipped)); err != nil {
				rc.writeFail = true
				return
			}
		}
		exec := mypyCheckName(i)
		lastArgs = mypyArgs(minor, rc.dirs["cache"], filepath.Join(rc.dirs["cfg"], "typed-report"), list, skipConfig, pythonExe)
		r := rc.exec(exec, mypyArgs(minor, rc.dirs["cache"], rc.dirs["report"], list, skipConfig, pythonExe), nil)
		if r == nil {
			return
		}
		rc.checks = append(rc.checks, exec)
		if r.Status != executor.StatusExited || pack.ExitCode(r) != 2 || !pack.StreamsComplete(r) {
			break checks
		}
		// Exit 2 with syntax records of listed files: run again without
		// them. Anything else that stops mypy is the run's outcome.
		bad := map[string]bool{}
		for _, el := range parseJSONLines(r.Stdout.Data).Values {
			var rec mypyRecord
			if decodeStrict(el.Raw, &rec) != nil || rec.File == nil || rec.Code == nil || *rec.Code != "syntax" {
				continue
			}
			if rel, ok := govet.StripWorkspace(*rec.File, m.Dir, rc.roots, true); ok && slices.Contains(files, rel) {
				bad[rel] = true
			}
		}
		if len(bad) == 0 {
			return
		}
		files = slices.DeleteFunc(files, func(f string) bool { return bad[f] })
		for _, f := range slices.Sorted(maps.Keys(bad)) {
			if mod := mypyModuleName(pack.RelTo(f, m.Dir), src); mypySkipModule.MatchString(mod) && !slices.Contains(skipped, mod) {
				skipped = append(skipped, mod)
			}
		}
		if len(files) == 0 {
			return
		}
	}
	mypyTypedPass(rc, lastArgs)
}

// mypyTypedMargin is the time beyond twice the last check the typed pass
// needs left before it starts.
const mypyTypedMargin = 5 * time.Second

// mypyTypedPass runs mypy once more without --check-untyped-defs when the
// last check reported errors and the repository's own mypy configuration
// leaves untyped definitions unchecked somewhere (analysis.Job.MypyTypedPass,
// A177). A result of the last check that this run does not report exists
// only because CODEYE checks the bodies of functions without annotations;
// the observation records that (extra_option). The run shares the task's
// time limit; when it exits (with any code) without a clean record of its
// results no result is marked. Like every execution, it fails the task if
// it does not end cleanly (time out, truncated output), so it starts only
// when twice the last check's time is left.
func mypyTypedPass(rc *runCtx, args []string) {
	if !rc.job.ToolOptions || !rc.job.MypyTypedPass || len(rc.checks) == 0 || args == nil || time.Until(rc.deadline) <= 0 {
		return
	}
	last := rc.results[rc.checks[len(rc.checks)-1]]
	if last == nil || last.Status != executor.StatusExited || pack.ExitCode(last) != 1 || !pack.StreamsComplete(last) || rc.stopped {
		return
	}
	// The pass runs only with time for it: at least twice what the last
	// check took, so a pass that cannot finish is not started (a timeout
	// would end the task as timed out).
	if took := last.EndedAt.Sub(last.StartedAt); took < 0 || time.Until(rc.deadline) < 2*took+mypyTypedMargin {
		return
	}
	typed := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--check-untyped-defs" })
	spent := rc.budgetSpent
	if rc.exec(execMypyTyped, typed, nil) == nil && !rc.cancelled && !rc.writeFail {
		// No time was left: the checks' outcome stands.
		rc.budgetSpent, rc.stopped = spent, false
	}
}

// mypyTypedKeys are the records of a clean run of the typed pass, as text
// (file, place, code, severity, message); nil when the pass did not run or
// did not finish cleanly.
func mypyTypedKeys(r *executor.Result) map[string]bool {
	if r == nil || r.Status != executor.StatusExited || (pack.ExitCode(r) != 0 && pack.ExitCode(r) != 1) || !pack.StreamsComplete(r) || r.Cleanup == executor.CleanupUncertain {
		return nil
	}
	keys := map[string]bool{}
	for _, el := range parseJSONLines(r.Stdout.Data).Values {
		var rec mypyRecord
		if decodeStrict(el.Raw, &rec) == nil {
			keys[rec.key()] = true
		}
	}
	return keys
}

// key is the identity of a record across the check and the typed pass.
func (rec mypyRecord) key() string {
	part := func(s *string) string {
		if s == nil {
			return "\x01"
		}
		return *s
	}
	num := func(n *int) string {
		if n == nil {
			return "\x01"
		}
		return strconv.Itoa(*n)
	}
	return strings.Join([]string{part(rec.File), num(rec.Line), num(rec.Column), num(rec.EndLine), num(rec.EndColumn), part(rec.Code), part(rec.Severity), part(rec.Message)}, "\x00")
}

// mypyStubShadowed splits the module's files into the files mypy is given
// and the sources left out because their stub sits next to them (x.py with
// x.pyi in the same directory). Both name one module: given both, mypy 2.4.1
// stops with "Duplicate module named" before checking anything (measured);
// given the stub alone it checks the stub and resolves imports of the module
// to it, as it does for an installed package (PEP 484: the stub takes
// precedence). The body of such a source is not type-checked.
func mypyStubShadowed(files []string) (kept, shadowed []string) {
	stubs := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, ".pyi") {
			stubs[f] = true
		}
	}
	kept = []string{}
	for _, f := range files {
		if strings.HasSuffix(f, ".py") && stubs[f+"i"] {
			shadowed = append(shadowed, f)
			continue
		}
		kept = append(kept, f)
	}
	return kept, shadowed
}

// mypyRecord is one -O json record of mypy 2.4.
type mypyRecord struct {
	File      *string `json:"file"`
	Line      *int    `json:"line"`
	Column    *int    `json:"column"`
	EndLine   *int    `json:"end_line"`
	EndColumn *int    `json:"end_column"`
	Message   *string `json:"message"`
	Hint      *string `json:"hint"`
	Code      *string `json:"code"`
	Severity  *string `json:"severity"`
}

// mypyCategory is the policy codeye-python-mypy v1.
func mypyCategory(code, severity string) string {
	switch {
	case severity == "note", strings.HasPrefix(code, "unused-"), strings.HasPrefix(code, "redundant-"), code == "deprecated", code == "annotation-unchecked":
		return "maintainability"
	}
	return "correctness"
}

// mypyModuleName is the module name mypy gives a module-relative file with
// --explicit-package-bases (base: the module directory, or src).
func mypyModuleName(rel string, src bool) string {
	if src && strings.HasPrefix(rel, "src/") {
		rel = rel[len("src/"):]
	}
	rel = strings.TrimSuffix(strings.TrimSuffix(rel, ".pyi"), ".py")
	name := strings.ReplaceAll(rel, "/", ".")
	return strings.TrimSuffix(name, ".__init__")
}

// readLinePrecision reads the module names of lineprecision.txt, the
// report of the modules mypy analyzed.
func readLinePrecision(p string) (map[string]bool, bool) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	out := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	header := 0
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		switch {
		case len(f) == 0:
			continue
		case header == 0:
			if len(f) != 7 || f[0] != "Name" {
				return nil, false
			}
			header++
			continue
		case header == 1:
			if strings.Trim(f[0], "-") != "" {
				return nil, false
			}
			header++
			continue
		case len(f) != 7:
			return nil, false
		}
		for _, n := range f[1:] {
			if _, err := strconv.Atoi(n); err != nil {
				return nil, false
			}
		}
		out[f[0]] = true
	}
	return out, sc.Err() == nil && header == 2
}

func (mypyRun) assemble(rc *runCtx) obsdoc.Document {
	selection := append([]string{}, MypySelection...)
	if rc.depsUsed {
		selection = mypyPreparedSelection()
	}
	rp := obsdoc.RulePack{ID: MypyRulePackID, Version: MypyRulePackVer, Selection: selection, RepositoryConfig: obsdoc.RepoConfigOverridden,
		SourceSuppressions: obsdoc.SuppressHonored, ConfigFiles: []obsdoc.ConfigFile{}, UnreportedSuppressionRules: []string{}}
	bd := newBuilder(rc, obsdoc.Component{ID: MypyName, Version: MypyAdapterVersion}, obsdoc.Component{ID: MypyParserID, Version: MypyParserVersion}, rp)
	bd.identify(seriesTested(MypyTestedSeries))
	bd.targetVersion(mypyMinMinor, mypyMaxMinor)
	m := rc.p.Module
	src := usesSrc(m.Dir, m.Files)
	bd.doc.Target.Properties["platform"] = mypyPlatform()
	if src {
		bd.doc.Target.Properties["mypy_path"] = "src"
	}
	bd.limit(rc.thirdPartyLimitations()...)
	bd.limit(LimDefaultContext)
	given, shadowed := mypyStubShadowed(m.Files)
	if len(shadowed) > 0 {
		// The stub was checked in the source's place; the source is one of
		// the planned files mypy did not process.
		bd.limit(LimStubShadowed)
		names := map[string]bool{}
		for _, f := range shadowed {
			names[f] = true
		}
		bd.doc.Target.Properties[PropStubShadowed] = unparsableList(names)
	}
	checks := rc.checks
	if len(checks) == 0 {
		checks = []string{execMypyCheck}
	}
	outcome := append([]string{execMypyVersion}, checks...)
	if rc.results[execMypyTyped] != nil {
		// Like every execution of a task, the typed pass must end cleanly
		// for the task to succeed (a succeeded task records no execution
		// that timed out or was truncated); mypyTypedPass starts it only
		// with time for it.
		outcome = append(outcome, execMypyTyped)
	}
	bd.executions(outcome...)
	typedKeys := mypyTypedKeys(rc.results[execMypyTyped])
	if rc.budgetSpent {
		// The time limit ran out before a rerun without the unparsable
		// files: the syntax errors found so far stay, nothing was
		// type-checked.
		bd.fail(domain.TaskTimedOut, ReasonTimeout, obsdoc.ExitTimeout)
		bd.limit(LimMypyRerunsTimedOut)
	}

	syntax := map[string]bool{}
	var processed []string
	for i, name := range checks {
		r := rc.results[name]
		if r == nil {
			continue
		}
		last := i == len(checks)-1
		ls := parseJSONLines(r.Stdout.Data)
		bd.doc.Parse.Records += len(ls.Values)
		bd.doc.Parse.UnparsedBytes += ls.UnparsedBytes
		if ls.DecodeError != "" {
			bd.doc.Parse.DecodeError = ls.DecodeError
		}
		if len(ls.Values) > 0 || ls.UnparsedBytes > 0 {
			bd.output = true
		}
		sha := obsdoc.SHA256Hex(r.Stdout.Data)
		errors, blocking, runSyntax := 0, false, 0
		// mypy gives the code "syntax" to errors that stop it (exit 2) and
		// to type comment errors that do not (exit 1 with every file
		// checked, measured with 2.4.1). Only a run that stopped leaves the
		// file out; the stopped file's other records are the parser's too.
		stopped := r.Status == executor.StatusExited && pack.ExitCode(r) == 2
		stoppedAt := map[string]bool{}
		if stopped {
			for _, el := range ls.Values {
				var rec mypyRecord
				if decodeStrict(el.Raw, &rec) == nil && rec.File != nil && rec.Code != nil && *rec.Code == "syntax" {
					stoppedAt[*rec.File] = true
				}
			}
		}
		for _, el := range ls.Values {
			var rec mypyRecord
			if err := decodeStrict(el.Raw, &rec); err != nil || rec.File == nil || rec.Line == nil || rec.Column == nil || rec.EndLine == nil || rec.EndColumn == nil ||
				rec.Message == nil || rec.Severity == nil {
				bd.doc.Parse.ShapeErrors++
				continue
			}
			code, sev := "", *rec.Severity
			if rec.Code != nil {
				code = *rec.Code
			}
			if sev == "error" {
				errors++
			}
			ref := obsdoc.RawRef{Execution: name, Stream: "stdout", StreamSHA256: sha, RecordIndex: el.Index, ByteStart: el.Start, ByteEnd: el.End}
			switch {
			case code == "syntax" && stopped:
				// The file is left out of the next run; its syntax error is
				// the file's observation.
				runSyntax++
				bd.unparsable(syntax, code, sev, *rec.Message, *rec.File, &place{StartLine: *rec.Line, StartCol: *rec.Column + 1, EndLine: *rec.EndLine, EndCol: *rec.EndColumn + 1, Unit: unitByte}, ref)
				continue
			case stoppedAt[*rec.File]:
				// Another record of a file mypy stopped at (a type comment
				// error next to the syntax error): the file is unparsable
				// and its first syntax error is its observation.
				continue
			case !last:
				// A run that stopped at a syntax error reports nothing else.
				bd.doc.Parse.ShapeErrors++
				continue
			case code == "import-not-found":
				// No dependency is installed: an unresolved import is a
				// coverage gap; the module's names become Any (no
				// follow-on errors, measured).
				bd.doc.Coverage.Units[UnitImportUnresolved]++
				bd.limit(LimImportsUnresolved)
				continue
			case code == "import-untyped":
				bd.doc.Coverage.Units[UnitStubMissing]++
				bd.limit(LimStubsMissing)
				continue
			case *rec.Line < 1 && sev == "error":
				// A record without a position (duplicate module, invalid
				// package name) blocks the whole run.
				blocking = true
				bd.toolError(name, "blocking", *rec.File, 0, 0, *rec.Message)
				continue
			}
			rule := code
			if rule == "" {
				rule = "mypy-" + sev
			}
			pl := place{StartLine: *rec.Line, StartCol: *rec.Column + 1, EndLine: *rec.EndLine, EndCol: *rec.EndColumn + 1, Unit: unitByte}
			n := len(bd.doc.Observations)
			bd.observe(rule, mypyCategory(code, sev), sev, *rec.Message, *rec.File, pl, ref, false)
			if typedKeys != nil && !typedKeys[rec.key()] && len(bd.doc.Observations) > n {
				bd.doc.Observations[n].ExtraOption = obsdoc.ExtraOptionCheckUntypedDefs
			}
		}
		if bd.doc.Parse.ShapeErrors > 0 || ls.UnparsedBytes > 0 || ls.DecodeError != "" {
			bd.unparsed()
		}
		switch code := pack.ExitCode(r); {
		case r.Status != executor.StatusExited:
		case code == 0 && errors == 0, code == 1 && errors > 0 && !blocking && runSyntax == 0:
		case code == 2 && runSyntax > 0 && !last:
			// A syntax error stops mypy before type checking (exit 2); the
			// next run leaves the file out.
		case code == 2 && runSyntax > 0:
			// mypy could not be run past it (not a listed file, or the
			// rerun bound): nothing was type-checked.
			bd.fail(domain.TaskFailed, ReasonSyntaxErrors, obsdoc.ExitExecutionError)
		case code == 2:
			bd.fail(domain.TaskFailed, "mypy_failed", obsdoc.ExitConfigurationError)
		default:
			bd.fail(domain.TaskFailed, ReasonExitMismatch, obsdoc.ExitExecutionError)
		}
		if len(bytes.TrimSpace(r.Stderr.Data)) > 0 {
			bd.limit(LimStderrOutput)
		}
		// The line precision report lists every module mypy analyzed; a
		// listed file whose module is not in it was not processed.
		if last && (pack.ExitCode(r) == 0 || pack.ExitCode(r) == 1) {
			if names, ok := readLinePrecision(filepath.Join(rc.dirs["report"], "lineprecision.txt")); ok {
				processed = []string{}
				for _, f := range given {
					if names[mypyModuleName(pack.RelTo(f, m.Dir), src)] {
						processed = append(processed, f)
					}
				}
			}
		}
	}
	return bd.finish(processed, syntax)
}
