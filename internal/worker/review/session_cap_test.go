package review

import (
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// capReply is a message the provider stopped at the output cap its role
// declared, with no answer text.
func capReply() opencode.Reply {
	return opencode.Reply{Reason: opencode.ReasonStepOutputCap, OutputCapReached: true, OutputCap: 2000, StepDone: true,
		Usage: &opencode.Usage{Input: 50, Output: 2000}, Cleanup: executor.CleanupConfirmed}
}

func capped(func(string, any) string, opencode.Message) opencode.Reply { return capReply() }

// capRecheckSetup is recheckSetup on a job whose controller reads cap stops
// (analysis.Job.SessionCapStops) or not.
func capRecheckSetup(t *testing.T, reads bool, rest [][]sessionStep) (analysis.Job, func(slot string) analysis.TaskResult) {
	t.Helper()
	j := modulesJob(t, nil)
	j.SessionCapStops = reads
	c := &sessionCaller{t: t, choice: directChoice, script: append([][]sessionStep{oneSession("Forward retries once too often", "medium")}, rest...)}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: record.TaskSessionPrefix + "d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
		t.Fatalf("session: %s %s", r.Status, r.Reason)
	}
	return j, func(slot string) analysis.TaskResult {
		s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: record.TaskRecheckPrefix + slot, role: record.StageRecheck, screen: screenSecrets(t.Context(), h.Static, j)}
		return s.recheckTask(slot)
	}
}

// TC-1614: in a recheck a run whose message the provider stopped at its
// output cap is tried again, up to three tries of that run: a cap stop of
// the question call, the answers or the comparison fails the try, and the
// next try starts at the question call. Other transient failures keep their
// single retry. Each capped call is recorded with model_step_output_cap and
// the cap it declared, the record names the cap (model_output_cap_reached),
// and a slot whose capped try was followed by an answered one succeeds.
func TestRecheckRetriesCapStops(t *testing.T) {
	cut := func(func(string, any) string, opencode.Message) opencode.Reply { return stepCutReply() }
	readsThenCap := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		return capReply()
	}
	runOf := func(conclusion string) [][]sessionStep {
		return [][]sessionStep{{askQuestions}, {readsGateway, concludes(conclusion)}}
	}
	for _, tc := range []struct {
		name    string
		rest    [][]sessionStep
		outcome string
		tries   int
		failure string
	}{
		{"question capped once", slices.Concat([][]sessionStep{{capped}}, runOf(stands), runOf(stands)), record.RecheckSupported, 2, ""},
		{"capped twice, answered on the third try", slices.Concat([][]sessionStep{{capped}, {capped}}, runOf(stands), runOf(stands)), record.RecheckSupported, 3, ""},
		{"answers and comparison capped", slices.Concat([][]sessionStep{{askQuestions}, {readsThenCap}, {askQuestions}, {readsGateway, capped}}, runOf(stands), runOf(stands)),
			record.RecheckSupported, 3, ""},
		{"capped three times", slices.Concat([][]sessionStep{{capped}, {capped}, {capped}}, runOf(stands)), record.RecheckNotRechecked, 3, opencode.ReasonStepOutputCap},
		{"step cut, then capped", slices.Concat([][]sessionStep{{cut}, {capped}}, runOf(stands), runOf(stands)), record.RecheckSupported, 3, ""},
		{"capped, then step cut", slices.Concat([][]sessionStep{{capped}, {cut}}, runOf(stands)), record.RecheckNotRechecked, 2, opencode.ReasonStepTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j, run := capRecheckSetup(t, true, tc.rest)
			r := run("r001")
			rec := readRecheck(t, j, "r001")
			if rec.Recheck.Outcome != tc.outcome || (tc.outcome == record.RecheckSupported) != (r.Status == domain.TaskSucceeded) {
				t.Fatalf("%+v %+v", r, rec.Recheck)
			}
			one := rec.Recheck.Runs[0]
			tries := 0
			for _, c := range rec.Calls {
				if c.Run == 1 && c.SessionStep == record.StepQuestions {
					tries++
				}
			}
			if tries != tc.tries || !one.Retried || one.Failure != tc.failure || !slices.Contains(rec.Limitations, record.LimRecheckRunRetried) {
				t.Fatalf("tries %d run %+v limitations %v", tries, one, rec.Limitations)
			}
			for _, c := range rec.Calls {
				if c.Outcome == opencode.ReasonStepOutputCap && (c.OutputCap != 2000 || c.Usage == nil || c.Usage.Output != 2000) {
					t.Fatalf("capped call %+v", c)
				}
				if c.Outcome != opencode.ReasonStepOutputCap && c.OutputCap != 0 {
					t.Fatalf("cap on another call %+v", c)
				}
			}
			if !slices.Contains(rec.Limitations, opencode.LimOutputCapReached) {
				t.Fatalf("limitations %v", rec.Limitations)
			}
			// A cap stop is no step cut.
			if slices.Contains(rec.Limitations, record.LimRecheckStepCut) != slices.ContainsFunc(rec.Calls, func(c record.Call) bool { return c.Outcome == opencode.ReasonStepTimeout }) {
				t.Fatalf("step cut limitation %v", rec.Limitations)
			}
		})
	}
}

