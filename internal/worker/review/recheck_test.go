package review

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// The scripted steps of a recheck run.
const questionsText = "질문 1: Forward는 요청을 몇 번 보내는가?\n시작 파일: gateway.go\n질문 2: MaxRetries는 어디에서 읽히는가?\n시작 파일: gateway.go"

func askQuestions(_ func(string, any) string, m opencode.Message) opencode.Reply {
	return answered(questionsText)
}

func readsGateway(tool func(string, any) string, _ opencode.Message) opencode.Reply {
	tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
	return answered("1. 한 번 보낸다 — gateway.go:5")
}

func concludes(text string) sessionStep {
	return func(func(string, any) string, opencode.Message) opencode.Reply { return answered(text) }
}

const (
	refutes      = "gateway.go:5 에서 반복은 MaxRetries 전에 멈춘다.\n결론: refuted\n근거:\n- gateway.go:5-6 은 횟수를 검사한다."
	refutesWrong = "결론: refuted\n근거:\n- gateway.go:200 은 없다."
	stands       = "결론: stands\n근거:\n- gateway.go:5 에서 시작해 한 번 더 보낸다."
	undetermined = "결론: undetermined\n근거:\n- 호출하는 쪽을 찾지 못했다."
)

// oneSession is the script of a session that reads gateway.go and submits
// one finding.
func oneSession(title string, severity string) []sessionStep {
	return []sessionStep{func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		f := submit(title, 5, 6)
		f["severity"] = severity
		tool(explore.ToolSubmit, f)
		return answered("끝")
	}}
}

// recheckSetup runs session d01 with sessions and returns the stage to run
// recheck slots with, on a caller whose next sessions follow rest.
func recheckSetup(t *testing.T, sessions [][]sessionStep, rest [][]sessionStep) (*sessionCaller, analysis.Job, func(slot string) analysis.TaskResult) {
	t.Helper()
	j := modulesJob(t, nil)
	c := &sessionCaller{t: t, choice: directChoice, script: append(slices.Clone(sessions), rest...)}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	for i := range sessions {
		slot := record.SessionSlot(i)
		s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: record.TaskSessionPrefix + slot, role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
		if r := s.sessionTask(slot); r.Status != domain.TaskSucceeded {
			t.Fatalf("session %s: %s %s", slot, r.Status, r.Reason)
		}
	}
	run := func(slot string) analysis.TaskResult {
		s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: record.TaskRecheckPrefix + slot, role: record.StageRecheck, screen: screenSecrets(t.Context(), h.Static, j)}
		return s.recheckTask(slot)
	}
	return c, j, run
}

func readRecheck(t *testing.T, j analysis.Job, slot string) record.Record {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(j.Scratch, "review.recheck."+slot+".json"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := record.Decode(b, expectStage(j, record.StageRecheck))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TC-1551: the direct plan holds the recheck slots after the sessions; each
// slot is a unit of its own that starts once every session has ended.
func TestRecheckPlanAfterSessions(t *testing.T) {
	j := modulesJob(t, nil)
	plan, _ := planOnly(t, j, &sessionCaller{t: t, choice: directChoice})
	var slots []string
	for _, k := range plan {
		if slot, ok := record.RecheckTask(k); ok {
			slots = append(slots, slot)
		}
	}
	if len(slots) != record.MaxRecheckSlots || slots[0] != "r001" || slots[29] != "r030" {
		t.Fatalf("recheck slots %v", slots)
	}
	sch := NewSchedule(plan)
	if len(sch.units) != 3+record.MaxRecheckSlots {
		t.Fatalf("units %d", len(sch.units))
	}
	for u, unit := range sch.units {
		if (u >= 3) != unit.barrier || (u >= 3 && unit.after != 3) {
			t.Fatalf("unit %d %+v", u, unit)
		}
	}
	// A recheck unit waits for the sessions, not for the slots before it.
	var mu sync.Mutex
	ended := 0
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		sch.Run(t.Context(), 4, func(i int) bool {
			if i < sch.start+3 {
				time.Sleep(20 * time.Millisecond)
				mu.Lock()
				ended++
				mu.Unlock()
				return true
			}
			mu.Lock()
			defer mu.Unlock()
			if ended != 3 {
				t.Errorf("plan index %d started after %d sessions ended", i, ended)
			}
			return true
		})
	}()
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("the schedule did not finish")
	}
}

