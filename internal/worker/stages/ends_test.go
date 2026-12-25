package stages

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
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
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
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
// severe first and the ones for improvement last, up to the limit. What was not
// reached, or was left without a verdict, is unconfirmed and happens as often
// as it was found to.
func TestProblemsAreArguedAgainOneByOne(t *testing.T) {
	r := newRig(t, testBase(), Limits{Problems: 3}, func(c *chat) opencode.Reply {
		id := c.share()[0]
		if len(c.share()) != 1 || !strings.Contains(c.texts[0], "수량이 0보다 작을 때") {
			c.model.t.Errorf("handed %v", c.share())
		}
		if id == "p-high" {
			return opencode.Reply{Text: "모르겠다"}
		}
		if _, refused := c.try("record", object{"list": "verdicts", "entry": object{"problem_id": "p-low", "verdict": "unconfirmed", "occurs": "usual", "reason": "남의 것"}}); !refused {
			c.model.t.Error("a verdict on another conversation's problem was kept")
		}
		c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "그대로다", "locations": []string{"app/main.py:4"}, "broken_promise": "", "user_harm": "손해"})
		return c.finish("done", "", "")
	})
	at := object{"locations": []string{"app/main.py:4"}}
	r.given("static_analysis", "done", "", "", map[string][]object{"problems": {problem("p-low", "error", "low", at), problem("p-better", "improvement", "medium", object{"locations": []string{"app/main.py:4"}, "occurs": "none"}), problem("p-medium", "error", "medium", at)}})
	r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-critical", "vulnerability", "critical", at), problem("p-high", "error", "high", at)}})
	r.run(stageTask("recheck"))
	var order, verdicts []string
	for _, c := range r.model.chats {
		order = append(order, c.share()[0])
	}
	for _, v := range r.parts["recheck"].Lists["verdicts"] {
		verdicts = append(verdicts, fmt.Sprint(v["problem_id"], " ", v["verdict"], " ", v["occurs"]))
	}
	if want := []string{"p-critical", "p-high", "p-medium"}; !slices.Equal(order, want) {
		t.Errorf("argued %v", order)
	}
	slices.Sort(verdicts)
	if want := []string{"p-better unconfirmed none", "p-critical confirmed_by_code usual", "p-high unconfirmed usual", "p-low unconfirmed usual", "p-medium confirmed_by_code usual"}; !slices.Equal(verdicts, want) {
		t.Errorf("%v", verdicts)
	}
	if p := r.parts["recheck"]; p.Status != "partial" || p.Reason == "" || r.result["recheck"].Status != domain.TaskSucceeded || len(r.model.of("recheck")[1].texts) != maxMessages {
		t.Errorf("%+v %+v", p, r.result["recheck"])
	}
}

// TC-1822: a problem left without a verdict because its conversation was cut
// off is told by the stage, also when another conversation called its own
// problem done in part: the stage did not end as a model said.
func TestCutRecheckIsNotTheModelsWord(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		id := c.share()[0]
		if id == "p-low" {
			return opencode.Reply{Text: "모르겠다"}
		}
		c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "그대로다", "locations": []string{"app/main.py:4"}, "broken_promise": "", "user_harm": "손해"})
		return c.finish("partial", "실행해 보지 못했다", "앱을 띄운다")
	})
	at := object{"locations": []string{"app/main.py:4"}}
	r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-high", "error", "high", at), problem("p-low", "error", "low", at)}})
	r.run(stageTask("recheck"))
	p, d := r.parts["recheck"], r.docs["recheck"]
	if len(d.Conversations) != 2 || d.Conversations[1].Ended != ReasonUnfinished {
		t.Fatalf("%+v", d.Conversations)
	}
	if p.Status != "partial" || d.Why != guide.WhyIncomplete || !strings.Contains(p.Reason, "문제 1개는 다시 따지지 못해") || !strings.Contains(p.Reason, "실행해 보지 못했다") || p.Unblock != "앱을 띄운다" {
		t.Errorf("%s %+v", d.Why, p)
	}
}

