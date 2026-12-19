package review

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// staticChoice is the direct path with the static recheck on (the default).
var staticChoice = opencode.PathChoice{Setting: opencode.ReviewPathDirect, Path: opencode.ReviewPathDirect, Reason: opencode.ReasonPathConfigured, RecheckStatic: true}

// vetRows are n synthetic go vet observations on gateway.go, one row each
// (another line or message), alternating two rules.
func vetRows(n int) func(j analysis.Job) []govet.Observation {
	return func(j analysis.Job) []govet.Observation {
		base := gatewayObservation(j)[0]
		var out []govet.Observation
		for i := range n {
			o := base
			loc := *base.Location
			loc.StartLine, loc.EndLine = 1+i%16, 1+i%16
			o.Location = &loc
			o.ID = fmt.Sprintf("obs_%020d", i+1)
			o.RawMessage = fmt.Sprintf("synthetic diagnostic %d", i+1)
			if i%2 == 1 {
				o.RuleID = "printf"
			}
			out = append(out, o)
		}
		return out
	}
}

// staticSetup writes the go vet task's document of obs and returns the
// stage to run static slots with, on a caller whose sessions follow script.
func staticSetup(t *testing.T, obs func(analysis.Job) []govet.Observation, choice opencode.PathChoice, script [][]sessionStep) (*sessionCaller, analysis.Job, func(ctx context.Context, slot string) analysis.TaskResult) {
	t.Helper()
	j := modulesJob(t, nil)
	c := &sessionCaller{t: t, choice: choice, script: script}
	h := Handler{Static: vetStub{obs: obs}, Caller: c}
	if r := h.Static.Run(t.Context(), j, analysis.TaskSpec{Key: "go-vet"}, nil); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	run := func(ctx context.Context, slot string) analysis.TaskResult {
		s := &roleStage{h: h, ctx: ctx, j: j.ReviewView(), full: &j, task: record.TaskRecheckPrefix + slot, role: record.StageRecheck, screen: screenSecrets(t.Context(), h.Static, j)}
		return s.recheckTask(slot)
	}
	return c, j, run
}

