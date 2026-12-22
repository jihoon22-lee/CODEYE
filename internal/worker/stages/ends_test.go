package stages

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// given puts what earlier stages left, for a test of a later one.
func (r *rig) given(stage, status, reason, unblock string, lists map[string][]object) {
	r.t.Helper()
	a := r.h.attempt(r.job)
	part := r.h.cfg.Guide.NewStageResult(stage)
	part.Status, part.Reason, part.Unblock = status, reason, unblock
	for name, l := range lists {
		for _, e := range l {
			var out guide.Entry
			if err := json.Unmarshal([]byte(mustJSON(r.t, e)), &out); err != nil {
				r.t.Fatal(err)
			}
			part.Lists[name] = append(part.Lists[name], out)
		}
	}
	a.before.Stages[stage] = part
}

func items(n int) []object {
	var out []object
	for i := range n {
		out = append(out, object{"id": fmt.Sprintf("item-%c", 'a'+i), "kind": "api", "name": "주문", "how_to_check": "보낸다", "location": "app/main.py:1"})
	}
	return out
}

func review(c *chat, id, focus, result string, more object) {
	e := object{"checklist_id": id, "focus": focus, "result": result, "files": []string{"app/main.py"}, "note": "보았다"}
	for k, v := range more {
		e[k] = v
	}
	c.record("checks", e)
}

func reviewAll(c *chat) {
	for _, id := range c.share() {
		review(c, id, "errors", "clear", nil)
		review(c, id, "security", "clear", nil)
	}
}

// TC-1713: the problems are argued again one conversation each, the most
// severe first up to the limit. What was not reached, or was left without a
// verdict, is unconfirmed, and an improvement is not argued at all.
func TestProblemsAreArguedAgainOneByOne(t *testing.T) {
	r := newRig(t, testBase(), Limits{Problems: 3}, func(c *chat) opencode.Reply {
		id := c.share()[0]
		if len(c.share()) != 1 || !strings.Contains(c.texts[0], "수량이 0보다 작을 때") {
			c.model.t.Errorf("handed %v", c.share())
		}
		if id == "p-high" {
			return opencode.Reply{Text: "모르겠다"}
		}
		if _, refused := c.try("record", object{"list": "verdicts", "entry": object{"problem_id": "p-low", "verdict": "unconfirmed", "reason": "남의 것"}}); !refused {
			c.model.t.Error("a verdict on another conversation's problem was kept")
		}
		c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "reason": "그대로다", "locations": []string{"app/main.py:4"}, "broken_promise": "", "user_harm": "손해"})
		return c.finish("done", "", "")
	})
	at := object{"locations": []string{"app/main.py:4"}}
	r.given("static_analysis", "done", "", "", map[string][]object{"problems": {problem("p-low", "error", "low", at), problem("p-better", "improvement", "critical", at), problem("p-medium", "error", "medium", at)}})
	r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-critical", "vulnerability", "critical", at), problem("p-high", "error", "high", at)}})
	r.run(stageTask("recheck"))
	var order, verdicts []string
	for _, c := range r.model.chats {
		order = append(order, c.share()[0])
	}
	for _, v := range r.parts["recheck"].Lists["verdicts"] {
		verdicts = append(verdicts, fmt.Sprint(v["problem_id"], " ", v["verdict"]))
	}
	if want := []string{"p-critical", "p-high", "p-medium"}; !slices.Equal(order, want) {
		t.Errorf("argued %v", order)
	}
	slices.Sort(verdicts)
	if want := []string{"p-critical confirmed_by_code", "p-high unconfirmed", "p-low unconfirmed", "p-medium confirmed_by_code"}; !slices.Equal(verdicts, want) {
		t.Errorf("%v", verdicts)
	}
	if p := r.parts["recheck"]; p.Status != "partial" || p.Reason == "" || r.result["recheck"].Status != domain.TaskSucceeded || len(r.model.of("recheck")[1].texts) != maxMessages {
		t.Errorf("%+v %+v", p, r.result["recheck"])
	}
}

