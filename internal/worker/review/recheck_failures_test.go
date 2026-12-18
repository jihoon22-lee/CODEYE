package review

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// TC-1555: a run's failure decides what follows. An answer of a session that
// never read, searched or listed is a failed run (not retried, run 2 still
// runs); an answers step the tool budget cut keeps its conclusion and says
// so; a run that ends on the tool budget is not tried again; a run 1 that
// fails for a cause that would repeat (the session could not be opened, an
// authentication failure) is kept and run 2 is not started.
func TestRecheckRunFailures(t *testing.T) {
	noReads := concludes("1. 읽지 않고 답한다")
	budgetAnswers := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		return opencode.Reply{Reason: opencode.ReasonExplorationBudget}
	}
	refusedRead := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "missing.go", "start_line": 1, "end_line": 5})
		return answered("1. 읽었다 — missing.go:1")
	}
	budget := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: opencode.ReasonExplorationBudget}
	}
	auth := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_auth_failed", Provider: &opencode.ProviderFailure{Status: 401, Error: "provider.auth"}}
	}
	runOf := func(conclusion string) [][]sessionStep {
		return [][]sessionStep{{askQuestions}, {readsGateway, concludes(conclusion)}}
	}
	cat := func(parts ...[][]sessionStep) [][]sessionStep { return slices.Concat(parts...) }
	for _, tc := range []struct {
		name     string
		rest     [][]sessionStep
		failOpen int
		outcome  string
		check    func(t *testing.T, rec record.Record)
	}{
		{name: "no tool use", rest: cat([][]sessionStep{{askQuestions}, {noReads, concludes(stands)}}, runOf(stands)), outcome: record.RecheckNotRechecked,
			check: func(t *testing.T, rec record.Record) {
				one := rec.Recheck.Runs[0]
				if len(rec.Recheck.Runs) != 2 || one.Outcome != record.RunFailed || one.Failure != record.RecheckNoToolUse || one.Answered != "" || one.Retried ||
					rec.Recheck.Runs[1].Outcome != record.RunStands {
					t.Fatalf("%+v", rec.Recheck.Runs)
				}
			}},
		{name: "refused read only", rest: cat([][]sessionStep{{askQuestions}, {refusedRead, concludes(stands)}}, runOf(stands)), outcome: record.RecheckNotRechecked,
			check: func(t *testing.T, rec record.Record) {
				one := rec.Recheck.Runs[0]
				if one.Outcome != record.RunFailed || one.Failure != record.RecheckNoToolUse || one.CodeLinesServed != 0 || one.Tools.Reads != 1 || one.Tools.Refused != 1 {
					t.Fatalf("%+v", one)
				}
			}},
		{name: "answers budget cut", rest: cat([][]sessionStep{{askQuestions}, {budgetAnswers, concludes(stands)}}, runOf(stands)), outcome: record.RecheckSupported,
			check: func(t *testing.T, rec record.Record) {
				one := rec.Recheck.Runs[0]
				if !one.AnswersCut || !one.AnswersBudgetCut || one.Outcome != record.RunStands || !slices.Contains(rec.Limitations, record.LimRecheckAnswersBudgetCut) {
					t.Fatalf("%+v %v", one, rec.Limitations)
				}
			}},
		{name: "budget end not retried", rest: cat([][]sessionStep{{askQuestions}, {readsGateway, budget, budget}}, runOf(stands)), outcome: record.RecheckNotRechecked,
			check: func(t *testing.T, rec record.Record) {
				one := rec.Recheck.Runs[0]
				if len(rec.Recheck.Runs) != 2 || one.Failure != opencode.ReasonExplorationBudget || one.Retried || slices.Contains(rec.Limitations, record.LimRecheckRunRetried) {
					t.Fatalf("%+v", rec.Recheck.Runs)
				}
			}},
		{name: "session not opened", rest: runOf(stands), failOpen: 1, outcome: record.RecheckNotRechecked,
			check: func(t *testing.T, rec record.Record) {
				if len(rec.Recheck.Runs) != 1 || rec.Recheck.Runs[0].Failure != "review_input_unavailable" || len(rec.Calls) != 0 {
					t.Fatalf("%+v %+v", rec.Recheck.Runs, rec.Calls)
				}
			}},
		{name: "authentication", rest: cat([][]sessionStep{{auth}}, runOf(stands)), outcome: record.RecheckNotRechecked,
			check: func(t *testing.T, rec record.Record) {
				if len(rec.Recheck.Runs) != 1 || rec.Recheck.Runs[0].Failure != "model_auth_failed" || rec.Recheck.Runs[0].Retried {
					t.Fatalf("%+v", rec.Recheck.Runs)
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")}, tc.rest)
			if tc.failOpen > 0 {
				c.mu.Lock()
				c.failOpen = map[int]bool{tc.failOpen: true}
				c.mu.Unlock()
			}
			r := run("r001")
			rec := readRecheck(t, j, "r001")
			if rec.Recheck.Outcome != tc.outcome || (tc.outcome == record.RecheckNotRechecked) != (r.Status == domain.TaskFailed) {
				t.Fatalf("%+v %+v", r, rec.Recheck)
			}
			tc.check(t, rec)
		})
	}
}

