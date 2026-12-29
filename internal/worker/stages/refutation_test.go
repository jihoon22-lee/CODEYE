package stages

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// The scripted reviewer quotes only the problem actually handed to it.
func reviewRecord(c *chat, v object) object {
	args := object{"list": "verdicts", "entry": v}
	if strings.Contains(c.texts[0], "# 대조할 반박 근거") {
		_, s, _ := strings.Cut(c.texts[0], "이 대화는 다음만 맡는다: ")
		_, s, _ = strings.Cut(s, "`: ")
		line, _, _ := strings.Cut(s, "\n")
		var given []object
		if json.Unmarshal([]byte(line), &given) != nil || len(given) != 1 {
			c.model.t.Fatal("missing problem")
		}
		path, _ := json.Marshal([]any{given[0]["locations"], v["locations"]})
		var places [][]string
		if err := json.Unmarshal(path, &places); err != nil {
			c.model.t.Fatal(err)
		}
		for _, group := range places {
			for _, at := range group {
				p, ok := guide.ParsePlace(at)
				if !ok {
					c.model.t.Fatal(at)
				}
				c.use("read_file", object{"path": p.Path, "start_line": p.Start, "end_line": p.End})
			}
		}
		args["comparison"] = object{"condition": given[0]["condition"], "impact": given[0]["impact"], "path": "입력에서 호출한 저장 함수 " + string(path), "observed": "변경하기 전에 거절한다"}
	}
	return args
}

func TestExclusionCannotMarkAnObservedBehaviorFixed(t *testing.T) {
	proof := newReviewEvidence(guide.Entry{"condition": "마지막 날", "impact": "일수 초과"})
	proof.note(stagetools.Result{CheckedCommand: "C1"})
	raw, err := json.Marshal(guide.Entry{"verdict": guide.VerdictFixed, "reason": "집계 동작 확인", "evidence": []string{"C1"}})
	if err != nil {
		t.Fatal(err)
	}
	check := comparison{Condition: "마지막 날", Impact: "일수 초과", Path: "집계 함수", Observed: "하루가 더해졌다", Behavior: "present"}
	checked, gap := proof.compare(raw, check, &documentReader{seen: proof})
	if checked != nil || !strings.Contains(gap, "fixed") {
		t.Fatalf("accepted a surviving issue: %s %s", checked, gap)
	}
}

func TestRefutationNamesBothFiles(t *testing.T) {
	for _, test := range []struct {
		name, from, to, path string
		want                 bool
	}{
		{"basename", "inventory.go:5", "api/inventory.go:20", "api/inventory.go:20", false},
		{"space", "inventory.go:5", "old inventory.go:20", "old inventory.go:20", false},
		{"extension", "order.py:2", "guard.py:8", "order.py.bak → guard.py:8", false},
		{"hangul suffix", "주문.go:2", "방어.go:5", "주문.go사본 → 방어.go", false},
		{"same file", "order.go:3", "order.go:7", "같은 함수에서 검사", true},
		{"reverse", "order.py:7", "guard.py:1", "guard.py:1을 order.py:7에서 호출", true},
		{"relative", "주문.go:2", "방어.go:5", "./주문.go->./방어.go.", true},
		{"explicit basename", "inventory.go:5", "api/inventory.go:20", "api/inventory.go:20 ← inventory.go:5", true},
		{"two mentions", "inventory.go:5", "old inventory.go:20", "old inventory.go → inventory.go", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := linkedPlaces(test.path, []string{test.from}, []string{test.to}); got != test.want {
				t.Fatalf("linkedPlaces(%q) = %v, want %v", test.path, got, test.want)
			}
		})
	}
}

func TestEveryCitedGuardIsNamed(t *testing.T) {
	for _, check := range []struct {
		guards []string
		path   string
		want   bool
	}{
		{[]string{"a.py:7"}, "같은 파일에서 확인", true},
		{[]string{"a.py:7", "b.py:10"}, "같은 파일에서 확인", false},
		{[]string{"a.py:7", "b.py:10"}, "a.py → b.py", true},
		{[]string{"b.py:10", "c.py:7"}, "a.py → b.py", false},
		{[]string{"b.py:10", "c.py:7"}, "a.py → b.py → c.py", true},
	} {
		if got := linkedPlaces(check.path, []string{"a.py:2"}, check.guards); got != check.want {
			t.Errorf("%v %q: %v", check.guards, check.path, got)
		}
	}
}