// TC-1615: in a direct review session a first message the provider stopped
// at its output cap is handled as a step cut: sent again in a new OpenCode
// session within the restart bound with the tool state continued, then the
// follow-up; the outcome rules are unchanged (what was submitted stays). The
// record has no session_step_cut for it, and each capped call carries its
// cap.
func TestSessionRestartsAfterCapStop(t *testing.T) {
	readsThenCap := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return capReply()
	}
	done := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 21, "end_line": 30})
		return answered("끝")
	}
	followup := func(func(string, any) string, opencode.Message) opencode.Reply {
		return answered("남은 것은 없다")
	}
	for _, tc := range []struct {
		name     string
		script   [][]sessionStep
		outcome  string
		steps    []string
		restarts int
	}{
		{"capped, then answered", [][]sessionStep{{readsThenCap}, {done}}, record.SessionCompleted, []string{record.StepFirst, record.StepRestart}, 1},
		{"capped three times, then the follow-up", [][]sessionStep{{readsThenCap}, {capped}, {capped, followup}}, record.SessionTimeLimit,
			[]string{record.StepFirst, record.StepRestart, record.StepRestart, record.StepFollowup}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := modulesJob(t, nil)
			j.SessionCapStops = true
			c := &sessionCaller{t: t, choice: directChoice, script: tc.script}
			h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
			s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
			if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
				t.Fatalf("%s %s", r.Status, r.Reason)
			}
			rec := readSession(t, j, "d01")
			var steps []string
			for _, call := range rec.Calls {
				steps = append(steps, call.SessionStep)
				if (call.Outcome == opencode.ReasonStepOutputCap) != (call.OutputCap == 2000) {
					t.Fatalf("call %+v", call)
				}
			}
			sess := rec.Session
			if !slices.Equal(steps, tc.steps) || sess.Outcome != tc.outcome || sess.Restarts != tc.restarts || len(sess.Candidates) != 1 {
				t.Fatalf("steps %v session %+v", steps, sess)
			}
			if slices.Contains(rec.Limitations, record.LimSessionStepCut) || !slices.Contains(rec.Limitations, opencode.LimOutputCapReached) {
				t.Fatalf("limitations %v", rec.Limitations)
			}
		})
	}
}