// TC-1713: nothing to hand out is no work, unless the stage before did not
// get to it.
func TestStageWithNothingHandedOver(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply { t.Error("a conversation about nothing"); return opencode.Reply{} })
	r.given("documents", "done", "", "", nil)
	r.run(stageTask("conformance"))
	r.given("documents", "not_done", "모델이 답하지 않았다", "모델 서버를 켠다", nil)
	first := r.parts["conformance"]
	r.run(stageTask("conformance"))
	if first.Status != "not_applicable" || r.parts["conformance"].Status != "not_done" || !strings.Contains(r.parts["conformance"].Reason, "모델이 답하지 않았다") || r.parts["conformance"].Unblock != "모델 서버를 켠다" {
		t.Errorf("%+v then %+v", first, r.parts["conformance"])
	}
}

// TC-1776: the record of a stage no conversation was held for still names the
// tool results it would have been handed.
func TestUnreadToolResultsStayNamed(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.job.AllowModelReview = false
	r.given("environment", "done", "", "", nil)
	sha, _ := newPlaces(r.job.Snapshot).sha("app/main.py")
	doc := obsdoc.Document{Analyzer: obsdoc.Analyzer{ID: "python.bandit"}, Outcome: obsdoc.Outcome{TaskStatus: domain.TaskSucceeded}, Observations: []obsdoc.Observation{
		{ID: "o1", RuleID: "B602", Category: "security", RawSeverity: ptr("HIGH"), RawConfidence: ptr("HIGH"), RawMessage: "shell=True",
			Location: &obsdoc.Location{Path: "app/main.py", StartLine: 2, StartCol: 1, EndLine: 2, EndCol: 2, ColumnUnit: "byte", BlobSHA256: sha}}}}
	putTask(t, r.h.attempt(r.job).tools, "bandit", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, doc)
	r.run(stageTask("static_analysis"))
	if d := r.docs["static_analysis"]; r.parts["static_analysis"].Status != guide.StatusNotDone || len(d.Conversations) != 0 || len(d.Findings) != 1 || d.Findings["F1"].ObservationID != "o1" {
		t.Errorf("%+v %+v", r.parts["static_analysis"], d.Findings)
	}
}

// TC-1714: a conversation that ends without ending its stage is followed up
// twice in the same session; then what it recorded decides the status.
func TestConversationThatDoesNotFinish(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		switch {
		case c.stage == "documents":
			return opencode.Reply{Text: "끝났다"}
		case len(c.texts) == 1:
			c.record("components", object{"id": "shop", "kind": "library", "path": "app", "role": "계산"})
			return opencode.Reply{Reason: "model_step_timeout", Stopped: executor.ProcessIdentity{PID: 41, StartTime: 9}}
		case len(c.texts) == 2:
			return opencode.Reply{Reason: opencode.ReasonAnswerEmpty}
		}
		for _, s := range []string{"build", "test", "app", "load"} {
			c.record("applicability", object{"stage": s, "applies": s != "load", "reason": "계산만 한다"})
		}
		return c.finish("done", "", "")
	})
	r.run(stageTask("environment"))
	r.run(stageTask("documents"))
	c := r.model.chats[0]
	if len(r.model.chats) != 2 || len(c.texts) != 3 || c.texts[1] != goOnText || c.texts[2] != goOnText || r.parts["environment"].Status != "done" {
		t.Errorf("%d conversations, %d messages, %+v", len(r.model.chats), len(c.texts), r.parts["environment"])
	}
	if s := r.result["environment"].StoppedAtLimit; len(s) != 1 || s[0].PID != 41 {
		t.Errorf("the process ended at a limit is not named: %+v", s)
	}
	d := r.docs["documents"]
	if len(r.model.chats[1].texts) != 3 || d.Conversations[0].Ended != ReasonUnfinished || d.Conversations[0].Finish != nil || r.parts["documents"].Status != "not_done" || r.result["documents"].Status != domain.TaskSucceeded {
		t.Errorf("%+v %+v", d.Conversations, r.parts["documents"])
	}
}