// TC-1557: the record refuses an answered run whose session never read,
// searched or listed, a budget cut without its cut answers or its
// limitation, and an answered run without calls; a failed run may have none.
func TestRecheckRecordToolUseRules(t *testing.T) {
	_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}, {askQuestions}, {readsGateway, concludes(undetermined)}})
	run("r001")
	good := readRecheck(t, j, "r001")
	want := expectStage(j, record.StageRecheck)
	if err := record.Validate(good, want); err != nil {
		t.Fatal(err)
	}
	clone := func() record.Record {
		b, _ := json.Marshal(good)
		var r record.Record
		_ = json.Unmarshal(b, &r)
		return r
	}
	for name, change := range map[string]func(*record.Record){
		"answered without reads": func(r *record.Record) {
			tl := &r.Recheck.Runs[1].Tools
			tl.Calls, tl.Reads, tl.Searches, tl.Lists, tl.Served, tl.FilesRead, tl.Bytes = 0, 0, 0, 0, 0, 0, 0
		},
		"budget cut without cut answers": func(r *record.Record) {
			r.Recheck.Runs[0].AnswersBudgetCut = true
			r.Limitations = append(r.Limitations, record.LimRecheckAnswersBudgetCut)
		},
		"budget cut without limitation": func(r *record.Record) {
			r.Recheck.Runs[0].AnswersCut, r.Recheck.Runs[0].AnswersBudgetCut = true, true
		},
		"limitation without budget cut": func(r *record.Record) { r.Limitations = append(r.Limitations, record.LimRecheckAnswersBudgetCut) },
		"answered without code served":  func(r *record.Record) { r.Recheck.Runs[1].CodeLinesServed = 0 },
		"lines served without a served call": func(r *record.Record) {
			r.Recheck.Runs[0].Tools.Served, r.Recheck.Runs[0].Tools.Refused = 0, r.Recheck.Runs[0].Tools.Calls
		},
		"answered run without calls": func(r *record.Record) {
			r.Calls = slices.DeleteFunc(r.Calls, func(c record.Call) bool { return c.Run == 2 })
		},
	} {
		r := clone()
		change(&r)
		if err := record.Validate(r, want); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TC-1556: a slot whose attempt was cancelled while it read its inputs ends
// cancelled, not failed.
func TestRecheckCancelledWhileReading(t *testing.T) {
	// Without an eligible document the layout reads the Java API files,
	// which stops on the cancelled context.
	j := modulesJob(t, func(root string) {
		for _, p := range []string{"README.md", "AGENTS.md", "docs/design.md", "svc/b/README.md"} {
			_ = os.Remove(filepath.Join(root, p))
		}
		dir := filepath.Join(root, "src", "main", "java", "api")
		_ = os.MkdirAll(dir, 0o700)
		_ = os.WriteFile(filepath.Join(dir, "Client.java"), []byte("/** Sends. */\npublic class Client {}\n"), 0o600)
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: &sessionCaller{t: t, choice: directChoice}}
	for _, slot := range []string{"r001"} {
		s := &roleStage{h: h, ctx: ctx, j: j.ReviewView(), full: &j, task: record.TaskRecheckPrefix + slot, role: record.StageRecheck, screen: screenSecrets(t.Context(), h.Static, j)}
		if r := s.recheckTask(slot); r.Status != domain.TaskCancelled {
			t.Fatalf("%s: %+v", slot, r)
		}
	}
	s := &roleStage{h: h, ctx: ctx, j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.sessionTask("d01"); r.Status != domain.TaskCancelled {
		t.Fatalf("session: %+v", r)
	}
}

// TC-1551: a recheck slot takes the number of sessions from the schedule's
// plan and does not read the snapshot again; the direct path that found
// nothing to read says so on the excerpt path's records.
func TestRecheckSessionsFromSchedule(t *testing.T) {
	plan := []string{"go-vet", "review.session.d01", "review.session.d02", "review.recheck.r001"}
	ctx := WithSchedule(t.Context(), NewSchedule(plan))
	if n, ok := plannedSessions(ctx); !ok || n != 2 {
		t.Fatalf("%d %v", n, ok)
	}
	if _, ok := plannedSessions(t.Context()); ok {
		t.Fatal("sessions without a schedule")
	}
}

// TC-1551: the direct path chosen on a snapshot with nothing a session can
// read plans the excerpt path's roles, and their records say why.
func TestDirectPathWithoutSessionSaysSo(t *testing.T) {
	j := modulesJob(t, nil)
	j.Scope = domain.Scope{Kind: "paths", Paths: []string{"go.mod"}}
	c := &pathScripted{scriptedCaller: scriptedCaller{script: validScript(t)}, choice: directChoice}
	plan, _ := runRole(t, j, vetStub{obs: gatewayObservation}, c, "1.27.4")
	if slices.ContainsFunc(plan, func(p analysis.TaskSpec) bool { _, ok := record.SessionTask(p.Key); return ok }) {
		t.Fatal("a session was planned")
	}
	entries, _ := os.ReadDir(j.Scratch)
	said := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "review.") || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(j.Scratch, e.Name()))
		var r record.Record
		if json.Unmarshal(b, &r) == nil && slices.Contains(r.Limitations, reasonPathNoSession) {
			said++
		}
	}
	if said == 0 {
		t.Fatal("no record says the direct path planned no session")
	}
}

// TC-1556: a run the tool budget cut, then a cancelled attempt: the record
// still names the cut and is written.
func TestRecheckBudgetCutThenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	budgetAnswers := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		return opencode.Reply{Reason: opencode.ReasonExplorationBudget}
	}
	cancelling := func(func(string, any) string, opencode.Message) opencode.Reply {
		cancel()
		return answered(stands)
	}
	c, j, _ := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {budgetAnswers, cancelling}})
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: ctx, j: j.ReviewView(), full: &j, task: "review.recheck.r001", role: record.StageRecheck, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.recheckTask("r001"); r.Status != domain.TaskCancelled || len(r.Artifacts) != 1 {
		t.Fatalf("%+v", r)
	}
	rec := readRecheck(t, j, "r001")
	if rec.Recheck.Outcome != record.RecheckCancelled || !rec.Recheck.Runs[0].AnswersBudgetCut || !slices.Contains(rec.Limitations, record.LimRecheckAnswersBudgetCut) {
		t.Fatalf("%+v %v", rec.Recheck, rec.Limitations)
	}
}