// TC-1824: a recheck that left nothing but the problems over the limit says
// so by a rule of its own. With a conversation cut off as well it does not.
func TestProblemsOverTheLimitHaveTheirOwnRule(t *testing.T) {
	at := object{"locations": []string{"app/main.py:4"}}
	for _, c := range []struct {
		limit  int
		why    string
		reason string
	}{
		{1, guide.WhyOverLimit, "문제 2개는 다시 따지지 못해"},
		{2, guide.WhyIncomplete, "문제 2개는 다시 따지지 못해"},
	} {
		r := newRig(t, testBase(), Limits{Problems: c.limit}, func(c *chat) opencode.Reply {
			id := c.share()[0]
			if id == "p-medium" {
				return opencode.Reply{Text: "모르겠다"}
			}
			c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "그대로다", "locations": []string{"app/main.py:4"}, "broken_promise": "", "user_harm": "손해"})
			return c.finish("done", "", "")
		})
		r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-high", "error", "high", at), problem("p-medium", "error", "medium", at), problem("p-low", "error", "low", at)}})
		r.run(stageTask("recheck"))
		p, d := r.parts["recheck"], r.docs["recheck"]
		if len(d.Conversations) != c.limit || p.Status != "partial" || d.Why != c.why || !strings.Contains(p.Reason, c.reason) || p.Unblock != "볼 범위를 좁혀 다시 분석한다" {
			t.Errorf("limit %d: %s %+v, %d conversations", c.limit, d.Why, p, len(d.Conversations))
		}
	}
}

// TC-1868: a hundred problems are argued again in one analysis. Of a hundred
// and one the least severe is left, wherever it stands in the lists.
func TestTheHundredMostSevereProblemsAreArguedAgain(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		c.record("verdicts", object{"problem_id": c.share()[0], "verdict": "confirmed_by_code", "occurs": "usual", "reason": "그대로다", "locations": []string{"app/main.py:4"}, "broken_promise": "", "user_harm": "손해"})
		return c.finish("done", "", "")
	})
	at := object{"locations": []string{"app/main.py:4"}}
	all := []object{problem("p-least", "error", "low", at)}
	for i := range 100 {
		all = append(all, problem(fmt.Sprintf("p-%03d", i), "error", "medium", at))
	}
	r.given("code_review", "done", "", "", map[string][]object{"problems": all})
	r.run(stageTask("recheck"))
	p, d := r.parts["recheck"], r.docs["recheck"]
	var left []string
	for _, v := range p.Lists["verdicts"] {
		if v["verdict"] == "unconfirmed" {
			left = append(left, fmt.Sprint(v["problem_id"], ": ", v["reason"]))
		}
	}
	if len(d.Conversations) != 100 || len(p.Lists["verdicts"]) != 101 || !slices.Equal(left, []string{"p-least: 한 분석에서 다시 따지는 100개를 넘었다"}) || d.Why != guide.WhyOverLimit {
		t.Errorf("%d conversations, %s, left %v", len(d.Conversations), d.Why, left)
	}
}