// TC-1813: a message cut before the model sent anything names no session, so
// the follow-up is not sent; the stage says that the model was silent, not
// that a session was lost.
func TestSilentModelIsTheReason(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		if len(c.texts) == 1 {
			return opencode.Reply{Reason: opencode.ReasonStepTimeout}
		}
		return opencode.Reply{Reason: opencode.ReasonSessionLost, Cleanup: executor.CleanupNotStarted}
	})
	r.run(stageTask("environment"))
	p, c := r.parts["environment"], r.docs["environment"].Conversations[0]
	if c.Ended != opencode.ReasonStepTimeout || c.Messages != 1 || p.Status != "not_done" || !strings.Contains(p.Reason, "아무것도 보내지 않았다") {
		t.Errorf("%+v %+v", c, p)
	}
}

// TC-1797: a stage held through an OpenCode release CODEYE was not exercised
// with says so once, however many messages it took.
func TestStageThroughAnUntestedOpenCode(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		if c.stage == "documents" {
			return opencode.Reply{Text: "끝났다", Version: opencode.TestedVersions[len(opencode.TestedVersions)-1]}
		}
		return opencode.Reply{Text: "끝났다", Version: "2.99.0"}
	})
	r.run(stageTask("environment"))
	r.run(stageTask("documents"))
	marks := func(stage string) (n int) {
		for _, l := range r.result[stage].Limitations {
			if l == opencode.LimVersionUntested {
				n++
			}
		}
		return n
	}
	if marks("environment") != 1 || marks("documents") != 0 || len(r.model.chats[0].texts) < 2 {
		t.Errorf("%v, %v after %d messages", r.result["environment"].Limitations, r.result["documents"].Limitations, len(r.model.chats[0].texts))
	}
}

// TC-1714, A197: a conversation that asked for something outside the
// platform's tools is not followed up and none of its records stay; the
// other shares of the stage go on.
func TestForeignRequestVoidsTheConversation(t *testing.T) {
	r := newRig(t, testBase(), Limits{Batch: 1}, func(c *chat) opencode.Reply {
		reviewAll(c)
		if c.n == 1 {
			c.record("problems", problem("review-made-up", "error", "high", object{"locations": []string{"app/main.py:4"}}))
			c.finish("done", "", "")
			return opencode.Reply{Reason: "policy_blocked"}
		}
		if strings.Contains(c.texts[0], "review-made-up") {
			t.Error("a voided problem was handed on")
		}
		return c.finish("done", "", "")
	})
	r.given("checklist", "done", "", "", map[string][]object{"items": items(2)})
	r.run(stageTask("code_review"))
	p, d := r.parts["code_review"], r.docs["code_review"]
	if len(r.model.chats) != 2 || len(r.model.chats[0].texts) != 1 || len(p.Lists["problems"]) != 0 || len(p.Lists["checks"]) != 2 || p.Status != "partial" {
		t.Errorf("%d conversations, %+v", len(r.model.chats), p)
	}
	if c := d.Conversations[0]; !c.Discarded || c.Ended != "policy_blocked" || c.Records != 0 || c.Finish != nil {
		t.Errorf("%+v", c)
	}
}