// TC-1552: the slots take the run's distinct candidates by severity, plan
// order and ID; a slot past them has nothing to do.
func TestRecheckSlotOrder(t *testing.T) {
	sessions := [][]sessionStep{oneSession("Low thing", "low"), oneSession("High thing", "high")}
	_, j, run := recheckSetup(t, sessions, nil)
	s := &roleStage{ctx: t.Context(), j: j.ReviewView(), full: &j, h: Handler{Static: vetStub{obs: gatewayObservation}, Caller: &sessionCaller{t: t, choice: directChoice}}}
	items, ups, err := s.recheckItems()
	if err != nil || len(items) != 2 || items[0].title != "High thing" || items[1].title != "Low thing" || items[0].task != "review.session.d02" {
		t.Fatalf("items %+v %v", items, err)
	}
	if len(ups) != 3 || ups[0].State != record.UpstreamAccepted || ups[2].State != record.UpstreamUnavailable {
		t.Fatalf("upstream %+v", ups)
	}
	if !strings.Contains(items[0].claim, "Forward retries one time more") || len(items[0].locations) != 1 {
		t.Fatalf("item %+v", items[0])
	}
	if r := run("r003"); r.Status != domain.TaskSkippedPolicy || r.Reason != domain.ReasonNoRecheckCandidate || !domain.NothingToDo(r.Reason) {
		t.Fatalf("slot past the candidates: %+v", r)
	}
}

// TC-1553: a run refuted with a citation its session served refutes the
// candidate, run 2 is skipped and the cited lines are kept as evidence; a
// refutation whose citations the session never served is undetermined.
func TestRecheckRefutation(t *testing.T) {
	c, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(refutes)}})
	r := run("r001")
	if r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	rec := readRecheck(t, j, "r001")
	k := rec.Recheck
	if k.Outcome != record.RecheckRefuted || !k.SecondRunSkipped || len(k.Runs) != 1 || k.Runs[0].Outcome != record.RunRefuted || len(rec.Evidence) == 0 {
		t.Fatalf("recheck %+v evidence %+v", k, rec.Evidence)
	}
	run1 := k.Runs[0]
	if run1.QuestionCount != 2 || len(run1.Questions) != 2 || run1.Questions[0].StartFile != "gateway.go" || run1.Tools.Reads != 1 || run1.Tools.Submissions != 0 {
		t.Fatalf("run %+v", run1)
	}
	for _, cit := range run1.Citations {
		if !cit.Valid || !cit.Overlaps || cit.EvidenceID == "" {
			t.Fatalf("citation %+v", cit)
		}
	}
	// The question call goes without tools, the answers in a new session.
	if !slices.Equal(c.roles[1:], []string{opencode.SessionRoleRecheck, opencode.SessionRoleRecheck}) || c.opened != c.closed {
		t.Fatalf("roles %v opened %d closed %d", c.roles, c.opened, c.closed)
	}
	var steps []string
	for _, call := range rec.Calls {
		steps = append(steps, call.SessionStep)
	}
	if !slices.Equal(steps, []string{record.StepQuestions, record.StepAnswers, record.StepCompare}) {
		t.Fatalf("steps %v", steps)
	}
	// The texts: the claim and title reach the question call and the
	// comparison; the answers get the questions verbatim.
	if !strings.Contains(c.texts[1], "Forward retries once too often") || !strings.Contains(c.texts[2], questionsText) || !strings.Contains(c.texts[3], "결론: <한 단어>") {
		t.Fatalf("texts %q", c.texts[1:])
	}

	_, j2, run2 := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(refutesWrong)}, {askQuestions}, {readsGateway, concludes(refutesWrong)}})
	if r := run2("r001"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	k2 := readRecheck(t, j2, "r001").Recheck
	if k2.Outcome != record.RecheckInconclusive || len(k2.Runs) != 2 || k2.Runs[0].Outcome != record.RunUndetermined || k2.Runs[0].Failure != record.RecheckCitationInvalid ||
		k2.Runs[0].Citations[0].Valid || k2.Runs[0].Citations[0].InvalidReason != record.CitationOutsideFile {
		t.Fatalf("unbacked refutation %+v", k2)
	}
}