// TC-1869: a recheck that runs out of time leaves the least severe problems,
// and the summary still gets its turn.
func TestRecheckOutOfTimeLeavesTheLeastSevere(t *testing.T) {
	// The recheck keeps a minute of 32 for the summary, and a conversation
	// needs shortestMessage: from end on it opens none.
	limits := Limits{Attempt: 32 * time.Minute}
	var end time.Time
	summed := false
	r := newRig(t, testBase(), limits, func(c *chat) opencode.Reply {
		if c.stage == "summary" {
			summed = true
			return c.finish("not_done", "모의", "모의")
		}
		id := c.share()[0]
		c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "그대로다", "locations": []string{"app/main.py:4"}, "broken_promise": "", "user_harm": "손해"})
		if id == "p-high" {
			time.Sleep(time.Until(end))
		}
		return c.finish("done", "", "")
	})
	at := object{"locations": []string{"app/main.py:4"}}
	r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-low", "error", "low", at), problem("p-high", "error", "high", at), problem("p-medium", "error", "medium", at), problem("p-critical", "error", "critical", at)}})
	// The first two conversations start within four seconds on a slow machine
	// too.
	end = time.Now().Add(4 * time.Second)
	r.h.now.deadline = end.Add(limits.closing() + shortestMessage)
	r.run(stageTask("recheck"))
	r.run(stageTask("summary"))
	p, d := r.parts["recheck"], r.docs["recheck"]
	verdicts := map[string]string{}
	for _, v := range p.Lists["verdicts"] {
		verdicts[fmt.Sprint(v["problem_id"])] = fmt.Sprint(v["verdict"])
	}
	if want := map[string]string{"p-critical": "confirmed_by_code", "p-high": "confirmed_by_code", "p-medium": "unconfirmed", "p-low": "unconfirmed"}; !maps.Equal(verdicts, want) || len(d.Conversations) != 2 {
		t.Errorf("%d conversations, %v", len(d.Conversations), verdicts)
	}
	// The recheck itself used the time up, not a stage before it.
	if last := p.Lists["verdicts"][3]; p.Status != "partial" || d.Why != guide.WhyIncomplete || !strings.Contains(p.Reason, "문제 2개는 다시 따지지 못해") || last["reason"] != "이 분석의 전체 시간 한도를 다 썼다" {
		t.Errorf("%s %+v", d.Why, p)
	}
	if !summed {
		t.Errorf("the summary had no turn: %+v", r.parts["summary"])
	}
}

// TC-1713: nothing to hand out is no work, unless the stage before did not
// get to it.
func TestStageWithNothingHandedOver(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply { t.Error("a conversation about nothing"); return opencode.Reply{} })
	r.given("documents", "done", "", "", nil)
	r.run(stageTask("conformance"))
	// Without a checklist nothing is used either.
	r.given("checklist", "not_done", "모델이 답하지 않았다", "모델 서버를 켠다", nil)
	r.run(stageTask("app"))
	if p := r.parts["app"]; p.Status != "not_done" || !strings.Contains(p.Reason, "모델이 답하지 않았다") || p.Unblock != "모델 서버를 켠다" {
		t.Errorf("%+v", p)
	}
	r.given("documents", "not_done", "모델이 답하지 않았다", "모델 서버를 켠다", nil)
	first := r.parts["conformance"]
	r.run(stageTask("conformance"))
	if first.Status != "not_applicable" || r.parts["conformance"].Status != "not_done" || !strings.Contains(r.parts["conformance"].Reason, "모델이 답하지 않았다") || r.parts["conformance"].Unblock != "모델 서버를 켠다" {
		t.Errorf("%+v then %+v", first, r.parts["conformance"])
	}
}

func tried(c *chat, id, result, note string) {
	e := object{"id": "use-" + id, "checklist_id": id, "result": result}
	if note != "" {
		e["note"] = note
	}
	if result != "not_tried" {
		line := c.use("run", object{"command": "curl " + id, "purpose": "써 본다"})
		number, _, _ := strings.Cut(strings.TrimLeft(line, "[ "), " ")
		e["evidence"], e["action"], e["expected"], e["actual"] = []string{strings.Trim(number, "]:,.")}, "보낸다", "받는다", "받았다"
	}
	c.record("checks", e)
}

