package tsc

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts/jststest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Replay tests run in CI without Node: the executions return the redacted
// streams captured from tsc 6.0.3 in testdata/ (see the capture command in
// real_test.go). The fixture sources are the ones the captures were taken
// from; changing them requires a new capture.

func replayFiles(t *testing.T, name string) map[string]string {
	cases := map[string]map[string]string{
		"clean":      {"tsconfig.json": fixCleanConfig, "src/a.ts": fixClean},
		"gap":        {"tsconfig.json": fixConfig, "src/main.ts": fixGap},
		"syntax":     {"tsconfig.json": fixConfig, "src/bad.ts": fixSyntax, "src/ok.ts": fixTypeErr},
		"solution":   {"tsconfig.json": fixSolution, "tsconfig.app.json": fixSolutionApp, "tsconfig.node.json": fixSolutionNod, "src/main.ts": fixTypeErr, "vite.config.ts": fixClean},
		"extends":    {"tsconfig.json": fixPackageExt, "src/a.ts": fixClean},
		"no-inputs":  {"tsconfig.json": fixNoInputs, "src/a.ts": fixClean},
		"deprecated": {"tsconfig.json": fixDeprecated, "src/a.ts": fixTypeErr},
		"assets":     {"tsconfig.json": fixConfig, "src/main.ts": fixAssets, "src/styles/main.css": fixStyles},
		"assetgap":   {"tsconfig.json": fixConfig, "src/main.ts": fixAssetGap, "src/styles/main.css": fixStyles},
		"untyped":    {"tsconfig.json": fixConfig, "src/main.ts": fixUntyped, "src/legacy.js": fixLegacyJS},
		"untypedgap": {"tsconfig.json": fixConfig, "src/main.ts": fixUntypedGap, "src/legacy.js": fixLegacyJS},
	}
	if name == "monorepo" {
		return jststest.MonorepoFiles(t, 4)
	}
	if name == "generated" {
		return jststest.GeneratedModuleFiles(false)
	}
	if name == "generated-package" {
		return jststest.GeneratedModuleWithPackageFiles()
	}
	if name == "generated-most" {
		return jststest.MostGeneratedModuleFiles()
	}
	files, ok := cases[name]
	if !ok {
		t.Fatalf("no fixture for %s", name)
	}
	return caseFiles(files)
}

func replayRun(t *testing.T, name, key string, mutate func(jststest.Recorded, *executor.Result)) (*jststest.Replay, obsdoc.Document) {
	t.Helper()
	return replayJob(t, name, key, func(*analysis.Job) {}, mutate)
}

func replayJob(t *testing.T, name, key string, change func(*analysis.Job), mutate func(jststest.Recorded, *executor.Result)) (*jststest.Replay, obsdoc.Document) {
	t.Helper()
	a := fakeAnalyzer(t)
	fx := packtest.NewFixture(t, "", replayFiles(t, name), domain.Scope{})
	change(&fx.Job)
	r := &jststest.Replay{T: t, Steps: jststest.LoadCapture(t, name), Mutate: mutate, Match: func(step jststest.Recorded, s executor.Spec) bool {
		switch {
		case step.Name == execVersion:
			return slices.Equal(s.Args[1:], []string{"--version"})
		case strings.HasPrefix(step.Name, execConfig):
			return slices.Contains(s.Args, "--showConfig")
		}
		return !slices.Contains(s.Args, "--showConfig") && slices.Contains(s.Args, "--noEmit")
	}}
	res := packtest.RunTask(t, a, fx.Job, key, r)
	doc, raw := jststest.ReadEnvelope(t, fx.Job, res)
	packtest.AssertNoNodePaths(t, raw, nodePaths(a, fx)...)
	for _, s := range r.Specs {
		p := s.Args[slices.Index(s.Args, "-p")+1:]
		if s.Args[1] != "--version" && (len(p) == 0 || !strings.HasPrefix(p[0], "./")) || s.Env["PATH"] != a.script.Node.Dir || !jststest.EnvAllowlisted(s.Env) ||
			!strings.HasPrefix(s.Dir, fx.Job.Snapshot.WorkspaceDir) || slices.Contains(s.Args, "--build") || slices.Contains(s.Args, "-b") {
			t.Fatalf("spec %+v", s)
		}
	}
	return r, doc
}