// TC-1567: the static slots follow the candidate slots in the direct plan
// and take the rows the report shows first by severity, plan order and
// observation ID; past the 30 slots the rows are not rechecked and every
// record says so.
func TestStaticRecheckSelection(t *testing.T) {
	j := modulesJob(t, nil)
	plan, _ := planOnly(t, j, &sessionCaller{t: t, choice: staticChoice})
	var slots []string
	for _, k := range plan {
		if slot, ok := record.RecheckTask(k); ok {
			slots = append(slots, slot)
		}
	}
	if len(slots) != 2*record.MaxRecheckSlots || slots[30] != "o001" || slots[59] != "o030" || !slices.IsSorted(slots[:30]) {
		t.Fatalf("slots %v", slots)
	}
	sch := NewSchedule(plan)
	for u, unit := range sch.units {
		if (u >= 3) != unit.barrier || (u >= 3 && unit.after != 3) {
			t.Fatalf("unit %d %+v", u, unit)
		}
	}

	c, j, run := staticSetup(t, vetRows(32), staticChoice, nil)
	c.auto = func(m opencode.Message) sessionStep {
		switch {
		case m.Tools == nil:
			return askQuestions
		case strings.HasPrefix(m.Text, "이 저장소의 코드에 대한 질문들이야"):
			return readsGateway
		}
		return concludes(stands)
	}
	s := &roleStage{h: Handler{Static: vetStub{obs: vetRows(32)}, Caller: c}, ctx: t.Context(), j: j.ReviewView(), full: &j}
	items, ups, withheld, err := s.staticRecheckItems()
	if err != nil || len(items) != 32 || withheld != 0 || len(ups) != 1 || ups[0].State != record.UpstreamAccepted {
		t.Fatalf("%d items %+v %v", len(items), ups, err)
	}
	for i := 1; i < len(items); i++ {
		a, b := items[i-1], items[i]
		if rankOf(a.severity) > rankOf(b.severity) || rankOf(a.severity) == rankOf(b.severity) && a.order > b.order {
			t.Fatalf("order at %d: %+v %+v", i, a, b)
		}
	}
	if r := run(t.Context(), "o001"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	rec := readRecheck(t, j, "o001")
	k := rec.Recheck
	if k.Target.Kind != record.RecheckTargetObservation || k.Target.ObservationID != items[0].id || k.Target.Task != "go-vet" || k.Candidates != 32 ||
		!slices.Contains(rec.Limitations, record.LimRecheckOverLimit) || k.Outcome != record.RecheckSupported {
		t.Fatalf("%+v %v", k, rec.Limitations)
	}
	// The static texts carry the tool's rule, message and place.
	c.mu.Lock()
	texts := slices.Clone(c.texts)
	c.mu.Unlock()
	if !slices.ContainsFunc(texts, func(s string) bool {
		return strings.Contains(s, items[0].rule) && strings.Contains(s, "synthetic diagnostic") && strings.Contains(s, "gateway.go")
	}) {
		t.Fatal("no static question text")
	}
}

// TC-1568: a static row's two runs: both stand is supported (the row
// stays), a refutation with a valid citation ends after run 1 (moved to
// reference), stands and undetermined is inconclusive (moved), stands and a
// failed run is not rechecked (the row stays).
func TestStaticRecheckBothRuns(t *testing.T) {
	runOf := func(conclusion string) [][]sessionStep {
		return [][]sessionStep{{askQuestions}, {readsGateway, concludes(conclusion)}}
	}
	auth := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_auth_failed", Provider: &opencode.ProviderFailure{Status: 401, Error: "provider.auth"}}
	}
	for _, tc := range []struct {
		name    string
		script  [][]sessionStep
		outcome string
		runs    int
		status  domain.TaskStatus
	}{
		{"supported", slices.Concat(runOf(stands), runOf(stands)), record.RecheckSupported, 2, domain.TaskSucceeded},
		{"refuted", runOf(refutes), record.RecheckRefuted, 1, domain.TaskSucceeded},
		{"inconclusive", slices.Concat(runOf(stands), runOf(undetermined)), record.RecheckInconclusive, 2, domain.TaskSucceeded},
		{"undetermined then failed", slices.Concat(runOf(undetermined), [][]sessionStep{{auth}}), record.RecheckNotRechecked, 2, domain.TaskFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, j, run := staticSetup(t, gatewayObservation, staticChoice, tc.script)
			r := run(t.Context(), "o001")
			rec := readRecheck(t, j, "o001")
			if r.Status != tc.status || rec.Recheck.Outcome != tc.outcome || len(rec.Recheck.Runs) != tc.runs {
				t.Fatalf("%+v %+v", r, rec.Recheck)
			}
			if err := record.Validate(rec, expectStage(j, record.StageRecheck)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TC-1569: with the static recheck off no static slot is planned and a
// static slot refuses to run; without a row shown first the slots end as
// nothing to do; a cancelled attempt ends the slot cancelled.
func TestStaticRecheckSwitchEmptyAndCancelled(t *testing.T) {
	j := modulesJob(t, nil)
	plan, _ := planOnly(t, j, &sessionCaller{t: t, choice: directChoice})
	if slices.ContainsFunc(plan, func(k string) bool { slot, ok := record.RecheckTask(k); return ok && record.StaticSlot(slot) }) {
		t.Fatal("static slots planned with the recheck off")
	}
	if c := opencode.DirectReviewChoice(opencode.Config{ReviewPath: opencode.ReviewPathDirect}, "2.4.5"); !c.RecheckStatic {
		t.Fatal("the static recheck is not on by default")
	}
	if c := opencode.DirectReviewChoice(opencode.Config{ReviewPath: opencode.ReviewPathDirect, RecheckStaticOff: true}, "2.4.5"); c.RecheckStatic {
		t.Fatal("the static recheck stays on when turned off")
	}
	_, _, run := staticSetup(t, gatewayObservation, directChoice, nil)
	if r := run(t.Context(), "o001"); r.Status != domain.TaskFailed || r.Reason != reasonReviewPathChanged {
		t.Fatalf("off at run time: %+v", r)
	}

	_, _, run = staticSetup(t, nil, staticChoice, nil)
	for _, slot := range []string{"o001", "o030"} {
		if r := run(t.Context(), slot); r.Status != domain.TaskSkippedPolicy || r.Reason != domain.ReasonNoStaticRecheckRow || !domain.NothingToDo(r.Reason) {
			t.Fatalf("%s: %+v", slot, r)
		}
	}

	_, j3, run := staticSetup(t, gatewayObservation, staticChoice, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r := run(ctx, "o001"); r.Status != domain.TaskCancelled {
		t.Fatalf("cancelled: %+v", r)
	}
	if rec := readRecheck(t, j3, "o001"); rec.Recheck.Outcome != record.RecheckCancelled {
		t.Fatalf("%+v", rec.Recheck)
	}
}

// TC-1568: examples/review/recheck-static.json is the record a static
// recheck writes: run 1 stands after the tool budget cut its answers, run 2
// stands, so the row stays on the default list; CODEYE_UPDATE_EXAMPLES=1
// rewrites it.
func TestStaticRecheckRecordExample(t *testing.T) {
	j := modulesJob(t, nil)
	j.Snapshot.Digest, j.RunID, j.AttemptID = exampleSnapshot, "0195f3a0-0000-7000-8000-000000000f31", "0195f3a0-0000-7000-8000-000000000f32"
	budgetAnswers := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		return opencode.Reply{Reason: opencode.ReasonExplorationBudget}
	}
	c := &sessionCaller{t: t, choice: staticChoice, script: [][]sessionStep{{askQuestions}, {budgetAnswers, concludes(stands)}, {askQuestions}, {readsGateway, concludes(stands)}}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	if r := h.Static.Run(t.Context(), j, analysis.TaskSpec{Key: "go-vet"}, nil); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	// A fixed start of the recheck phase keeps the example's bytes.
	if err := os.WriteFile(filepath.Join(j.Scratch, recheckStartFile), []byte(time.Now().UTC().Format(time.RFC3339Nano)), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.recheck.o001", role: record.StageRecheck, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.recheckTask("o001"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	raw, err := os.ReadFile(filepath.Join(j.Scratch, "review.recheck.o001.json"))
	if err != nil {
		t.Fatal(err)
	}
	rec := readRecheck(t, j, "o001")
	if rec.Recheck.Outcome != record.RecheckSupported || !rec.Recheck.Runs[0].AnswersBudgetCut || !slices.Contains(rec.Limitations, record.LimRecheckAnswersBudgetCut) {
		t.Fatalf("%+v", rec.Recheck)
	}
	matchExample(t, raw, "recheck-static.json")
}
