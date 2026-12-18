package review

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// stepCutReply is a message the step limit cut after its process ran.
func stepCutReply() opencode.Reply {
	return opencode.Reply{Reason: opencode.ReasonStepTimeout, Cleanup: executor.CleanupConfirmed}
}

// stepHeldReply is a message the attempt's step-limit hold kept from being
// sent.
func stepHeldReply() opencode.Reply {
	return opencode.Reply{Reason: opencode.ReasonStepTimeout, StepEarlier: true, Cleanup: executor.CleanupNotStarted}
}

// TC-1587: a first message the step limit cut is sent again in a new
// OpenCode session with what is left of SessionTime; the tool state goes on
// (the accepted submission, the tool budget spent so far, the served
// ranges). The record names each restart, counts them and carries
// session_step_cut.
func TestSessionRestartKeepsTheToolState(t *testing.T) {
	var mu sync.Mutex
	var states []*explore.Session
	var limits []time.Duration
	seen := func(m opencode.Message) {
		mu.Lock()
		defer mu.Unlock()
		states, limits = append(states, m.Tools), append(limits, m.Timeout)
	}
	cutAfterSubmit := func(tool func(string, any) string, m opencode.Message) opencode.Reply {
		seen(m)
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return stepCutReply()
	}
	cutSilent := func(_ func(string, any) string, m opencode.Message) opencode.Reply {
		seen(m)
		return stepCutReply()
	}
	done := func(tool func(string, any) string, m opencode.Message) opencode.Reply {
		seen(m)
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 21, "end_line": 30})
		return answered("끝")
	}
	j := modulesJob(t, nil)
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{cutAfterSubmit}, {cutSilent}, {done}}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%s %s", r.Status, r.Reason)
	}
	rec := readSession(t, j, "d01")
	var steps []string
	for _, call := range rec.Calls {
		steps = append(steps, call.SessionStep)
	}
	if want := []string{record.StepFirst, record.StepRestart, record.StepRestart}; !slices.Equal(steps, want) {
		t.Fatalf("steps %v", steps)
	}
	sess := rec.Session
	if sess.Outcome != record.SessionCompleted || sess.Restarts != 2 || !slices.Contains(rec.Limitations, record.LimSessionStepCut) || sess.Followup {
		t.Fatalf("session %+v limitations %v", sess, rec.Limitations)
	}
	if len(sess.Findings) != 1 || len(sess.Candidates) != 1 || sess.Tools.Reads != 2 || sess.Tools.Submissions != 1 || sess.Tools.Calls != 3 {
		t.Fatalf("tool state not continued: findings %+v tools %+v", sess.Findings, sess.Tools)
	}
	if len(states) != 3 || states[0] != states[1] || states[1] != states[2] {
		t.Fatal("a restart got a new tool state")
	}
	if limits[0] != SessionTime || limits[1] > SessionTime || limits[1] < sessionRestartMin || limits[2] > limits[1] {
		t.Fatalf("limits %v", limits)
	}
	if c.opened != 3 || c.closed != 3 {
		t.Fatalf("opened %d closed %d", c.opened, c.closed)
	}
}