// TC-1852: a package that is not installed is a failure where the job
// downloads packages, and where anything else is wrong with the run. A
// missing file of the repository (assetgap) is no package.
func TestMissingPackageIsAFailureUnlessDownloadsAreOff(t *testing.T) {
	fetches := func(j *analysis.Job) { j.AllowDependencyFetch = true }
	off := func(*analysis.Job) {}
	for name, c := range map[string]struct {
		change func(*analysis.Job)
		mutate func(jststest.Recorded, *executor.Result)
	}{
		"downloads on": {fetches, nil},
		"a syntax error": {off, func(step jststest.Recorded, r *executor.Result) {
			if strings.HasPrefix(step.Name, execCheck) {
				r.Stdout.Data = append(r.Stdout.Data, "src/main.ts(1,1): error TS1005: ';' expected.\n"...)
				r.Stdout.TotalBytes = int64(len(r.Stdout.Data))
			}
		}},
		"another exit": {off, func(step jststest.Recorded, r *executor.Result) {
			if strings.HasPrefix(step.Name, execCheck) {
				code := 0
				r.ExitCode = &code
			}
		}},
	} {
		if _, doc := replayJob(t, "gap", "tsc", c.change, c.mutate); doc.Outcome.TaskStatus != domain.TaskFailed || *doc.Outcome.Reason != ReasonDependency || doc.Coverage.ProcessedPaths != nil {
			t.Errorf("%s: %s/%s", name, doc.Outcome.TaskStatus, *doc.Outcome.Reason)
		}
	}
}