// TC-1816: a conversation told that its done leaves items open, and that
// then calls them all not tried, is sent back once more with each reason it
// gave. What it tries then replaces the record. The second partial is taken,
// and the stage is done in part for what is left.
func TestUntriedItemsAreSentBack(t *testing.T) {
	say := func(c *chat, status string) (string, bool) {
		return c.try("finish", object{"status": status, "reason": "원격 저장소가 없다"})
	}
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		tried(c, "item-a", "pass", "")
		text, refused := say(c, "done")
		if !refused || !strings.Contains(text, "써 보지 않은 점검 항목: item-b, item-c, item-d. 해 보지 않고 not_tried로만 적지 않는다") || strings.Contains(text, "not_tried로 적은 것") {
			t.Errorf("%v %s", refused, text)
		}
		for id, why := range map[string]string{"item-b": "원격 저장소가 없는 시험 프로젝트라", "item-c": "macOS에서만 된다", "item-d": strings.Repeat("길", maxWhy+1)} {
			tried(c, id, "not_tried", why)
		}
		text, refused = say(c, "partial")
		for _, want := range []string{"use-item-b: 원격 저장소가 없는 시험 프로젝트라", "use-item-c: macOS에서만 된다", "use-item-d: " + strings.Repeat("길", maxWhy) + "...", "만들어서 해 본다", "같은 id로 다시 기록하면 바뀐다"} {
			if !refused || !strings.Contains(text, want) || strings.Contains(text, "해 보지 않고") {
				t.Errorf("%v, nothing of %q in %s", refused, want, text)
			}
		}
		tried(c, "item-b", "pass", "")
		tried(c, "item-d", "pass", "")
		if text, refused = say(c, "partial"); refused {
			t.Errorf("the second partial: %s", text)
		}
		return opencode.Reply{Text: "끝"}
	})
	r.given("checklist", "done", "", "", map[string][]object{"items": items(4)})
	r.run(stageTask("app"))
	p := r.parts["app"]
	if p.Status != "partial" || p.Reason != "원격 저장소가 없다" || len(p.Lists["checks"]) != 4 || len(r.model.chats) != 1 {
		t.Errorf("%d conversations, %+v", len(r.model.chats), p)
	}
	left := 0
	for _, e := range p.Lists["checks"] {
		if e["result"] == "not_tried" {
			left++
		}
	}
	if left != 1 {
		t.Errorf("%d left: %+v", left, p.Lists["checks"])
	}
}

// suite runs a command and records it as a run of the project's tests.
func suite(c *chat, line, name, result, note string) {
	number, _, _ := strings.Cut(strings.TrimLeft(c.use("run", object{"command": line, "purpose": "테스트를 돌린다"}), "[ "), " ")
	e := object{"command_id": strings.Trim(number, "]:,."), "name": name, "result": result}
	if note != "" {
		e["note"] = note
	}
	c.record("suites", e)
}

// TC-1866: a conversation that ends its part with tests it could not run is
// asked for them once, called done or partial. A run under the same name makes
// up for them; left as they are, the stage is done in part. The conversation
// that has nothing to do with them is taken at its word.
func TestTestsThatCouldNotRunAreSentBackToTheirConversation(t *testing.T) {
	for _, x := range []struct {
		name string
		// said is how the first conversation ends, rerun the result it
		// records when it is sent back, "" for none.
		said, rerun         string
		status, why, reason string
	}{
		{"done, then run", "done", "fail", "done", guide.WhyModel, ""},
		{"partial, then run", "partial", "pass", "done", guide.WhyModel, ""},
		{"done and left", "done", "", "partial", guide.WhyNotRun, "돌리지 못한 테스트: pytest 전체"},
		{"partial and left", "partial", "", "partial", guide.WhyModel, "PostgreSQL이 없다"},
	} {
		r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
			if c.n == 1 {
				suite(c, "pytest", "pytest 전체", "could_not_run", "PostgreSQL이 없어 시작하지 못했다")
			}
			for _, id := range c.share() {
				c.record("checks", object{"checklist_id": id, "result": "no_test", "note": "없다"})
			}
			if c.n == 1 {
				text, refused := c.try("finish", object{"status": x.said, "reason": "PostgreSQL이 없다"})
				if !refused || !strings.Contains(text, "- pytest 전체(C1): PostgreSQL이 없어 시작하지 못했다") || !strings.Contains(text, "같은 name으로 적는다") || strings.Contains(text, "결과가 없는") {
					t.Errorf("%s: %v %s", x.name, refused, text)
				}
				if x.rerun != "" {
					suite(c, "pytest --db sqlite", "pytest 전체", x.rerun, "SQLite로 돌렸다")
				}
				return c.finish(x.said, "PostgreSQL이 없다", "")
			}
			return c.finish("done", "", "")
		})
		r.given("checklist", "done", "", "", map[string][]object{"items": items(8)})
		r.run(stageTask("test"))
		p, d := r.parts["test"], r.docs["test"]
		if p.Status != x.status || d.Why != x.why || p.Reason != x.reason || len(d.Conversations) != 2 {
			t.Errorf("%s: %d conversations, %s, %+v", x.name, len(d.Conversations), d.Why, p)
		}
	}
}