// TC-1588: no restart when less than five minutes of SessionTime are left
// or after two restarts: the cut first message then gets the follow-up, as
// the other limits do, and the outcome rules are unchanged. A message the
// attempt's hold kept from being sent is never restarted, gets no
// follow-up and fails with model_step_timeout. What was submitted before a
// restart that then fails stays (time_limit). A cut session that never read a line of code still fails with
// session_no_tool_use, and its record names the cut.
func TestSessionRestartBounds(t *testing.T) {
	reads := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 5})
		return stepCutReply()
	}
	cut := func(func(string, any) string, opencode.Message) opencode.Reply { return stepCutReply() }
	held := func(func(string, any) string, opencode.Message) opencode.Reply { return stepHeldReply() }
	submits := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return stepCutReply()
	}
	provider := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_unavailable", Provider: &opencode.ProviderFailure{Status: 503, Error: "provider.internal"}}
	}
	followup := func(_ func(string, any) string, m opencode.Message) opencode.Reply {
		if m.Timeout != SessionFollowup {
			t.Errorf("follow-up limit %v", m.Timeout)
		}
		return answered("남은 것은 없다")
	}
	for _, tc := range []struct {
		name    string
		script  [][]sessionStep
		late    bool
		outcome string
		reason  string
		steps   []string
	}{
		{"under five minutes left", [][]sessionStep{{reads, followup}}, true, record.SessionTimeLimit, "",
			[]string{record.StepFirst, record.StepFollowup}},
		{"after two restarts", [][]sessionStep{{reads}, {cut}, {cut, followup}}, false, record.SessionTimeLimit, "",
			[]string{record.StepFirst, record.StepRestart, record.StepRestart, record.StepFollowup}},
		{"held", [][]sessionStep{{held}}, false, record.SessionFailed, opencode.ReasonStepTimeout, []string{record.StepFirst}},
		{"cut, then held", [][]sessionStep{{reads}, {held}}, false, record.SessionFailed, opencode.ReasonStepTimeout,
			[]string{record.StepFirst, record.StepRestart}},
		{"submitted, then the restart failed", [][]sessionStep{{submits}, {provider}}, false, record.SessionTimeLimit, "",
			[]string{record.StepFirst, record.StepRestart}},
		{"never read", [][]sessionStep{{cut}, {cut}, {cut, followup}}, false, record.SessionFailed, reasonSessionNoToolUse,
			[]string{record.StepFirst, record.StepRestart, record.StepRestart, record.StepFollowup}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := modulesJob(t, nil)
			c := &sessionCaller{t: t, choice: directChoice, script: tc.script}
			h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
			s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
			if tc.late {
				start, n := time.Now(), 0
				s.clock = func() time.Time {
					n++
					if n == 1 {
						return start
					}
					return start.Add(SessionTime - sessionRestartMin + time.Second)
				}
			}
			s.sessionTask("d01")
			rec := readSession(t, j, "d01")
			var steps []string
			for _, call := range rec.Calls {
				steps = append(steps, call.SessionStep)
			}
			if rec.Session.Outcome != tc.outcome || rec.Session.Reason != tc.reason || !slices.Equal(steps, tc.steps) {
				t.Fatalf("outcome %s %s steps %v", rec.Session.Outcome, rec.Session.Reason, steps)
			}
			if !slices.Contains(rec.Limitations, record.LimSessionStepCut) {
				t.Fatalf("limitations %v", rec.Limitations)
			}
			last := rec.Calls[len(rec.Calls)-1]
			if held := tc.name == "held" || tc.name == "cut, then held"; held != last.StepEarlier || held && (last.RequestDigest != "" || last.Version != "" || last.RequestBytes != 0) {
				t.Fatalf("last call %+v", last)
			}
		})
	}
}