func TestRefutationNeedsTheSameCase(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(object)
		want   string
	}{
		{"same input and impact", func(object) {}, "wrong"},
		{"positive instead of negative", func(c object) { c["condition"] = "수량이 양수일 때" }, "unconfirmed"},
		{"unrelated effect", func(c object) { c["impact"] = "날짜가 바뀐다" }, "unconfirmed"},
		{"missing caller", func(c object) { c["path"] = "app/store.py에서 수량을 검사한다" }, "unconfirmed"},
		{"different app", func(c object) { c["path"] = "other/app/main.py:4 → app/store.py:3" }, "unconfirmed"},
		{"caller and guard", func(c object) { c["path"] = "app/main.py에서 app/store.py의 저장 함수를 부른다" }, "wrong"},
		{"no call path", func(c object) { delete(c, "path") }, "unconfirmed"},
		{"confirms the original", func(c object) { c["observed"] = c["impact"] }, "unconfirmed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				v := object{"problem_id": "p-negative", "verdict": "wrong", "occurs": "none", "reason": "호출한 곳이 거절한다", "locations": []string{"app/store.py:3"}}
				args := reviewRecord(c, v)
				if check, ok := args["comparison"].(object); ok {
					test.change(check)
					if _, refused := c.try("record", args); refused {
						c.record("verdicts", object{"problem_id": "p-negative", "verdict": "unconfirmed", "occurs": "usual", "reason": "입력이 다르다"})
					}
				} else {
					c.use("record", args)
				}
				return c.finish("done", "", "")
			})
			r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-negative", "error", "high", object{"locations": []string{"app/main.py:4"}})}})
			r.run(stageTask("recheck"))
			p := r.parts["recheck"]
			entries := p.Lists["verdicts"]
			if len(r.docs["recheck"].Conversations) != 2 || len(entries) != 1 || entries[0]["verdict"] != test.want {
				t.Fatalf("%+v", p)
			}
			if test.want == "unconfirmed" && (p.Status != "partial" || entries[0]["occurs"] != "usual") {
				t.Fatalf("lost reason or occurrence: %+v", p)
			}
			if test.want == "wrong" && (p.Status != "done" || !strings.Contains(entries[0]["reason"].(string), "저장 함수")) {
				t.Fatalf("lost proof: %+v", p)
			}
		})
	}
}

func TestRefutationCannotSpendTheSummaryReserve(t *testing.T) {
	r := newRig(t, testBase(), Limits{Conversation: time.Second * 15}, func(c *chat) opencode.Reply {
		c.record("verdicts", object{"problem_id": "p", "verdict": "wrong", "occurs": "none", "reason": "확인", "locations": []string{"app/main.py:3"}})
		return c.finish("done", "", "")
	})
	r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p", "error", "high", object{"locations": []string{"app/main.py:3"}})}})
	r.run(stageTask("recheck"))
	p := r.parts["recheck"]
	if len(r.docs["recheck"].Conversations) != 1 || p.Status != "partial" || p.Lists["verdicts"][0]["verdict"] != "unconfirmed" {
		t.Fatalf("%+v", p)
	}
}

func TestRefutationIncompleteOrContradicted(t *testing.T) {
	for _, why := range []string{"model_timeout", "model_unavailable", "contradicted", "unfinished"} {
		t.Run(why, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				id := c.share()[0]
				if id == "p-safe" {
					c.record("verdicts", object{"problem_id": id, "verdict": "unconfirmed", "occurs": "sometimes", "reason": "근거가 모자란다"})
					return c.finish("done", "", "")
				}
				v := object{"problem_id": id, "verdict": "wrong", "occurs": "none", "reason": "거절한다", "locations": []string{"app/main.py:4"}}
				args := reviewRecord(c, v)
				if args["comparison"] != nil {
					switch why {
					case "contradicted":
						c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "재고를 더한다", "locations": []string{"app/main.py:4"}, "user_harm": "재고 수량이 맞지 않는다", "broken_promise": ""})
						return c.finish("done", "", "")
					case "unfinished":
						c.use("record", args)
						return opencode.Reply{Text: "확인 중"}
					default:
						return opencode.Reply{Reason: why}
					}
				}
				c.use("record", args)
				return c.finish("done", "", "")
			})
			at := object{"locations": []string{"app/main.py:4"}}
			r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-negative", "error", "high", at), problem("p-safe", "error", "medium", at)}})
			r.run(stageTask("recheck"))
			p := r.parts["recheck"]
			chats := r.model.of("recheck")
			if len(chats) != 3 || chats[1].share()[0] != "p-safe" || chats[2].share()[0] != "p-negative" || p.Status != "partial" || len(p.Lists["verdicts"]) != 2 {
				t.Fatalf("chats=%d, %+v", len(chats), p)
			}
			for _, v := range p.Lists["verdicts"] {
				if v["verdict"] != "unconfirmed" || v["occurs"] == "none" {
					t.Fatalf("%+v", v)
				}
				if v["problem_id"] == "p-safe" {
					if v["reason"] != "근거가 모자란다" {
						t.Fatalf("another problem's review: %+v", v)
					}
					continue
				}
				reason, _ := v["reason"].(string)
				if why == "contradicted" {
					if !strings.Contains(reason, "첫 검토 의견 — 거절한다\n재검토 의견 — 재고를 더한다") {
						t.Fatalf("lost the reasons for disagreement: %+v", v)
					}
				} else if strings.Contains(reason, "거절한다") {
					t.Fatalf("published a provisional reason without a finished review: %+v", v)
				}
				for _, key := range []string{"locations", "evidence", "user_harm", "broken_promise"} {
					if _, ok := v[key]; ok {
						t.Fatalf("promoted disputed evidence: %+v", v)
					}
				}
			}
		})
	}
}