// TC-1714: a provider that answered before and went away gets one wait per
// conversation; after three such conversations in a row, or when it refuses
// the key, the stages left end at once with that reason.
func TestProviderThatWentAway(t *testing.T) {
	down := true
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		if down || len(c.texts) == 1 {
			return opencode.Reply{Reason: "model_unavailable"}
		}
		if !strings.Contains(c.texts[1], "이 단계가 남기는 목록의 양식") {
			t.Error("a message nobody read is not sent again")
		}
		return analyse(c)
	})
	down = false
	r.run(stageTask("environment"))
	if r.parts["environment"].Status != "done" || r.docs["environment"].Conversations[0].Messages != 1 {
		t.Errorf("after the wait: %+v %+v", r.parts["environment"], r.docs["environment"].Conversations)
	}
	down = true
	for _, s := range []string{"documents", "build", "static_analysis", "structure", "checklist"} {
		r.run(stageTask(s))
	}
	if n := len(r.model.chats); n != 4 {
		t.Errorf("%d conversations", n)
	}
	for _, c := range r.model.chats[1:] {
		if len(c.texts) != 2 {
			t.Errorf("%s: %d messages, want one before the wait and one after it", c.stage, len(c.texts))
		}
	}
	if got := r.result["documents"]; got.Status != domain.TaskFailed || got.Reason != "model_unavailable" || r.docs["documents"].Condition != "" {
		t.Errorf("%+v", got)
	}
	if d := r.docs["checklist"]; d.Condition != "model_unavailable" || r.parts["checklist"].Status != "not_done" || r.parts["checklist"].Unblock == "" || r.result["checklist"].Status != domain.TaskFailed {
		t.Errorf("%+v %+v", d, r.parts["checklist"])
	}

	r = newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply { return opencode.Reply{Reason: opencode.ReasonAuthFailed} })
	r.run(stageTask("environment"))
	r.run(stageTask("documents"))
	if len(r.model.chats) != 1 || len(r.model.chats[0].texts) != 1 || r.docs["documents"].Condition != opencode.ReasonAuthFailed {
		t.Errorf("a refused key was tried again: %d conversations", len(r.model.chats))
	}
}

// TC-1714: a provider that never answered is waited for once in the whole
// attempt. Every later stage still asks it, once, so the first answer brings
// the analysis and its waits back.
func TestProviderThatNeverAnswered(t *testing.T) {
	const pause = 300 * time.Millisecond
	back := ""
	r := newRig(t, testBase(), Limits{Hold: pause}, func(c *chat) opencode.Reply {
		if c.stage != back {
			return opencode.Reply{Reason: "model_unavailable"}
		}
		return analyse(c)
	})
	messages := func() (n []int) {
		for _, c := range r.model.chats {
			n = append(n, len(c.texts))
		}
		return n
	}
	begun := time.Now()
	for _, s := range []string{"environment", "documents", "build", "static_analysis", "structure"} {
		r.run(stageTask(s))
		if p, got := r.parts[s], r.result[s]; p.Status != "not_done" || !strings.Contains(p.Reason, "모델이 답하지 않았다") || p.Unblock == "" || got.Status != domain.TaskFailed || got.Reason != "model_unavailable" {
			t.Errorf("%s: %+v, task %+v", s, p, got)
		}
	}
	if got := messages(); !slices.Equal(got, []int{2, 1, 1, 1, 1}) {
		t.Errorf("messages of each conversation: %v", got)
	}
	if took := time.Since(begun); took < pause {
		t.Errorf("the first conversation did not wait: %s", took)
	}
	back = "checklist"
	r.run(stageTask("checklist"))
	if p := r.parts["checklist"]; p.Status != "done" {
		t.Errorf("the provider is back: %+v", p)
	}
	back = ""
	r.run(stageTask("test"))
	if got := messages()[5:]; len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 2 {
		t.Errorf("after an answer a conversation waits again: %v", got)
	}
}

// TC-1714: past the time limit of a conversation or of the attempt nothing
// more is sent; what was recorded stays.
func TestTimeLimits(t *testing.T) {
	r := newRig(t, testBase(), Limits{Conversation: shortestMessage + 200*time.Millisecond, Batch: 1}, func(c *chat) opencode.Reply {
		if c.now.Timeout <= 0 || c.now.Timeout > shortestMessage+200*time.Millisecond {
			t.Errorf("a message of %s", c.now.Timeout)
		}
		review(c, c.share()[0], "errors", "clear", nil)
		time.Sleep(300 * time.Millisecond)
		return opencode.Reply{Reason: "model_timeout"}
	})
	r.given("checklist", "done", "", "", map[string][]object{"items": items(1)})
	r.run(stageTask("code_review"))
	if p := r.parts["code_review"]; len(r.model.chats[0].texts) != 1 || r.docs["code_review"].Conversations[0].Ended != ReasonTimeout || p.Status != "partial" || len(p.Lists["checks"]) != 1 || !strings.Contains(p.Reason, "정한 시간") {
		t.Errorf("%+v %+v", p, r.docs["code_review"].Conversations)
	}

	r = newRig(t, testBase(), Limits{Attempt: time.Second}, func(c *chat) opencode.Reply { t.Error("no time is left"); return opencode.Reply{} })
	r.run(stageTask("environment"))
	if r.docs["environment"].Condition != ReasonTimeUsed || r.result["environment"].Status != domain.TaskBudgetExhausted || r.parts["environment"].Status != "not_done" {
		t.Errorf("%+v", r.result["environment"])
	}
}

