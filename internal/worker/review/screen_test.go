package review

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// screenStub is the go vet stub plus the structure and secrets envelopes
// (docs/ANALYZERS.md): "lizard" with one complexity metric on gateway.go and the secrets task with one
// detection on gateway.go, where the test planted a value the platform's
// Sensitive pattern does not recognize. mode is the secrets task outcome:
// "" a complete successful scan, "not_run" the not-configured stand-in,
// "failed" a failed scan, "missing" no envelope at all, "partial" a scan
// that failed after reporting the detection (partial parse). Descriptors names
// the analyzers as the production composite does.
type screenStub struct{ mode string }

func (screenStub) Descriptors() []pack.Descriptor {
	return []pack.Descriptor{{ID: "go.vet", Name: "go-vet"}, {ID: "any.lizard", Name: "lizard", Purpose: obsdoc.PurposeMetrics}, {ID: "any.gitl" + "eaks", Name: secretsTaskKey, Purpose: obsdoc.PurposeSecrets}}
}

const secretsTaskKey = "secrets"

func (screenStub) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: pack.CompositeName, Version: "stub", Capability: pack.Capability}
}

func (screenStub) Plan(ctx context.Context, j analysis.Job) ([]analysis.TaskSpec, error) {
	plan, _ := vetStub{}.Plan(ctx, j)
	for _, k := range []string{"lizard", secretsTaskKey} {
		plan = append(plan, analysis.TaskSpec{Key: k, Title: k, Stage: domain.StageStaticAnalysis})
	}
	return plan, nil
}