// TC-1554: each follow-up once: the questions' format, the comparison after
// the answers hit their limit, the limit and the parse follow-ups; an
// answer still without a conclusion fails the run.
func TestRecheckFollowups(t *testing.T) {
	noQuestions := concludes("코드를 보자.")
	answersCut := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		return opencode.Reply{Reason: "model_timeout"}
	}
	compareCut := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_timeout"}
	}
	c, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{noQuestions, askQuestions}, {answersCut, compareCut, concludes("아직 모르겠다."), concludes(stands)},
			{askQuestions}, {readsGateway, concludes("결론 없음"), concludes("여전히 없음")}})
	r := run("r001")
	rec := readRecheck(t, j, "r001")
	k := rec.Recheck
	if r.Status != domain.TaskFailed || k.Outcome != record.RecheckNotRechecked || len(k.Runs) != 2 {
		t.Fatalf("%+v %+v", r, k)
	}
	one, two := k.Runs[0], k.Runs[1]
	if one.Outcome != record.RunStands || !one.AnswersCut || !slices.Equal(one.Followups, []string{record.StepQuestionsFix, record.StepLimit, record.StepParse}) {
		t.Fatalf("run 1 %+v", one)
	}
	if two.Outcome != record.RunFailed || two.Failure != reasonRecheckUnparsed || !slices.Equal(two.Followups, []string{record.StepParse}) {
		t.Fatalf("run 2 %+v", two)
	}
	// The comparison after the cut answers carries the answers-limit text.
	if !slices.ContainsFunc(c.texts, func(s string) bool {
		return strings.HasPrefix(s, "시간이 다 됐어. 질문에 대한 답은") && strings.Contains(s, "[보고된 결함]")
	}) {
		t.Fatal("no answers-limit comparison")
	}
}

// TC-1555: the combined outcome: two stands are supported, stands and
// undetermined inconclusive, stands and a failed run not rechecked; a run
// that failed for a transient cause is tried once more in new sessions.
func TestRecheckCombined(t *testing.T) {
	transient := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_unavailable", Provider: &opencode.ProviderFailure{Status: 503, Error: "provider.internal"}}
	}
	auth := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_auth_failed", Provider: &opencode.ProviderFailure{Status: 401, Error: "provider.auth"}}
	}
	runOf := func(conclusion string) [][]sessionStep {
		return [][]sessionStep{{askQuestions}, {readsGateway, concludes(conclusion)}}
	}
	for _, tc := range []struct {
		name    string
		rest    [][]sessionStep
		outcome string
		retried bool
	}{
		{"supported", append(runOf(stands), runOf(stands)...), record.RecheckSupported, false},
		{"inconclusive", append(runOf(stands), runOf(undetermined)...), record.RecheckInconclusive, false},
		{"stands and failed", append(runOf(stands), [][]sessionStep{{auth}}...), record.RecheckNotRechecked, false},
		{"transient retried", append(append(runOf(stands), [][]sessionStep{{transient}}...), runOf(stands)...), record.RecheckSupported, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")}, tc.rest)
			run("r001")
			rec := readRecheck(t, j, "r001")
			k := rec.Recheck
			if k.Outcome != tc.outcome || k.Runs[len(k.Runs)-1].Retried != tc.retried || slices.Contains(rec.Limitations, record.LimRecheckRunRetried) != tc.retried {
				t.Fatalf("%+v", k)
			}
			if tc.outcome == record.RecheckNotRechecked && (rec.Outcome != record.OutcomeFailed || rec.FailureReason != reasonRecheckRunFailed) {
				t.Fatalf("record %+v", rec)
			}
		})
	}
}