// TC-1821: a screen used without a picture of it is asked for once, with a
// done as with a partial. Without a browser nothing is asked.
func TestPictureOfAScreenIsAskedForOnce(t *testing.T) {
	for _, browser := range []bool{true, false} {
		sent := 0
		r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
			tried(c, "item-a", "pass", "")
			tried(c, "item-b", "pass", "")
			for range 3 {
				text, refused := c.try("finish", object{"status": "done"})
				if !refused {
					break
				}
				if sent++; !strings.Contains(text, "저장한 화면이 없는 화면 항목: item-a. 브라우저로") || strings.Contains(text, "써 보지 않은") {
					t.Errorf("%s", text)
				}
			}
			return opencode.Reply{Text: "끝"}
		})
		r.spaces.blind = !browser
		all := items(2)
		all[0]["kind"] = "screen"
		r.given("checklist", "done", "", "", map[string][]object{"items": all})
		r.run(stageTask("app"))
		if want := map[bool]int{true: 1}[browser]; sent != want || r.parts["app"].Status != "done" {
			t.Errorf("browser %v: sent back %d times, %+v", browser, sent, r.parts["app"])
		}
	}
}

// TC-1818: the app stage works through its items in conversations of ten.
// Each says which one it is, starts the app anew, is told what the ones
// before it recorded and may take only its own items; every item of the
// stage is tried.
func TestAppStageGoesThroughEveryItem(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		if c.n == 2 {
			if text, refused := c.try("record", object{"list": "checks", "entry": object{"id": "x", "checklist_id": "item-a", "result": "not_tried", "note": "까닭"}}); !refused || !strings.Contains(text, "이 대화의 몫이 아니다") {
				t.Errorf("%s", text)
			}
			if !strings.Contains(c.texts[0], `"id":"use-item-j"`) {
				t.Error("not told of the earlier conversation's checks")
			}
		}
		return analyse(c)
	})
	all := items(12)
	all[3]["kind"] = "risky_code"
	r.given("checklist", "done", "", "", map[string][]object{"items": all})
	r.run(stageTask("app"))
	p, d := r.parts["app"], r.docs["app"]
	if p.Status != "done" || len(p.Lists["checks"]) != 12 || !slices.Equal(r.told["app"], []string{"1/2", "2/2"}) {
		t.Errorf("told %v, %+v", r.told, p)
	}
	if len(d.Conversations) != 2 || len(d.Conversations[0].Share) != 11 || len(d.Conversations[1].Share) != 1 {
		t.Errorf("%+v", d.Conversations)
	}
	var names []string
	apps := 0
	for _, c := range d.Commands {
		if c.Screen != nil {
			names = append(names, c.Screen.Name)
		}
		if c.Kind == string(space.KindApp) {
			apps++
		}
	}
	// Both conversations called their picture orders, and each check has its own.
	if e := p.Lists["checks"]; e[0]["screenshot"] != "orders" || e[11]["screenshot"] != "orders-2" {
		t.Errorf("%v and %v", e[0], e[11])
	}
	if !slices.Equal(names, []string{"orders", "orders-2"}) || apps != 2 || len(r.spaces.opened) != 2 || !r.spaces.opened[1].KeepDatabase {
		t.Errorf("screens %v, %d apps, %+v", names, apps, r.spaces.opened)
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

// TC-1699, TC-1714: if a first message ran without its tools but the list
// arrived before exit, the same conversation can continue within its cap.
func TestConversationWithALateToolList(t *testing.T) {
	for _, tc := range []struct {
		name     string
		listed   bool
		session  string
		messages int
	}{
		{"late", true, "ses_1", 2},
		{"unavailable", false, "ses_1", 1},
		{"no session", true, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				if len(c.texts) == 1 {
					if tc.listed && len(c.tools()) == 0 {
						t.Fatal("missing tools")
					}
					return opencode.Reply{Reason: opencode.ReasonExplorationUnavailable, SessionID: tc.session, StepDone: true}
				}
				c.record("components", object{"id": "shop", "kind": "library", "path": "app", "role": "계산"})
				for _, s := range []string{"build", "test", "app", "load"} {
					c.record("applicability", object{"stage": s, "applies": s != "load", "reason": "계산만 한다"})
				}
				return c.finish("done", "", "")
			})
			r.run(stageTask("environment"))
			c := r.model.chats[0]
			if len(r.model.chats) != 1 || len(c.texts) != tc.messages {
				t.Fatalf("chats %d, messages %d", len(r.model.chats), len(c.texts))
			}
			run := r.docs["environment"].Conversations[0]
			if tc.messages == 2 {
				if c.texts[1] != goOnText || run.Messages != 2 || r.parts["environment"].Status != "done" {
					t.Fatalf("follow-up: %+v", run)
				}
			} else if run.Ended != opencode.ReasonExplorationUnavailable || r.parts["environment"].Status == "done" {
				t.Fatalf("lost the reason: %+v", run)
			}
		})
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