// TC-1589: in a recheck, a question call the step limit cut fails the run
// as a transient failure: the run is tried once more. An answers message it
// cut takes the answers-limit path like the time limit and says it was the
// step limit. A question call the attempt's hold kept from being sent fails
// the run at once: not tried again, and run 2 is not started. Every such
// record carries recheck_step_cut.
func TestRecheckStepLimit(t *testing.T) {
	cut := func(func(string, any) string, opencode.Message) opencode.Reply { return stepCutReply() }
	held := func(func(string, any) string, opencode.Message) opencode.Reply { return stepHeldReply() }
	readsThenCut := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		return stepCutReply()
	}
	runOf := func(conclusion string) [][]sessionStep {
		return [][]sessionStep{{askQuestions}, {readsGateway, concludes(conclusion)}}
	}
	for _, tc := range []struct {
		name    string
		rest    [][]sessionStep
		outcome string
		check   func(t *testing.T, rec record.Record)
	}{
		{"question cut, retried", slices.Concat([][]sessionStep{{cut}}, runOf(stands), runOf(stands)), record.RecheckSupported,
			func(t *testing.T, rec record.Record) {
				one := rec.Recheck.Runs[0]
				if !one.Retried || one.Outcome != record.RunStands || !slices.Contains(rec.Limitations, record.LimRecheckRunRetried) || rec.Calls[0].Outcome != opencode.ReasonStepTimeout {
					t.Fatalf("%+v %v", one, rec.Limitations)
				}
			}},
		{"answers cut", slices.Concat([][]sessionStep{{askQuestions}, {readsThenCut, concludes(stands)}}, runOf(stands)), record.RecheckSupported,
			func(t *testing.T, rec record.Record) {
				one := rec.Recheck.Runs[0]
				if !one.AnswersCut || !one.AnswersStepCut || one.AnswersBudgetCut || one.Retried || one.Outcome != record.RunStands ||
					slices.Contains(rec.Limitations, record.LimRecheckAnswersBudgetCut) {
					t.Fatalf("%+v %v", one, rec.Limitations)
				}
			}},
		{"comparison cut, limit answers", slices.Concat([][]sessionStep{{askQuestions}, {readsGateway, cut, concludes(stands)}}, runOf(stands)), record.RecheckSupported,
			func(t *testing.T, rec record.Record) {
				if one := rec.Recheck.Runs[0]; !slices.Equal(one.Followups, []string{record.StepLimit}) || one.Outcome != record.RunStands {
					t.Fatalf("%+v", one)
				}
			}},
		{"limit cut, retried", slices.Concat([][]sessionStep{{askQuestions}, {readsGateway, cut, cut}}, runOf(stands), runOf(stands)), record.RecheckSupported,
			func(t *testing.T, rec record.Record) {
				if one := rec.Recheck.Runs[0]; !one.Retried || one.Outcome != record.RunStands {
					t.Fatalf("%+v", one)
				}
			}},
		{"held", slices.Concat([][]sessionStep{{held}}, runOf(stands)), record.RecheckNotRechecked,
			func(t *testing.T, rec record.Record) {
				runs := rec.Recheck.Runs
				if len(runs) != 1 || runs[0].Failure != opencode.ReasonStepTimeout || runs[0].Retried || len(rec.Calls) != 1 || !rec.Calls[0].StepEarlier {
					t.Fatalf("%+v %+v", runs, rec.Calls)
				}
			}},
		{"cut, then held on the retry", slices.Concat([][]sessionStep{{cut}, {held}}, runOf(stands)), record.RecheckNotRechecked,
			func(t *testing.T, rec record.Record) {
				runs := rec.Recheck.Runs
				if len(runs) != 1 || !runs[0].Retried || runs[0].Failure != opencode.ReasonStepTimeout || len(rec.Calls) != 2 {
					t.Fatalf("%+v %+v", runs, rec.Calls)
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")}, tc.rest)
			r := run("r001")
			rec := readRecheck(t, j, "r001")
			if rec.Recheck.Outcome != tc.outcome || (tc.outcome == record.RecheckNotRechecked) != (r.Status == domain.TaskFailed) {
				t.Fatalf("%+v %+v", r, rec.Recheck)
			}
			if !slices.Contains(rec.Limitations, record.LimRecheckStepCut) {
				t.Fatalf("limitations %v", rec.Limitations)
			}
			tc.check(t, rec)
		})
	}
}

// emptyReply is a message that ended by itself with no text (or only a
// reasoning block).
func emptyReply() opencode.Reply {
	return opencode.Reply{Reason: opencode.ReasonAnswerEmpty, Usage: &opencode.Usage{Input: 10, Output: 5}}
}