func TestReplayTscCaptures(t *testing.T) {
	for _, c := range []struct {
		name, key string
		status    domain.TaskStatus
		reason    string
		rules     []string
		processed int
	}{
		{"monorepo", "tsc.m01", domain.TaskSucceeded, "", []string{"TS2322"}, 3},
		{"clean", "tsc", domain.TaskSucceeded, "", nil, 1},
		{"gap", "tsc", domain.TaskUnsupported, pack.ReasonDownloadsOff, nil, -1},
		{"syntax", "tsc", domain.TaskFailed, ReasonSyntax, nil, -1},
		{"solution", "tsc", domain.TaskSucceeded, "", []string{"TS2322"}, 2},
		{"extends", "tsc", domain.TaskFailed, ReasonExtendsUnresolved, nil, -1},
		{"no-inputs", "tsc", domain.TaskUnsupported, ReasonNoInputs, nil, 0},
		{"deprecated", "tsc", domain.TaskSucceeded, "", []string{"TS2322"}, 1},
		{"assets", "tsc", domain.TaskSucceeded, "", []string{"TS2322"}, 1},
		{"assetgap", "tsc", domain.TaskFailed, ReasonDependency, nil, -1},
		{"untyped", "tsc", domain.TaskSucceeded, "", []string{"TS7006", "TS2322"}, 1},
		{"untypedgap", "tsc", domain.TaskUnsupported, pack.ReasonDownloadsOff, nil, -1},
		{"generated", "tsc", domain.TaskSucceeded, "", []string{"TS2322"}, 4},
		{"generated-most", "tsc", domain.TaskFailed, ReasonDependency, nil, -1},
		{"generated-package", "tsc", domain.TaskUnsupported, pack.ReasonDownloadsOff, nil, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, doc := replayRun(t, c.name, c.key, nil)
			var rules []string
			for _, o := range doc.Observations {
				rules = append(rules, o.RuleID)
			}
			if doc.Outcome.TaskStatus != c.status || (c.reason != "" && *doc.Outcome.Reason != c.reason) || !slices.Equal(rules, c.rules) {
				t.Fatalf("%s: %+v rules %v errors %+v", c.name, doc.Outcome, rules, doc.ToolErrors)
			}
			if (c.processed < 0) != (doc.Coverage.ProcessedPaths == nil) || (c.processed >= 0 && len(doc.Coverage.ProcessedPaths) != c.processed) {
				t.Fatalf("%s: processed %v", c.name, doc.Coverage.ProcessedPaths)
			}
			if strings.HasSuffix(c.name, "generated-package") || strings.HasSuffix(c.name, "generated-most") {
				// A failed task lists the import of the generated module,
				// also beside a missing package.
				if !slices.ContainsFunc(doc.ToolErrors, func(te obsdoc.ToolError) bool {
					return te.Kind == "dependency" && strings.Contains(te.Message, "./generated/v.js")
				}) {
					t.Fatalf("%s: tool errors %+v", c.name, doc.ToolErrors)
				}
			}
			if hasAssets := slices.Contains(doc.Limitations, jsts.LimAssetImports); hasAssets != (c.name == "assets" || c.name == "assetgap") {
				t.Fatalf("%s: limitations %v", c.name, doc.Limitations)
			}
			if untyped := slices.Contains(doc.Limitations, jsts.LimUntypedModules); untyped != (c.name == "untyped" || c.name == "untypedgap") {
				t.Fatalf("%s: limitations %v", c.name, doc.Limitations)
			}
			if c.name == "untypedgap" {
				// only the missing package is a gap; TS7016 is not.
				for _, te := range doc.ToolErrors {
					if te.Kind == "dependency" && !strings.Contains(te.Message, "TS2307") {
						t.Fatalf("untypedgap dependency error %v", te.Message)
					}
				}
			}
			if c.name == "assetgap" {
				// only the stylesheet that is not in the snapshot is a gap.
				var deps []string
				for _, te := range doc.ToolErrors {
					if te.Kind == "dependency" {
						deps = append(deps, te.Message)
					}
				}
				if len(deps) != 1 || !strings.Contains(deps[0], "missing.css") {
					t.Fatalf("assetgap dependency errors %v", deps)
				}
			}
			if repo := slices.Contains(doc.Limitations, jsts.LimRepositoryImports); repo != (c.name == "generated") {
				t.Fatalf("%s: limitations %v", c.name, doc.Limitations)
			}
			if c.name == "generated" && (len(doc.ToolErrors) != 0 || len(doc.Coverage.UnitsNotAnalyzed) != 1 || doc.Coverage.Units[FileGap] != 3) {
				t.Fatalf("generated: %+v %+v %v", doc.ToolErrors, doc.Coverage.UnitsNotAnalyzed, doc.Coverage.Units)
			}
			if c.name == "generated-most" {
				// the missing module is a dependency tool error of the importing
				// file; the independent type error is withheld with the rest.
				if len(doc.ToolErrors) != 2 || doc.ToolErrors[0].Kind != "dependency" || *doc.ToolErrors[0].Path != "src/a.ts" || doc.ToolErrors[1].Kind != "withheld" {
					t.Fatalf("generated-most tool errors %+v", doc.ToolErrors)
				}
			}
			if c.name == "gap" {
				kinds := map[string]int{}
				for _, te := range doc.ToolErrors {
					kinds[te.Kind]++
				}
				// TS2307 is the gap; TS7006 (follows from it) and TS2322 are withheld.
				if kinds["dependency"] != 1 || kinds["withheld"] != 2 {
					t.Fatalf("gap tool errors %+v", doc.ToolErrors)
				}
			}
		})
	}
}