// TC-1873: each text of the summary is sent back for its words once, also for
// the number of a command an earlier stage ran. A model that leaves it at that
// has written it: the stage is done and the report has a text.
func TestSummaryIsDoneWithTextsNotWrittenAgain(t *testing.T) {
	items := []string{"overview", "error", "vulnerability", "implementation", "doc_gap", "improvement", "not_done"}
	const said = "빌드(C1)는 했고 앱 실행·QA는 partial이다"
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		if c.stage != "summary" {
			return analyse(c)
		}
		for _, item := range items {
			text, refused := c.try("record", object{"list": "texts", "entry": object{"item": item, "text": said}})
			if !refused || !strings.Contains(text, "form_words") || !strings.Contains(text, "- partial: 일부만 함\n- C1: 번호 대신 그 명령으로 한 일\n") {
				t.Errorf("%s: %s", item, text)
			}
		}
		c.record("texts", object{"item": "overview", "text": "빌드는 했고 앱 실행·QA는 일부만 했다"})
		return c.finish("done", "", "")
	})
	for _, s := range []string{"environment", "documents", "build", "summary"} {
		r.run(stageTask(s))
	}
	p, calls := r.parts["summary"], r.docs["summary"].Conversations[0].Tools["record"]
	if p.Status != "done" || len(p.Lists["texts"]) != len(items) || calls.Count != 8 || calls.Refused != 7 {
		t.Fatalf("%+v, %+v", p, calls)
	}
	for i, e := range p.Lists["texts"] {
		if want := map[bool]string{true: "빌드는 했고 앱 실행·QA는 일부만 했다", false: said}[i == 0]; e["item"] != items[i] || e["text"] != want {
			t.Errorf("%v", e)
		}
	}
}

