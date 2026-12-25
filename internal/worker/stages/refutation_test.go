package stages

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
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
		args["comparison"] = object{"condition": given[0]["condition"], "impact": given[0]["impact"], "path": "입력에서 호출한 저장 함수 " + string(path), "observed": "변경하기 전에 거절한다"}
	}
	return args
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
			}
		})
	}
}
