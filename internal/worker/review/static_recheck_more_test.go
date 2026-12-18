package review

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// TC-1567: a row shown first whose file the secrets screen withholds from
// the model takes no slot: it is not rechecked and keeps its place, and the
// static records count it (withheld_rows).
func TestStaticRecheckSkipsWithheldRows(t *testing.T) {
	// Three rows on gateway.go (withheld below) and one on another file.
	obs := func(j analysis.Job) []govet.Observation {
		out := vetRows(3)(j)
		o := out[0]
		loc := *o.Location
		loc.Path, loc.StartLine, loc.EndLine = "svc/a/normalize.go", 1, 1
		for _, e := range j.Snapshot.Manifest.Entries {
			if e.Path == loc.Path {
				loc.BlobSHA256 = e.SHA256
			}
		}
		p := loc.Path
		o.Path, o.Location, o.ID, o.RawMessage = &p, &loc, "obs_00000000000000000099", "synthetic diagnostic elsewhere"
		return append(out, o)
	}
	j := modulesJob(t, nil)
	c := &sessionCaller{t: t, choice: staticChoice}
	c.auto = func(m opencode.Message) sessionStep {
		switch {
		case m.Tools == nil:
			return askQuestions
		case strings.HasPrefix(m.Text, "이 저장소의 코드에 대한 질문들이야"):
			return func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
				tool(explore.ToolRead, map[string]any{"path": "svc/a/normalize.go", "start_line": 1, "end_line": 5})
				return answered("1. 읽었다 — svc/a/normalize.go:1")
			}
		}
		return concludes("결론: stands\n근거:\n- svc/a/normalize.go:1 을 읽었다.")
	}
	h := Handler{Static: vetStub{obs: obs}, Caller: c}
	if r := h.Static.Run(t.Context(), j, analysis.TaskSpec{Key: "go-vet"}, nil); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	scr := screenSecrets(t.Context(), h.Static, j)
	scr.withheld["gateway.go"] = true
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.recheck.o001", role: record.StageRecheck, screen: scr}
	items, _, withheld, err := s.staticRecheckItems()
	if err != nil || withheld != 3 || len(items) != 1 || items[0].path != "svc/a/normalize.go" {
		t.Fatalf("%d withheld, items %+v %v", withheld, items, err)
	}
	if r := s.recheckTask("o001"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	k := readRecheck(t, j, "o001").Recheck
	if k.Candidates != 1 || k.WithheldRows != 3 || k.Target.ObservationID != items[0].id {
		t.Fatalf("%+v", k)
	}
	s2 := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.recheck.o002", role: record.StageRecheck, screen: scr}
	if r := s2.recheckTask("o002"); r.Status != domain.TaskSkippedPolicy || r.Reason != domain.ReasonNoStaticRecheckRow {
		t.Fatalf("%+v", r)
	}
	// The count belongs to static slots only.
	rec := readRecheck(t, j, "o001")
	rec.Recheck.WithheldRows = -1
	if record.Validate(rec, expectStage(j, record.StageRecheck)) == nil {
		t.Fatal("negative withheld rows accepted")
	}
}

// TC-1555: run 1 answers and run 2 cannot open its question session: both
// runs stay in the record (run 2 without calls) and the candidate is not
// rechecked.
func TestRecheckSecondRunNotOpened(t *testing.T) {
	c, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}, {askQuestions}})
	c.mu.Lock()
	c.failOpen = map[int]bool{3: true}
	c.mu.Unlock()
	if r := run("r001"); r.Status != domain.TaskFailed {
		t.Fatalf("%+v", r)
	}
	rec := readRecheck(t, j, "r001")
	k := rec.Recheck
	if k.Outcome != record.RecheckNotRechecked || len(k.Runs) != 2 || k.Runs[0].Outcome != record.RunStands || k.Runs[1].Failure != "review_input_unavailable" ||
		slices.ContainsFunc(rec.Calls, func(c record.Call) bool { return c.Run == 2 }) {
		t.Fatalf("%+v %+v", k, rec.Calls)
	}
}