// TC-1874: a finish sent back for its words alone does not keep the stage from
// ending. Whatever becomes of the conversation, it ended as it said, and it is
// neither asked again nor waited for.
func TestFinishSentBackForItsWordsCounts(t *testing.T) {
	const first = "문서 둘은 not_tried다"
	for _, x := range []struct {
		name   string
		then   func(c *chat) opencode.Reply
		reason string
	}{
		{"written again", func(c *chat) opencode.Reply { return c.finish("partial", "문서 둘을 읽지 못했다", "") }, "문서 둘을 읽지 못했다"},
		{"the same again", func(c *chat) opencode.Reply { return c.finish("partial", first, "") }, first},
		{"no more said", func(c *chat) opencode.Reply { return opencode.Reply{Text: "알겠다"} }, first},
		{"no reason the second time", func(c *chat) opencode.Reply {
			c.try("finish", object{"status": "partial"})
			return opencode.Reply{Text: "끝"}
		}, first},
		{"out of time", func(c *chat) opencode.Reply { return opencode.Reply{Reason: "model_timeout"} }, first},
		{"provider gone", func(c *chat) opencode.Reply { return opencode.Reply{Reason: "model_unavailable"} }, first},
	} {
		r := newRig(t, testBase(), Limits{Hold: time.Hour}, func(c *chat) opencode.Reply {
			c.record("files", object{"path": "app/main.py", "result": "read", "note": "읽었다"})
			if text, refused := c.try("finish", object{"status": "partial", "reason": first}); !refused || !strings.Contains(text, "form_words") {
				t.Errorf("%s: %s", x.name, text)
			}
			return x.then(c)
		})
		r.run(stageTask("documents"))
		p, d := r.parts["documents"], r.docs["documents"]
		if len(d.Conversations) != 1 || d.Conversations[0].Messages != 1 || d.Conversations[0].Ended != "" || d.Conversations[0].Finish == nil || d.Why != guide.WhyModel || p.Status != "partial" || p.Reason != x.reason {
			t.Errorf("%s: %s %+v, %+v", x.name, d.Why, p, d.Conversations)
		}
	}

	// What a conversation said that asked for something outside its tools is
	// not used, sent back or not.
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		c.record("files", object{"path": "app/main.py", "result": "read", "note": "읽었다"})
		c.try("finish", object{"status": "partial", "reason": first})
		return opencode.Reply{Reason: "policy_blocked"}
	})
	r.run(stageTask("documents"))
	if p, d := r.parts["documents"], r.docs["documents"]; d.Conversations[0].Finish != nil || d.Why != guide.WhyCut || p.Status != "not_done" || strings.Contains(p.Reason, first) {
		t.Errorf("%s %+v", d.Why, p)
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

// TC-1822: a stage whose last shares had no conversation for want of time was
// cut off, whatever the conversations before said of their own shares.
func TestSharesWithoutTimeCutTheStage(t *testing.T) {
	// The first conversation starts within two seconds on a slow machine too.
	end := time.Now().Add(2 * time.Second)
	r := newRig(t, testBase(), Limits{Batch: 1}, func(c *chat) opencode.Reply {
		review(c, c.share()[0], "errors", "clear", nil)
		time.Sleep(time.Until(end))
		return c.finish("partial", "한 관점만 보았다", "")
	})
	r.given("checklist", "done", "", "", map[string][]object{"items": items(2)})
	r.h.now.deadline = end.Add(shortestMessage)
	r.run(stageTask("code_review"))
	if p, d := r.parts["code_review"], r.docs["code_review"]; len(d.Conversations) != 1 || d.Conversations[0].Finish == nil || p.Status != "partial" || d.Why != guide.WhyCut || !strings.Contains(p.Reason, "시간 한도") {
		t.Errorf("%s %+v %+v", d.Why, p, d.Conversations)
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

// TC-1850: a file with a secret on a line the analysis is sure of is read
// without that line and without any other that holds the value, its other lines
// keep their numbers, and the model and the stage's record are told.
func TestOnlyTheLinesOfASecretAreHidden(t *testing.T) {
	secret, other := "tulip"+"-0419-"+"harbour", "bearer-"+"of-7-seals"
	guide := "# API\n\nCall it with this header:\n\n    " + "Authorization" + ": Bearer " + other + "\n\nThe answer is JSON.\nNever log " + other + ".\nAn error has a code.\nA page has 50 items.\n"
	files := map[string]string{"app/main.py": "a\nb = \"" + secret + "\"\n", "docs/API.md": guide,
		"app/settings.py": "import os\nPASSWORD = \"" + secret + "\"\nPORT = 8080\nHOST = \"localhost\"\nURL = f\"db://" + secret + "@db\"\n"}
	r := newRig(t, testBase(), Limits{}, nil)
	r.job.Snapshot, r.job.Scratch = testSnapshot(t, files), filepath.Join(t.TempDir(), "scratch")
	if err := os.MkdirAll(r.job.Scratch, 0o700); err != nil {
		t.Fatal(err)
	}
	sha, _ := newPlaces(r.job.Snapshot).sha("app/settings.py")
	p := "app/settings.py"
	doc := obsdoc.Document{Analyzer: obsdoc.Analyzer{ID: "secrets.gitleaks", Purpose: obsdoc.PurposeSecrets}, Outcome: obsdoc.Outcome{TaskStatus: domain.TaskSucceeded}, Parse: obsdoc.Parse{OK: true},
		Target: obsdoc.Target{Properties: map[string]string{"read_proof": "marked_pieces"}}, Coverage: obsdoc.Coverage{ProcessedPaths: slices.Sorted(maps.Keys(files))},
		Observations: []obsdoc.Observation{{ID: "o1", RuleID: "generic", Path: &p, Location: &obsdoc.Location{Path: p, StartLine: 2, EndLine: 2, ColumnUnit: "byte", BlobSHA256: sha}}}}
	artifact := filepath.Join(t.TempDir(), "observations.json")
	if err := os.WriteFile(artifact, []byte(mustJSON(t, doc)), 0o600); err != nil {
		t.Fatal(err)
	}
	r.h.cfg.Base.(*fakeBase).run = func(key string) analysis.TaskResult {
		if key != "gitleaks" {
			return analysis.TaskResult{Status: domain.TaskSucceeded}
		}
		at := strings.Index(files[p], secret)
		return analysis.TaskResult{Status: domain.TaskSucceeded, Artifacts: []analysis.ArtifactFile{{Path: artifact, Role: "observations", MediaType: analysis.MediaObservations}},
			SecretSpans: map[string]analysis.SecretSpan{"o1": {Start: at, End: at + len(secret)}}}
	}
	r.model.lenient = true
	r.model.turn = func(c *chat) opencode.Reply {
		seen := c.texts[0]
		if c.stage != "documents" && c.stage != "structure" {
			for path, want := range map[string]string{
				p:             "app/settings.py, lines 1-5 of 5\n1| import os\n2| [REDACTED]\n3| PORT = 8080\n4| HOST = \"localhost\"\n5| [REDACTED]\n(2 lines shown as [REDACTED] for a secret)\n",
				"docs/API.md": "docs/API.md, lines 1-10 of 10\n1| # API\n2| \n3| Call it with this header:\n4| \n5| [REDACTED]\n6| \n7| The answer is JSON.\n8| [REDACTED]\n9| An error has a code.\n10| A page has 50 items.\n(2 lines shown as [REDACTED] for a secret)\n",
				"app/main.py": "app/main.py, lines 1-2 of 2\n1| a\n2| [REDACTED]\n(1 line shown as [REDACTED] for a secret)\n",
			} {
				text, refused := c.try("read_file", object{"path": path})
				if seen += text; refused || text != want {
					t.Errorf("%s reads %s: %s", c.stage, path, text)
				}
			}
			for pattern, want := range map[string]string{
				"PORT":         "app/settings.py\n  3: PORT = 8080\n(1 line in 1 file)\n",
				"tulip|of-7-s": "no matching lines\n",
				"PASSWORD":     "no matching lines\n",
			} {
				text, refused := c.try("search", object{"pattern": pattern})
				if seen += text; refused || text != want {
					t.Errorf("%s searches %s: %s", c.stage, pattern, text)
				}
			}
		} else {
			text, _ := c.try("read_file", object{"path": p, "start_line": 3, "end_line": 4})
			seen += text
		}
		for _, v := range []string{secret, other} {
			if strings.Contains(seen, v) {
				t.Errorf("%s: a value reached the model", c.stage)
			}
		}
		return c.finish("partial", "여기까지", "")
	}
	r.all()
	for id, d := range r.docs {
		if text := mustJSON(t, d); strings.Contains(text, secret) || strings.Contains(text, other) {
			t.Errorf("%s: a value is in the record", id)
		}
		// Only a stage that was shown such a line says so.
		if want := len(d.Conversations) > 0 && id != "documents" && id != "structure"; slices.Contains(d.Limitations, "model_input_secret_lines_hidden") != want {
			t.Errorf("%s: %v", id, d.Limitations)
		}
	}
}