func (w screenStub) Run(ctx context.Context, j analysis.Job, t analysis.TaskSpec, r executor.Runner) analysis.TaskResult {
	if pack.Owns("go-vet", t.Key) {
		return vetStub{obs: gatewayObservation}.Run(ctx, j, t, r)
	}
	if t.Key == secretsTaskKey && w.mode == "missing" {
		return analysis.TaskResult{Status: domain.TaskFailed, Reason: "handler_error"}
	}
	id, rule, msg, category, purpose := "any.lizard", "cyclomatic_complexity", "Forward(...) at gateway.go:10: NCSS 5, CCN 17", "maintainability", obsdoc.PurposeMetrics
	var metric *obsdoc.Metric
	if t.Key == secretsTaskKey {
		id, rule, msg, category, purpose = "any.gitl"+"eaks", "aws-access-token", "secret detected by gitl"+"eaks rule aws-access-token (value withheld)", "security", obsdoc.PurposeSecrets
	} else {
		metric = &obsdoc.Metric{Name: "cyclomatic_complexity", Value: 17, Threshold: 16, Unit: "count"}
	}
	doc := obsdoc.New(obsdoc.Analyzer{ID: id, Ecosystem: "any", Purpose: purpose}, obsdoc.Component{ID: t.Key, Version: "1"}, obsdoc.Component{ID: t.Key + "-stub", Version: "1"}, t.Key, j.Snapshot.Digest)
	doc.Module.Dir, doc.Tool.Name = ".", t.Key
	version := "1.0.0"
	doc.Tool.Version, doc.Tool.VersionTested = &version, true
	doc.RulePack = obsdoc.RulePack{ID: "stub", Version: "1", Selection: []string{}, RepositoryConfig: obsdoc.RepoConfigOverridden, SourceSuppressions: obsdoc.SuppressHonored,
		ConfigFiles: []obsdoc.ConfigFile{}, UnreportedSuppressionRules: []string{}}
	stdout := []byte("record\n")
	code := 0
	doc.Executions = []obsdoc.Execution{{Name: t.Key + ".run", Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed,
		Command: analysis.ManifestCommand{Argv: []string{t.Key}, Dir: ".", EnvKeys: []string{}},
		Stdout:  obsdoc.StreamRef{SHA256: obsdoc.SHA256Hex(stdout), CapturedBytes: int64(len(stdout)), TotalBytes: int64(len(stdout))}, Stderr: obsdoc.StreamRef{SHA256: obsdoc.SHA256Hex(nil)}}}
	var sha string
	for _, e := range j.Snapshot.Manifest.Entries {
		if e.Path == "gateway.go" {
			sha = e.SHA256
		}
	}
	p := "gateway.go"
	doc.Observations = []obsdoc.Observation{{ID: obsdoc.ObservationID(id, ".", p, rule, "gateway.go:17", "gateway.go:17", msg, 0), RuleID: rule, Category: category, RawMessage: msg,
		Path: &p, Location: &obsdoc.Location{Path: p, StartLine: 17, EndLine: 17, ColumnUnit: "byte", BlobSHA256: sha}, LocationState: obsdoc.LocationResolved,
		Related: []obsdoc.Related{}, RawRef: obsdoc.RawRef{Execution: t.Key + ".run", Stream: "stdout", StreamSHA256: obsdoc.SHA256Hex(stdout), ByteEnd: int64(len(stdout))}, Unit: p, Metric: metric}}
	doc.Outcome = obsdoc.Outcome{TaskStatus: domain.TaskSucceeded, ExitClass: obsdoc.ExitSuccessWithFindings}
	if metric != nil {
		doc.Outcome.ExitClass = obsdoc.ExitSuccessWithoutFindings
		doc.Limitations = []string{"metrics_not_defects"}
	}
	doc.Coverage.ProcessedPaths = []string{p}
	doc.Parse.OK = true
	if t.Key == secretsTaskKey && strings.HasPrefix(w.mode, "proven") {
		// A scan that proves its reading (A117) and reports nothing: it
		// lists every non-empty file it read, gateway.go too only in
		// "proven-all".
		doc.Observations = []obsdoc.Observation{}
		doc.Outcome.ExitClass = obsdoc.ExitSuccessWithoutFindings
		doc.Target.Properties[obsdoc.PropReadProof] = obsdoc.ReadProofMarkedPieces
		doc.Coverage.ProcessedPaths = []string{}
		for _, e := range j.Snapshot.Manifest.Entries {
			if e.Kind == "file" && e.ExcludedReason == "" && e.Size != nil && *e.Size > 0 && (e.Path != p || w.mode != "proven") {
				doc.Coverage.ProcessedPaths = append(doc.Coverage.ProcessedPaths, e.Path)
			}
		}
		slices.Sort(doc.Coverage.ProcessedPaths)
		if w.mode == "proven-all-screening" {
			// The read check's screening codes (obsdoc.ScreeningLimitations).
			doc.Limitations = append(doc.Limitations, obsdoc.ScreeningLimitations...)
		}
	} else if t.Key == secretsTaskKey && w.mode == "partial" {
		reason := "scan_incomplete"
		doc.Outcome = obsdoc.Outcome{TaskStatus: domain.TaskFailed, Reason: &reason, ExitClass: obsdoc.ExitExecutionError, PartialParse: true}
		doc.Coverage.ProcessedPaths = nil
		doc.Parse.OK = false
	} else if t.Key == secretsTaskKey && w.mode != "" {
		doc.Observations = []obsdoc.Observation{}
		doc.Parse.OK = false
		if w.mode == "failed" {
			reason := "scan_incomplete"
			doc.Outcome = obsdoc.Outcome{TaskStatus: domain.TaskFailed, Reason: &reason, ExitClass: obsdoc.ExitExecutionError}
			doc.Coverage.ProcessedPaths = nil
		} else {
			reason := "tool_not_configured"
			doc.Outcome = obsdoc.Outcome{TaskStatus: domain.TaskUnsupported, Reason: &reason, ExitClass: obsdoc.ExitNotRun}
			doc.Executions, doc.Coverage.ProcessedPaths = []obsdoc.Execution{}, []string{}
		}
	}
	art, err := pack.WriteEnvelope(j, doc)
	if err != nil {
		panic(err)
	}
	return analysis.TaskResult{Status: domain.TaskSucceeded, Artifacts: []analysis.ArtifactFile{art}}
}