// TC-1556: past the phase's wall time a slot is not run; a cancelled
// attempt and an unconfirmed cleanup end as for sessions; more candidates
// than slots are named in every record.
func TestRecheckLimits(t *testing.T) {
	_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")}, nil)
	old := time.Now().Add(-RecheckWallTime - time.Minute).UTC().Format(time.RFC3339Nano)
	if err := os.WriteFile(filepath.Join(j.Scratch, recheckStartFile), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	r := run("r001")
	k := readRecheck(t, j, "r001").Recheck
	if r.Status != domain.TaskBudgetExhausted || k.Outcome != record.RecheckNotRun || k.Reason != record.LimRecheckWallTime || len(k.Runs) != 0 {
		t.Fatalf("%+v %+v", r, k)
	}

	c, j2, _ := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")}, [][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}})
	c.leave = executor.CleanupUncertain
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j2.ReviewView(), full: &j2, task: "review.recheck.r001", role: record.StageRecheck, screen: screenSecrets(t.Context(), h.Static, j2)}
	if r := s.recheckTask("r001"); r.Status != domain.TaskFailed || readRecheck(t, j2, "r001").Recheck.Outcome != record.RecheckRecoveryRequired {
		t.Fatalf("cleanup uncertain: %+v", r)
	}

	_, j3, _ := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	h3 := Handler{Static: vetStub{obs: gatewayObservation}, Caller: &sessionCaller{t: t, choice: directChoice}}
	s3 := &roleStage{h: h3, ctx: ctx, j: j3.ReviewView(), full: &j3, task: "review.recheck.r001", role: record.StageRecheck, screen: screenSecrets(t.Context(), h3.Static, j3)}
	if r := s3.recheckTask("r001"); r.Status != domain.TaskCancelled || readRecheck(t, j3, "r001").Recheck.Outcome != record.RecheckCancelled {
		t.Fatalf("cancelled: %+v", r)
	}
}

// TC-1557: the record's own rules: an outcome that does not follow from its
// runs, a refutation without a valid citation, evidence not cited, a
// target the upstream does not hold, steps out of order.
func TestRecheckRecordRules(t *testing.T) {
	_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(refutes)}})
	run("r001")
	good := readRecheck(t, j, "r001")
	want := expectStage(j, record.StageRecheck)
	if err := record.Validate(good, want); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*record.Record){
		"outcome": func(r *record.Record) { r.Recheck.Outcome = record.RecheckSupported },
		"no valid citation": func(r *record.Record) {
			r.Recheck.Runs[0].Citations[0].Valid, r.Recheck.Runs[0].Citations[0].InvalidReason = false, record.CitationNotServed
		},
		"evidence uncited": func(r *record.Record) { r.Recheck.Runs[0].Citations[0].EvidenceID = "" },
		"target digest":    func(r *record.Record) { r.Recheck.Target.RecordSHA256 = strings.Repeat("0", 64) },
		"step order": func(r *record.Record) {
			r.Calls[0].SessionStep, r.Calls[1].SessionStep = record.StepAnswers, record.StepQuestions
		},
		"run on a call": func(r *record.Record) { r.Calls[0].Run = 2 },
		"skip flag":     func(r *record.Record) { r.Recheck.SecondRunSkipped = false },
		"slot past":     func(r *record.Record) { r.Recheck.Slot = "r002" },
		"submissions": func(r *record.Record) {
			r.Recheck.Runs[0].Tools.Submissions = 1
			r.Recheck.Runs[0].Tools.Calls++
			r.Recheck.Runs[0].Tools.Served++
		},
		"recheck on 0.7": func(r *record.Record) { r.Schema = record.SchemaVersionCitedLines },
	} {
		b, _ := json.Marshal(good)
		var r record.Record
		_ = json.Unmarshal(b, &r)
		change(&r)
		if err := record.Validate(r, want); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	runs := []record.RecheckRun{{Outcome: record.RunStands}, {Outcome: record.RunFailed}}
	if record.CombineRecheck(runs, 2) != record.RecheckNotRechecked || record.CombineRecheck(runs[:1], 2) != record.RecheckNotRechecked ||
		record.CombineRecheck([]record.RecheckRun{{Outcome: record.RunFailed}, {Outcome: record.RunRefuted}}, 2) != record.RecheckRefuted {
		t.Fatal("combine")
	}
}