func TestReviewReasonKeepsEachOpinionOnOneLine(t *testing.T) {
	long := strings.Repeat("가", maxWhy)
	for _, tc := range []struct{ reason, want string }{
		{"  주문을\n 거절한다.\r\n  수량을 확인한다. ", "주문을 거절한다. 수량을 확인한다."},
		{long, long},
		{long + "나", long + "..."},
	} {
		if got := reviewReason(guide.Entry{"reason": tc.reason}); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}

// TC-1713, TC-1920: a fresh command cannot make an unread location or
// another conversation's command count as checked, or vice versa.
func TestRefutationChecksEveryCitation(t *testing.T) {
	const path = "main.py:4 → store.py:2"
	problem := guide.Entry{"condition": "음수 주문", "impact": "재고 증가", "locations": []any{"main.py:4"}}
	check := comparison{Condition: "음수 주문", Impact: "재고 증가", Path: path, Observed: "저장 전에 거절"}
	proof := newReviewEvidence(problem)
	proof.note(stagetools.Result{CheckedCommand: "C1"})
	proof.note(stagetools.Result{CheckedCommand: "C2"})

	try := func(places, commands []string, want bool) {
		t.Helper()
		for _, verdict := range []string{guide.VerdictWrong, guide.VerdictFixed} {
			raw, err := json.Marshal(object{"verdict": verdict, "reason": "저장 전 거절", "locations": places, "evidence": commands})
			if err != nil {
				t.Fatal(err)
			}
			if _, gap := proof.compare(raw, check, nil); (gap == "") != want {
				t.Errorf("%s %v %v: accepted %v, want %v", verdict, places, commands, gap == "", want)
			}
		}
	}
	at := []string{"store.py:2"}
	seen := []string{"C1", "C2"}
	try(nil, seen, true)
	try(nil, []string{"C1", "C3"}, false)
	try(at, seen, false)
	proof.note(stagetools.Result{Shown: []stagetools.LineRange{{Path: "main.py", Start: 4, End: 4}}})
	try(at, seen, false)
	proof.note(stagetools.Result{Shown: []stagetools.LineRange{{Path: "store.py", Start: 2, End: 2}}})
	try(at, []string{"C3"}, false)
	try(at, []string{"C3", "C2"}, false)
	try(at, []string{"C2", "C3"}, false)
	try(at, nil, true)
	try(at, seen, true)
}

// TC-1713: an assertion can quote both file names and the problem verbatim
// without having looked at either file. The first review cannot do the
// second one's reading for it.
func TestOnlyTheReviewersOwnEvidenceCanExclude(t *testing.T) {
	for _, check := range []string{"quote", "file list", "gap", "caller only", "guard only", "other file", "both files", "search", "earlier command", "fresh command"} {
		t.Run(check, func(t *testing.T) {
			var command string
			want := "unconfirmed"
			if check == "both files" || check == "search" || check == "fresh command" {
				want = "wrong"
			}
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				review := strings.Contains(c.texts[0], "# 대조할 반박 근거")
				v := object{"problem_id": "p", "verdict": "wrong", "occurs": "none", "reason": "저장 전에 거절한다", "locations": []string{"app/store.py:2-4"}}
				args := object{"list": "verdicts", "entry": v}
				if strings.HasSuffix(check, "command") {
					if !review || check == "fresh command" {
						number, _, _ := strings.Cut(strings.TrimLeft(c.use("run", object{"command": "pytest", "purpose": "음수 수량을 거절하는지 확인한다"}), "[ "), " ")
						command = strings.Trim(number, "]:,.")
					}
					delete(v, "locations")
					v["evidence"] = []string{command}
				}
				if !review {
					c.use("search", object{"pattern": "line"})
					c.use("record", args)
					return c.finish("done", "", "")
				}
				read := func(file string, start, end int) {
					c.use("read_file", object{"path": file, "start_line": start, "end_line": end})
				}
				switch check {
				case "file list":
					c.use("list_files", object{})
				case "other file":
					read("README.md", 1, 8)
				case "search":
					c.use("search", object{"pattern": "line"})
				case "caller only", "guard only", "both files", "gap":
					if check != "guard only" {
						read("app/main.py", 4, 4)
					}
					if check != "caller only" {
						read("app/store.py", 4, 4)
						read("app/store.py", 2, 2)
						if check != "gap" {
							read("app/store.py", 3, 3)
						}
					}
				}
				args["comparison"] = object{"condition": "수량이 0보다 작을 때", "impact": "재고가 늘어난다", "path": "app/main.py:4 → app/store.py:2-4", "observed": "저장 전에 거절한다"}
				if _, refused := c.try("record", args); refused {
					c.record("verdicts", object{"problem_id": "p", "verdict": "unconfirmed", "occurs": "usual", "reason": "근거를 확인하지 못했다"})
				}
				return c.finish("done", "", "")
			})
			r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p", "error", "high", object{"locations": []string{"app/main.py:4"}})}})
			r.run(stageTask("recheck"))
			p := r.parts["recheck"]
			got := p.Lists["verdicts"]
			if len(r.docs["recheck"].Conversations) != 2 || len(got) != 1 || got[0]["verdict"] != want || (p.Status == "partial") != (want == "unconfirmed") {
				t.Fatalf("%+v", p)
			}
		})
	}
}