// TC-118 (docs/ANALYZERS.md): a file a secret analyzer reported reaches no model
// input: not as code context, not as an observation window of any tool and
// not as a verification expansion. The detection itself (fixed message,
// path, line) is interpreted; a structure metric never is.
func TestReviewWithholdsSecretFiles(t *testing.T) {
	value := "deploy-token-" + strings.Repeat("q7", 10) // not a Sensitive shape
	j := modulesJob(t, func(root string) {
		p := filepath.Join(root, "gateway.go")
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, root, "gateway.go", string(b)+"\nconst deployToken = \""+value+"\"\n")
	})
	script := validScript(t)
	script["interpret"] = func(int, opencode.Request) opencode.Reply {
		return asJSON(map[string]any{"hypotheses": []any{}, "limits": []any{}})
	}
	f := &scriptedCaller{script: script}
	_, res := runRole(t, j, screenStub{}, f, "1.27.4")
	if slices.Contains(readRecord(t, j, "investigate").Limitations, limNotSecretScreened) {
		t.Fatal("screened inputs marked unscreened")
	}
	if res[secretsTaskKey].Status != domain.TaskSucceeded || res["lizard"].Status != domain.TaskSucceeded {
		t.Fatalf("static tasks %+v %+v", res[secretsTaskKey], res["lizard"])
	}
	if len(f.requests) == 0 {
		t.Fatal("no model request")
	}
	var in interpretInput
	for _, q := range f.requests {
		if strings.Contains(string(q.Input), value) || strings.Contains(q.Instructions, value) {
			t.Fatalf("%s request holds the planted value", q.Role)
		}
		if q.Role == "interpret" {
			in = decodeAs[interpretInput](t, q)
		}
	}
	var rules []string
	for _, o := range in.Observations {
		rules = append(rules, o.TaskKey+"/"+o.RuleID)
		if o.Path == "gateway.go" && len(o.EvidenceIDs) != 0 {
			t.Fatalf("window on a withheld file: %+v", o)
		}
		// A tool message on a withheld file may quote the value.
		if o.Path == "gateway.go" && o.Message != "(omitted by the platform)" {
			t.Fatalf("message of a withheld file reached the model: %+v", o)
		}
	}
	slices.Sort(rules)
	if !slices.Equal(rules, []string{"go-vet/unusedresult", secretsTaskKey + "/aws-access-token"}) {
		t.Fatalf("interpret observations %v", rules)
	}
	for _, role := range []string{"investigate", "interpret"} {
		rec := readRecord(t, j, role)
		if !slices.Contains(rec.Limitations, limSecretWithheld) {
			t.Fatalf("%s limitations %v", role, rec.Limitations)
		}
		for _, e := range rec.Evidence {
			if e.Path == "gateway.go" {
				t.Fatalf("%s evidence on a withheld file", role)
			}
		}
	}
}

// plantedJob is the modules fixture with a value the Sensitive pattern does not
// recognize appended to gateway.go (inside the first 50 lines).
func plantedJob(t *testing.T) (analysis.Job, string) {
	value := "deploy-token-" + strings.Repeat("z9", 10)
	j := modulesJob(t, func(root string) {
		b, err := os.ReadFile(filepath.Join(root, "gateway.go"))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, root, "gateway.go", string(b)+"\nconst deployToken = \""+value+"\"\n")
	})
	return j, value
}

// Without a usable screen (screen.go) the review runs on the read filters
// alone: not run (the stand-in's not_run envelope) and ran but unusable (a
// failed scan, or no envelope at all, also what a role would see if it ever
// ran before the secrets task) are one case. The original roles run, the file
// reaches the model, every record says model_input_not_secret_screened and
// no model input carries that code.
func TestReviewSecretScreenCases(t *testing.T) {
	for _, mode := range []string{"not_run", "failed", "missing"} {
		t.Run(mode, func(t *testing.T) {
			j, value := plantedJob(t)
			script := validScript(t)
			script["interpret"] = func(int, opencode.Request) opencode.Reply {
				return asJSON(map[string]any{"hypotheses": []any{}, "limits": []any{}})
			}
			f := &scriptedCaller{script: script}
			plan, res := runRole(t, j, screenStub{mode: mode}, f, "1.27.4")
			requireUnusedContract(t, res, f)
			for _, p := range plan {
				if (res[p.Key].Reason == domain.ReasonNoReviewScope && !p.Required) || leadsNotRun(p.Key, res[p.Key]) {
					continue
				}
				if strings.HasPrefix(p.Key, "review.") && res[p.Key].Status == domain.TaskSkippedPolicy {
					t.Fatalf("%s skipped: %+v", p.Key, res[p.Key])
				}
			}
			sent := false
			for _, q := range f.requests {
				sent = sent || strings.Contains(string(q.Input), value)
				if strings.Contains(string(q.Input), limNotSecretScreened) {
					t.Fatalf("the limitation changed a model input: %s %s", q.Role, q.Input)
				}
			}
			if !sent {
				t.Fatal("unscreened inputs should carry the file (the limitation is the signal)")
			}
			for _, role := range []string{"environment", "documents", "investigate", "interpret", "verify"} {
				if !slices.Contains(readRecord(t, j, role).Limitations, limNotSecretScreened) {
					t.Fatalf("%s record lacks %s", role, limNotSecretScreened)
				}
			}
		})
	}
}