// TC-1557: examples/review/recheck.json is the record a recheck writes: run
// 1 stands after its answers hit their limit and its comparison its limit,
// run 2 refutes with a served citation kept as evidence;
// CODEYE_UPDATE_EXAMPLES=1 rewrites it.
func TestRecheckRecordExample(t *testing.T) {
	j := modulesJob(t, nil)
	j.Snapshot.Digest, j.RunID, j.AttemptID = exampleSnapshot, "0195f3a0-0000-7000-8000-000000000f21", "0195f3a0-0000-7000-8000-000000000f22"
	answersCut := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		tool(explore.ToolSearch, map[string]any{"pattern": "MaxRetries"})
		return opencode.Reply{Reason: "model_timeout", Usage: &opencode.Usage{Input: 4000, Output: 300}}
	}
	compareCut := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_timeout", Usage: &opencode.Usage{Input: 4800, Output: 200}}
	}
	sessions := [][]sessionStep{oneSession("Forward retries once too often", "medium")}
	c := &sessionCaller{t: t, choice: directChoice, script: append(sessions,
		[]sessionStep{askQuestions}, []sessionStep{answersCut, compareCut, concludes(stands)},
		[]sessionStep{askQuestions}, []sessionStep{readsGateway, concludes(refutes)})}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	// A fixed start of the recheck phase keeps the example's bytes.
	if err := os.WriteFile(filepath.Join(j.Scratch, recheckStartFile), []byte(time.Now().UTC().Format(time.RFC3339Nano)), 0o600); err != nil {
		t.Fatal(err)
	}
	s = &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.recheck.r001", role: record.StageRecheck, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.recheckTask("r001"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	raw, err := os.ReadFile(filepath.Join(j.Scratch, "review.recheck.r001.json"))
	if err != nil {
		t.Fatal(err)
	}
	rec := readRecheck(t, j, "r001")
	if rec.Recheck.Outcome != record.RecheckRefuted || len(rec.Recheck.Runs) != 2 || len(rec.Evidence) == 0 {
		t.Fatalf("%+v", rec.Recheck)
	}
	matchExample(t, raw, "recheck.json")
}

// TC-1556: the slots the barrier releases together each get their
// candidate and one start of the phase; every record holds.
func TestRecheckSlotsTogether(t *testing.T) {
	session := []sessionStep{func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		for i, title := range []string{"First", "Second", "Third", "Fourth"} {
			tool(explore.ToolSubmit, submit(title+" finding", i+1, i+2))
		}
		return answered("끝")
	}}
	c, j, run := recheckSetup(t, [][]sessionStep{session}, nil)
	c.mu.Lock()
	c.auto = func(m opencode.Message) sessionStep {
		switch {
		case m.Tools == nil:
			return askQuestions
		case strings.HasPrefix(m.Text, "이 저장소의 코드에 대한 질문들이야"):
			return readsGateway
		}
		return concludes(stands)
	}
	c.mu.Unlock()
	var wg sync.WaitGroup
	results := make([]analysis.TaskResult, 4)
	for i := range 4 {
		wg.Go(func() { results[i] = run(record.RecheckSlot(i)) })
	}
	wg.Wait()
	seen := map[string]bool{}
	for i, r := range results {
		if r.Status != domain.TaskSucceeded {
			t.Fatalf("slot %d: %+v", i, r)
		}
		k := readRecheck(t, j, record.RecheckSlot(i)).Recheck
		if k.Outcome != record.RecheckSupported || seen[k.Target.CandidateID] {
			t.Fatalf("slot %d: %+v", i, k)
		}
		seen[k.Target.CandidateID] = true
	}
}

// TC-1557: the record holds a static analysis result as its target too
// (observation ID, the analyzer's task key), which the static recheck uses.
func TestRecheckObservationTarget(t *testing.T) {
	_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(refutes)}})
	run("r001")
	r := readRecheck(t, j, "r001")
	digest := strings.Repeat("a", 64)
	r.Recheck.Target = record.RecheckTarget{Kind: record.RecheckTargetObservation, Task: "go-vet", ObservationID: "obs_" + strings.Repeat("0", 20), RecordSHA256: digest, Severity: "low"}
	r.Upstream = append(r.Upstream, record.Upstream{Source: "go-vet", State: record.UpstreamAccepted, SHA256: digest})
	if err := record.Validate(r, expectStage(j, record.StageRecheck)); err == nil {
		t.Fatal("an observation target on a candidate slot")
	}
	r.Recheck.Slot = "o001"
	if err := record.Validate(r, expectStage(j, record.StageRecheck)); err == nil {
		t.Fatal("a session record upstream of a static slot")
	}
	r.Upstream = r.Upstream[len(r.Upstream)-1:]
	if err := record.Validate(r, expectStage(j, record.StageRecheck)); err != nil {
		t.Fatal(err)
	}
}