// TC-1616: for a controller that does not read cap stops (no
// session_cap_stops on the job) a capped message is recorded and read as
// before: outcome model_output_incomplete with its cap, no restart of a
// review session, no further try of a recheck run.
func TestCapStopForAnEarlierController(t *testing.T) {
	t.Run("recheck", func(t *testing.T) {
		j, run := capRecheckSetup(t, false, slices.Concat([][]sessionStep{{capped}}, [][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}}))
		run("r001")
		rec := readRecheck(t, j, "r001")
		one := rec.Recheck.Runs[0]
		if one.Retried || one.Failure != "model_output_incomplete" || rec.Calls[0].Outcome != "model_output_incomplete" || rec.Calls[0].OutputCap != 2000 {
			t.Fatalf("run %+v call %+v", one, rec.Calls[0])
		}
	})
	t.Run("session", func(t *testing.T) {
		j := modulesJob(t, nil)
		readsThenCap := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
			tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
			return capReply()
		}
		c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{readsThenCap}}}
		h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
		s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
		s.sessionTask("d01")
		rec := readSession(t, j, "d01")
		if len(rec.Calls) != 1 || rec.Calls[0].Outcome != "model_output_incomplete" || rec.Calls[0].OutputCap != 2000 ||
			rec.Session.Outcome != record.SessionFailed || rec.Session.Reason != "model_output_incomplete" || c.opened != 1 {
			t.Fatalf("calls %+v session %+v", rec.Calls, rec.Session)
		}
	})
}

// TC-1619: a message that went on after steps the cap ended empty (thinking
// only) and then finished normally is an answered message: a recheck run
// takes it with no further try, a review session with no restart, the call
// is recorded with its normal outcome and no cap, and the record still names
// the cap (model_output_cap_reached). This holds for every controller,
// with or without session_cap_stops on the job: the flag only decides how a
// message that ends at the cap is recorded.
func TestEmptyCapStepsKeepTheAnswer(t *testing.T) {
	for _, reads := range []bool{true, false} {
		t.Run(map[bool]string{true: "session_cap_stops", false: "earlier controller"}[reads], func(t *testing.T) {
			emptyCapStepsKeepTheAnswer(t, reads)
		})
	}
}

func emptyCapStepsKeepTheAnswer(t *testing.T, reads bool) {
	wentOn := func(r opencode.Reply) opencode.Reply {
		r.CappedSteps = 1
		r.Usage = &opencode.Usage{Input: 100, Output: 2020}
		return r
	}
	askAfterCap := func(tool func(string, any) string, m opencode.Message) opencode.Reply {
		return wentOn(askQuestions(tool, m))
	}
	t.Run("recheck", func(t *testing.T) {
		j, run := capRecheckSetup(t, reads, slices.Concat([][]sessionStep{{askAfterCap}, {readsGateway, concludes(stands)}},
			[][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}}))
		if r := run("r001"); r.Status != domain.TaskSucceeded {
			t.Fatalf("%+v", r)
		}
		rec := readRecheck(t, j, "r001")
		one := rec.Recheck.Runs[0]
		if rec.Recheck.Outcome != record.RecheckSupported || one.Retried || one.Failure != "" {
			t.Fatalf("recheck %+v", rec.Recheck)
		}
		first := rec.Calls[0]
		if first.Outcome != record.OutcomeAccepted || first.OutputCap != 0 || first.Usage == nil || first.Usage.Output != 2020 {
			t.Fatalf("call %+v", first)
		}
		if !slices.Contains(rec.Limitations, opencode.LimOutputCapReached) || slices.Contains(rec.Limitations, record.LimRecheckRunRetried) {
			t.Fatalf("limitations %v", rec.Limitations)
		}
	})
	t.Run("session", func(t *testing.T) {
		j := modulesJob(t, nil)
		j.SessionCapStops = reads
		readsThenAnswers := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
			tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
			tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
			return wentOn(answered("끝"))
		}
		c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{readsThenAnswers}}}
		h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
		s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
		if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
			t.Fatalf("%s %s", r.Status, r.Reason)
		}
		rec := readSession(t, j, "d01")
		if len(rec.Calls) != 1 || rec.Calls[0].Outcome != record.OutcomeAccepted || rec.Calls[0].OutputCap != 0 ||
			rec.Session.Outcome != record.SessionCompleted || rec.Session.Restarts != 0 || c.opened != 1 || len(rec.Session.Candidates) != 1 {
			t.Fatalf("calls %+v session %+v", rec.Calls, rec.Session)
		}
		if !slices.Contains(rec.Limitations, opencode.LimOutputCapReached) {
			t.Fatalf("limitations %v", rec.Limitations)
		}
	})
}