// TC-1591: in a review session an empty last text is an answer without
// content, not a failed message: a session that submitted is completed with
// its candidates, one that read no code still fails session_no_tool_use,
// and an empty follow-up of a limited session is an answered follow-up. The
// calls keep model_answer_empty as their outcome.
func TestSessionEmptyAnswerIsAnswered(t *testing.T) {
	submitsEmpty := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return emptyReply()
	}
	empty := func(func(string, any) string, opencode.Message) opencode.Reply { return emptyReply() }
	readsTimeout := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 5})
		return opencode.Reply{Reason: "model_timeout"}
	}
	for _, tc := range []struct {
		name       string
		script     [][]sessionStep
		outcome    string
		reason     string
		candidates int
	}{
		{"submitted, empty text", [][]sessionStep{{submitsEmpty}}, record.SessionCompleted, "", 1},
		{"no code read, empty text", [][]sessionStep{{empty}}, record.SessionFailed, reasonSessionNoToolUse, 0},
		{"limited, empty follow-up", [][]sessionStep{{readsTimeout, empty}}, record.SessionTimeLimit, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := modulesJob(t, nil)
			c := &sessionCaller{t: t, choice: directChoice, script: tc.script}
			h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
			s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
			s.sessionTask("d01")
			rec := readSession(t, j, "d01")
			if rec.Session.Outcome != tc.outcome || rec.Session.Reason != tc.reason || len(rec.Session.Candidates) != tc.candidates {
				t.Fatalf("outcome %s %s candidates %d", rec.Session.Outcome, rec.Session.Reason, len(rec.Session.Candidates))
			}
			if last := rec.Calls[len(rec.Calls)-1]; last.Outcome != opencode.ReasonAnswerEmpty {
				t.Fatalf("call outcome %s", last.Outcome)
			}
		})
	}
}

// TC-1592: in a recheck an empty answer is an answer without content: an
// empty question reply gets the questions follow-up (and fails with no
// questions when that is empty too), an empty answers reply goes on to the
// comparison, and an empty comparison gets the parse follow-up (and fails
// unparsed when that is empty too).
func TestRecheckEmptyAnswers(t *testing.T) {
	empty := func(func(string, any) string, opencode.Message) opencode.Reply { return emptyReply() }
	readsEmpty := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		return emptyReply()
	}
	runOf := func(conclusion string) [][]sessionStep {
		return [][]sessionStep{{askQuestions}, {readsGateway, concludes(conclusion)}}
	}
	for _, tc := range []struct {
		name    string
		rest    [][]sessionStep
		outcome string
		check   func(t *testing.T, one record.RecheckRun)
	}{
		{"empty questions, fixed", slices.Concat([][]sessionStep{{empty, askQuestions}, {readsGateway, concludes(stands)}}, runOf(stands)), record.RecheckSupported,
			func(t *testing.T, one record.RecheckRun) {
				if !slices.Equal(one.Followups, []string{record.StepQuestionsFix}) || one.Outcome != record.RunStands {
					t.Fatalf("%+v", one)
				}
			}},
		{"empty questions twice", slices.Concat([][]sessionStep{{empty, empty}}, runOf(stands)), record.RecheckNotRechecked,
			func(t *testing.T, one record.RecheckRun) {
				if one.Failure != reasonRecheckNoQuestions || one.Retried {
					t.Fatalf("%+v", one)
				}
			}},
		{"empty answers", slices.Concat([][]sessionStep{{askQuestions}, {readsEmpty, concludes(stands)}}, runOf(stands)), record.RecheckSupported,
			func(t *testing.T, one record.RecheckRun) {
				if one.AnswersCut || one.Outcome != record.RunStands || len(one.Followups) != 0 {
					t.Fatalf("%+v", one)
				}
			}},
		{"empty comparison, parsed", slices.Concat([][]sessionStep{{askQuestions}, {readsGateway, empty, concludes(stands)}}, runOf(stands)), record.RecheckSupported,
			func(t *testing.T, one record.RecheckRun) {
				if !slices.Equal(one.Followups, []string{record.StepParse}) || one.Outcome != record.RunStands {
					t.Fatalf("%+v", one)
				}
			}},
		{"empty comparison and parse", slices.Concat([][]sessionStep{{askQuestions}, {readsGateway, empty, empty}}, runOf(stands)), record.RecheckNotRechecked,
			func(t *testing.T, one record.RecheckRun) {
				if one.Failure != reasonRecheckUnparsed || !slices.Equal(one.Followups, []string{record.StepParse}) {
					t.Fatalf("%+v", one)
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")}, tc.rest)
			run("r001")
			rec := readRecheck(t, j, "r001")
			if rec.Recheck.Outcome != tc.outcome {
				t.Fatalf("%+v", rec.Recheck)
			}
			tc.check(t, rec.Recheck.Runs[0])
		})
	}
}