// TC-1568: a tool message with braces fills the static texts as it is; no
// placeholder inside it is replaced.
func TestStaticRecheckMessageWithBraces(t *testing.T) {
	msg := "struct{} {format} {x} {rule}"
	texts, err := recheckMessages(reviewpack.ListRecheckStatic, recheckItem{tool: "go.vet", rule: "copylocks", message: msg, path: "gateway.go", line: 3})
	if err != nil || !strings.Contains(texts.questions, msg) || !strings.Contains(texts.compare, msg) {
		t.Fatalf("%v\n%s", err, texts.questions)
	}
}

// TC-1557: with the static recheck on (the default), a direct run's static
// records (one supported, one not rechecked, the rest nothing to do) pass
// today's builder with no rejected artifact.
func TestDirectRunReportWithStaticRecheck(t *testing.T) {
	j := modulesJob(t, nil)
	j.RunID, j.AttemptID = "0195f3a0-0000-7000-8000-000000000f41", "0195f3a0-0000-7000-8000-000000000f42"
	pinExampleSnapshot(t, &j)
	done := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return answered("끝")
	}
	failed := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_auth_failed", Provider: &opencode.ProviderFailure{Status: 401}}
	}
	stand := [][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}}
	script := slices.Concat([][]sessionStep{{done}, {failed}, {done}}, stand, stand, stand, stand, stand, [][]sessionStep{{failed}})
	c := &sessionCaller{t: t, choice: staticChoice, script: script}
	h, err := discovery.Wrap(Handler{Static: vetStub{obs: vetRows(2)}, Caller: c}, discovery.Config{Observer: exampleObserver{t: t}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := h.Plan(t.Context(), j)
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]analysis.TaskResult{}
	for _, task := range plan {
		results[task.Key] = h.Run(t.Context(), j, task, nil)
	}
	o1, o2, o3 := results["review.recheck.o001"], results["review.recheck.o002"], results["review.recheck.o003"]
	if o1.Status != domain.TaskSucceeded || o2.Status != domain.TaskFailed || o3.Reason != domain.ReasonNoStaticRecheckRow {
		t.Fatalf("o001 %+v o002 %+v o003 %+v", o1, o2, o3)
	}
	r, err := report.Build(exampleInput(t, j, h, plan, results, &exampleIDs{n: 0xf40}), report.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	for _, lim := range r.Limitations {
		if strings.HasPrefix(lim, "artifact_rejected:review") || strings.HasPrefix(lim, "unrecognized_artifact") {
			t.Fatalf("limitation %s", lim)
		}
	}
}

// TC-1567: a row on a path the read tool refuses for its shape (it looks
// like a credential) takes no slot either and counts in withheld_rows.
func TestStaticRecheckSkipsRefusedPaths(t *testing.T) {
	name := "sk-" + "abcdefghijklmnopqrstu.go"
	j := modulesJob(t, func(root string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte("package gateway\n\nfunc unused() {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	obs := func(j analysis.Job) []govet.Observation {
		out := gatewayObservation(j)
		o := out[0]
		loc := *o.Location
		loc.Path, loc.StartLine, loc.EndLine = name, 3, 3
		for _, e := range j.Snapshot.Manifest.Entries {
			if e.Path == name {
				loc.BlobSHA256 = e.SHA256
			}
		}
		p := name
		o.Path, o.Location, o.ID, o.RawMessage = &p, &loc, "obs_00000000000000000098", "synthetic diagnostic on a credential-shaped path"
		return append(out, o)
	}
	h := Handler{Static: vetStub{obs: obs}, Caller: &sessionCaller{t: t, choice: staticChoice}}
	if r := h.Static.Run(t.Context(), j, analysis.TaskSpec{Key: "go-vet"}, nil); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.recheck.o001", role: record.StageRecheck, screen: screenSecrets(t.Context(), h.Static, j)}
	items, _, withheld, err := s.staticRecheckItems()
	if err != nil || withheld != 1 || len(items) != 1 || items[0].path != "gateway.go" {
		t.Fatalf("%d withheld, items %+v %v", withheld, items, err)
	}
}