// TC-1812: the recheck leaves the summary its time. The problems it did not
// get to stay unconfirmed.
func TestRecheckLeavesTimeForTheSummary(t *testing.T) {
	closed := false
	// A minute is left: of it the recheck keeps 48 seconds for the summary.
	r := newRig(t, testBase(), Limits{Attempt: 25*time.Minute + 36*time.Second}, func(c *chat) opencode.Reply {
		closed = c.stage == "summary"
		if !closed {
			t.Error("a problem was argued again in the summary's time")
		}
		return c.finish("not_done", "모의", "모의")
	})
	at := object{"locations": []string{"app/main.py:4"}}
	r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-high", "error", "high", at)}})
	r.h.now.deadline = time.Now().Add(time.Minute)
	r.run(stageTask("recheck"))
	if p := r.parts["recheck"]; p.Status != "partial" && p.Status != "not_done" || !strings.Contains(p.Reason, "시간") || len(p.Lists["verdicts"]) != 1 || p.Lists["verdicts"][0]["verdict"] != "unconfirmed" {
		t.Errorf("%+v", p)
	}
	r.run(stageTask("summary"))
	if !closed {
		t.Errorf("the summary had no turn: %+v", r.parts["summary"])
	}
}

// TC-1714: after a cleanup nobody could confirm no later stage starts
// anything.
func TestNothingStartsAfterAnUnconfirmedCleanup(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		analyse(c)
		return opencode.Reply{Reason: "recovery_required", Cleanup: executor.CleanupUncertain}
	})
	r.run(stageTask("environment"))
	r.run(stageTask("documents"))
	if got := r.result["environment"]; got.Status != domain.TaskFailed || got.Reason != "recovery_required" || r.parts["environment"].Status != "partial" || len(r.parts["environment"].Lists["components"]) != 1 {
		t.Errorf("%+v %+v", got, r.parts["environment"])
	}
	if len(r.model.chats) != 1 || r.docs["documents"].Condition != ReasonStopped {
		t.Errorf("%d conversations, %s", len(r.model.chats), r.docs["documents"].Condition)
	}
}

// TC-1716: a cancelled stage leaves nothing, and no stage after it starts.
func TestCancelledStage(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	r := newRig(t, testBase(), Limits{Batch: 1}, func(c *chat) opencode.Reply {
		cancel()
		return opencode.Reply{Reason: "cancelled"}
	})
	r.given("checklist", "done", "", "", map[string][]object{"items": items(3)})
	for _, s := range []string{"code_review", "conformance"} {
		if got := r.h.Run(ctx, r.job, stageTask(s), nil); got.Status != domain.TaskCancelled || len(got.Artifacts) != 0 {
			t.Errorf("%s: %+v", s, got)
		}
	}
	if len(r.model.chats) != 1 || len(r.model.chats[0].texts) != 1 {
		t.Errorf("%d conversations", len(r.model.chats))
	}
}