// A secrets scan that failed after reporting a detection (partial parse) is
// no screen, but what it reported is not thrown away: the flagged file
// reaches no model input, the other files are sent, and the
// records carry model_input_not_secret_screened (and secret_files_withheld)
// (TC-190).
func TestPartialSecretScanStillWithholdsFlaggedFiles(t *testing.T) {
	j, value := plantedJob(t)
	script := validScript(t)
	script["interpret"] = func(int, opencode.Request) opencode.Reply {
		return asJSON(map[string]any{"hypotheses": []any{}, "limits": []any{}})
	}
	f := &scriptedCaller{script: script}
	// The scripted investigate answer cites the withheld file, so that role
	// fails on its own output (and verify follows); every role was asked.
	runRole(t, j, screenStub{mode: "partial"}, f, "1.27.4")
	for _, role := range []string{"environment", "documents", "investigate", "interpret"} {
		if f.calls(role) == 0 {
			t.Fatalf("%s was not asked after a partial scan", role)
		}
	}
	other := false
	for _, q := range f.requests {
		if strings.Contains(string(q.Input), value) {
			t.Fatalf("%s request holds the flagged file's value", q.Role)
		}
		other = other || strings.Contains(string(q.Input), "svc/b/charge.go")
	}
	if !other {
		t.Fatal("the files the scan did not flag were not sent")
	}
	for _, role := range []string{"investigate", "interpret"} {
		rec := readRecord(t, j, role)
		if !slices.Contains(rec.Limitations, limNotSecretScreened) || !slices.Contains(rec.Limitations, limSecretWithheld) {
			t.Fatalf("%s limitations %v", role, rec.Limitations)
		}
		for _, e := range rec.Evidence {
			if e.Path == "gateway.go" {
				t.Fatalf("%s evidence on the flagged file", role)
			}
		}
	}
}

// TC-830: a completed secrets scan that proves its reading (A117) and does
// not list gateway.go as read withholds it from every model input like a
// detected file, though it reported nothing there: the planted value is in
// no request and the records say files_not_secret_scanned_withheld (the
// screen was applied, not unscreened). The same scan listing the file
// sends it.
func TestFilesTheSecretsScanDidNotReadAreWithheld(t *testing.T) {
	for _, mode := range []string{"proven", "proven-all"} {
		t.Run(mode, func(t *testing.T) {
			j, value := plantedJob(t)
			script := validScript(t)
			script["interpret"] = func(int, opencode.Request) opencode.Reply {
				return asJSON(map[string]any{"hypotheses": []any{}, "limits": []any{}})
			}
			f := &scriptedCaller{script: script}
			runRole(t, j, screenStub{mode: mode}, f, "1.27.4")
			sent := false
			for _, q := range f.requests {
				sent = sent || strings.Contains(string(q.Input), value) || strings.Contains(q.Instructions, value)
			}
			if sent != (mode == "proven-all") {
				t.Fatalf("value sent %v", sent)
			}
			rec := readRecord(t, j, "investigate")
			if slices.Contains(rec.Limitations, limNotSecretScanned) != (mode == "proven") || slices.Contains(rec.Limitations, limNotSecretScreened) {
				t.Fatalf("investigate limitations %v", rec.Limitations)
			}
			for _, e := range rec.Evidence {
				if e.Path == "gateway.go" && mode == "proven" {
					t.Fatal("evidence on a file the scan did not read")
				}
			}
		})
	}
}

// TC-839: the read check's screening limitations (large files read in
// pieces, flagged allowlist files and the like) are facts about the
// screen, not tool diagnostics: with no file newly withheld the model
// requests are byte for byte those of an envelope without them.
func TestScreeningLimitationsStayOutOfRequests(t *testing.T) {
	requests := func(mode string) []string {
		j, _ := plantedJob(t)
		j.Snapshot.Digest, j.RunID, j.AttemptID = exampleSnapshot, exampleRun, exampleAttempt
		script := validScript(t)
		script["interpret"] = func(int, opencode.Request) opencode.Reply {
			return asJSON(map[string]any{"hypotheses": []any{}, "limits": []any{}})
		}
		f := &scriptedCaller{script: script}
		runRole(t, j, screenStub{mode: mode}, f, "1.27.4")
		var out []string
		for _, q := range f.requests {
			out = append(out, q.Instructions+"\x00"+string(q.Input))
		}
		return out
	}
	plain, screening := requests("proven-all"), requests("proven-all-screening")
	if len(plain) == 0 || !slices.Equal(plain, screening) {
		for i := range min(len(plain), len(screening)) {
			if a, b := plain[i], screening[i]; a != b {
				k := 0
				for k < min(len(a), len(b)) && a[k] == b[k] {
					k++
				}
				t.Logf("request %d differs at %d: %q / %q", i, k, a[max(0, k-80):min(len(a), k+120)], b[max(0, k-80):min(len(b), k+120)])
			}
		}
		t.Fatalf("requests differ: %d and %d", len(plain), len(screening))
	}
	for _, q := range screening {
		for _, l := range obsdoc.ScreeningLimitations {
			if strings.Contains(q, l) {
				t.Fatalf("a request carries %s", l)
			}
		}
	}
}