// Several read tools and record may run at once. A partly covered
// location never suffices, even when another location is complete.
func TestReviewReadsCanArriveTogether(t *testing.T) {
	review := newReviewEvidence(guide.Entry{"locations": []any{"a:1"}})
	verdict := guide.Entry{"locations": []any{"a:2", "b:1-32"}}
	const path = "a:1 → b:1"
	review.note(stagetools.Result{Shown: []stagetools.LineRange{{Path: "a", Start: 1, End: 2}}})
	var g sync.WaitGroup
	for i := 1; i < 32; i++ {
		g.Go(func() {
			review.note(stagetools.Result{Shown: []stagetools.LineRange{{Path: "b", Start: i, End: i}}})
			if review.checked(verdict, path) {
				t.Error("accepted without b:32")
			}
		})
	}
	g.Wait()
	review.note(stagetools.Result{Shown: []stagetools.LineRange{{Path: "b", Start: 24, End: 32}}})
	if !review.checked(verdict, path) {
		t.Error("missing a complete read")
	}
}

type reviewTool struct{ result stagetools.Result }

func (t reviewTool) Definitions() []stagetools.Definition                            { return nil }
func (t reviewTool) Call(context.Context, string, json.RawMessage) stagetools.Result { return t.result }

func TestRefusedToolOutputIsNotEvidence(t *testing.T) {
	span := stagetools.LineRange{Path: "a", Start: 3, End: 4}
	proof := newReviewEvidence(nil)
	at := guide.Entry{"locations": []any{"a:3-4"}}
	id := guide.Entry{"evidence": []any{"C1"}}
	m := &meter{limit: 2, deadline: time.Now().Add(time.Hour), over: func() bool { return false }, now: time.Now}
	result := stagetools.Result{Text: "abc", Shown: []stagetools.LineRange{span}, CheckedCommand: "C1"}
	request := func() stagetools.Result {
		return (metered{Toolset: reviewTool{result}, meter: m, review: proof}).Call(t.Context(), "read_file", nil)
	}
	if !request().IsError || proof.checked(at, "") || proof.checked(id, "") {
		t.Fatal("over budget")
	}
	result.Text = "x"
	result.IsError = true
	if !request().IsError || proof.checked(at, "") || proof.checked(id, "") {
		t.Fatal("refused")
	}
	result.IsError = false
	if request().IsError || !proof.checked(at, "") || !proof.checked(id, "") {
		t.Fatal("not registered")
	}
}