func TestReplayTscDamaged(t *testing.T) {
	isCheck := func(s jststest.Recorded) bool { return s.Name == execCheck }
	for _, c := range []struct {
		name, reason string
		mutate       func(jststest.Recorded, *executor.Result)
	}{
		{"truncated", ReasonOutputTruncated, func(s jststest.Recorded, r *executor.Result) {
			if isCheck(s) {
				r.Stdout.Data, r.Stdout.Truncated = r.Stdout.Data[:len(r.Stdout.Data)/2], true
			}
		}},
		{"garbled", ReasonOutputUnparsed, func(s jststest.Recorded, r *executor.Result) {
			if isCheck(s) {
				r.Stdout.Data = append(r.Stdout.Data, []byte("garbage\n")...)
				r.Stdout.TotalBytes = int64(len(r.Stdout.Data))
			}
		}},
		{"exit-zero", ReasonExitMismatch, func(s jststest.Recorded, r *executor.Result) {
			if isCheck(s) {
				zero := 0
				r.ExitCode = &zero
			}
		}},
		{"version-garbage", ReasonToolVersion, func(s jststest.Recorded, r *executor.Result) {
			if s.Name == execVersion {
				r.Stdout.Data = []byte("Version 6.1.0-dev.20260101\n")
				r.Stdout.TotalBytes = int64(len(r.Stdout.Data))
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, doc := replayRun(t, "monorepo", "tsc.m01", c.mutate)
			if doc.Outcome.TaskStatus != domain.TaskFailed || *doc.Outcome.Reason != c.reason || doc.Coverage.ProcessedPaths != nil && len(doc.Coverage.ProcessedPaths) > 0 {
				t.Fatalf("%s: %+v %+v", c.name, doc.Outcome, doc.Coverage)
			}
			if c.name == "version-garbage" && len(r.Specs) != 1 {
				t.Fatalf("an unidentified tsc ran: %d", len(r.Specs))
			}
		})
	}
}

// docs/analyzers/javascript.md#저장소-코드와-tsconfig-검사: a diagnostic about a file or a configuration file outside
// the workspace is never echoed, and a quoted host path in a global
// diagnostic is withheld; the run is refused as reading outside files.
func TestReplayTscHostDiagnosticsWithheld(t *testing.T) {
	inject := "/etc/host-secret.ts(1,1): error TS2322: MARKER-host-text\n" +
		"/etc/host-secret.json(1,1): error TS5024: MARKER-config-text\n" +
		"error TS5083: Cannot read file '/etc/host-secret/tsconfig.json'.\n"
	_, doc := replayRun(t, "monorepo", "tsc.m01", func(s jststest.Recorded, r *executor.Result) {
		if s.Name == execCheck {
			r.Stdout.Data = append([]byte(inject), r.Stdout.Data...)
			r.Stdout.TotalBytes = int64(len(r.Stdout.Data))
		}
	})
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"MARKER-host-text", "MARKER-config-text", "/etc/host-secret"} {
		if strings.Contains(string(raw), marker) {
			t.Fatalf("host diagnostic echoed (%s): %s", marker, raw)
		}
	}
	if doc.Outcome.TaskStatus != domain.TaskSkippedPolicy || *doc.Outcome.Reason != ReasonFilesOutside || !slices.Contains(doc.Limitations, "program_files_outside_snapshot") {
		t.Fatalf("%+v %v", doc.Outcome, doc.Limitations)
	}
}

// TC-1385: a module whose package.json pins a TypeScript line that excludes
// the tsc that ran records compiler_version_differs and the pinned version;
// the same run with a pin the compiler satisfies (a matching line, >=5,
// ^5 || ^6, *, latest), or with none, records neither.
func TestReplayTscCompilerVersion(t *testing.T) {
	for pin, differs := range map[string]bool{"~5.8.3": true, "^5.8.0": true, "^6.0.0": false, ">=5": false, "^5 || ^6": false, "*": false, "latest": false, "": false} {
		files := replayFiles(t, "clean")
		if pin != "" {
			files["package.json"] = "{\"name\":\"jsts-case\",\"private\":true,\"devDependencies\":{\"typescript\":\"" + pin + "\"}}\n"
		}
		a := fakeAnalyzer(t)
		fx := packtest.NewFixture(t, "", files, domain.Scope{})
		r := &jststest.Replay{T: t, Steps: jststest.LoadCapture(t, "clean"), Match: func(step jststest.Recorded, s executor.Spec) bool {
			switch {
			case step.Name == execVersion:
				return slices.Equal(s.Args[1:], []string{"--version"})
			case strings.HasPrefix(step.Name, execConfig):
				return slices.Contains(s.Args, "--showConfig")
			}
			return !slices.Contains(s.Args, "--showConfig") && slices.Contains(s.Args, "--noEmit")
		}}
		res := packtest.RunTask(t, a, fx.Job, "tsc", r)
		doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
		got := slices.Contains(doc.Limitations, jsts.LimCompilerVersionDiffers)
		if res.Status != domain.TaskSucceeded || got != differs || (doc.Target.Properties[jsts.PropRepositoryTypeScript] != "") != differs {
			t.Fatalf("pin %q: %s limitations %v properties %v", pin, res.Status, doc.Limitations, doc.Target.Properties)
		}
	}
}