// TC-1715: what the secrets analysis found is kept from the model's reading,
// given to the spaces for their outputs, masked in the prompt, the records
// and the last word, and refused as a name.
func TestFoundSecretsReachEveryGate(t *testing.T) {
	secret := "tulip" + "-0419-" + "harbour"
	r := newRig(t, testBase(), Limits{}, nil)
	files := map[string]string{"app/main.py": "a\nb\n", "app/settings.py": "import os\nPASSWORD = \"" + secret + "\"\n"}
	job := testSnapshot(t, files)
	r.job.Snapshot = job
	r.job.Scratch = filepath.Join(t.TempDir(), "scratch")
	if err := os.MkdirAll(r.job.Scratch, 0o700); err != nil {
		t.Fatal(err)
	}
	sha, _ := newPlaces(job).sha("app/settings.py")
	doc := obsdoc.Document{Analyzer: obsdoc.Analyzer{ID: "secrets.gitleaks", Purpose: obsdoc.PurposeSecrets}, Outcome: obsdoc.Outcome{TaskStatus: domain.TaskSucceeded}, Parse: obsdoc.Parse{OK: true},
		Observations: []obsdoc.Observation{{ID: "o1", RuleID: "generic", Location: &obsdoc.Location{Path: "app/settings.py", StartLine: 2, StartCol: 1, EndLine: 2, EndCol: 5, ColumnUnit: "byte", BlobSHA256: sha}}}}
	artifact := filepath.Join(t.TempDir(), "observations.json")
	if err := os.WriteFile(artifact, []byte(mustJSON(t, doc)), 0o600); err != nil {
		t.Fatal(err)
	}
	r.h.cfg.Base.(*fakeBase).run = func(key string) analysis.TaskResult {
		if key != "gitleaks" {
			return analysis.TaskResult{Status: domain.TaskSucceeded}
		}
		return analysis.TaskResult{Status: domain.TaskSucceeded, Artifacts: []analysis.ArtifactFile{{Path: artifact, Role: "observations", MediaType: analysis.MediaObservations}}}
	}
	r.model.lenient = true
	r.model.turn = func(c *chat) opencode.Reply {
		if strings.Contains(c.texts[0], secret) {
			t.Errorf("%s: the value is in the prompt", c.stage)
		}
		if text, refused := c.try("read_file", object{"path": "app/settings.py"}); !refused || strings.Contains(text, secret) {
			t.Errorf("%s reads the file: %s", c.stage, text)
		}
		switch c.stage {
		case "environment":
			for field, e := range map[string]object{"id": {"id": secret, "kind": "library", "path": "app", "role": "계산"}, "path": {"id": "shop", "kind": "library", "path": "app/" + secret, "role": "계산"}} {
				if text, refused := c.try("record", object{"list": "components", "entry": e}); !refused || strings.Contains(text, secret) || !strings.Contains(text, field) {
					t.Errorf("%s: %s", field, text)
				}
			}
			c.record("components", object{"id": "shop", "kind": "library", "path": "app", "role": "값 " + secret + "를 쓴다"})
			return c.finish("partial", "값 "+secret+"가 든 파일을 열지 못했다", "")
		case "build":
			c.use("run", object{"command": "true", "purpose": "본다"})
		case "summary":
			c.record("texts", object{"item": "overview", "text": "비밀번호 " + secret})
		}
		return c.finish("partial", "여기까지", "")
	}
	r.all()
	if len(r.asked) != 1 || !slices.Contains(r.asked[0].Secrets, secret) {
		t.Errorf("the spaces are not told of the value: %d requests", len(r.asked))
	}
	for id, d := range r.docs {
		if strings.Contains(mustJSON(t, d), secret) {
			t.Errorf("%s: the value is in the record", id)
		}
		if slices.Contains(d.Limitations, LimNotScreened) {
			t.Errorf("%s: a complete secrets analysis is not taken as one", id)
		}
	}
	if p := r.parts["environment"]; p.Reason != "값 [REDACTED]가 든 파일을 열지 못했다" || p.Lists["components"][0]["role"] != "값 [REDACTED]를 쓴다" {
		t.Errorf("%+v", p)
	}
	if b, err := os.ReadFile(filepath.Join(r.job.Scratch, "stages", "summary", "records.json")); err != nil || strings.Contains(string(b), secret) || !strings.Contains(string(b), "[REDACTED]") {
		t.Errorf("the saved records: %s %v", b, err)
	}
	if got := r.parts["static_analysis"].Lists["tools"]; r.docs["static_analysis"].Conversations == nil || len(got) != 0 && got[0]["name"] == "" {
		t.Errorf("%v", got)
	}
}
