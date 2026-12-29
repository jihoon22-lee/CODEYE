package stages

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func TestTrialReviewOnlyComparesANewOverlappingCase(t *testing.T) {
	for _, kind := range []string{"overlap", "other", "split", "partial", "unaccepted"} {
		t.Run(kind, func(t *testing.T) {
			post := false
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				msg := c.texts[0]
				if strings.Contains(msg, "담당 질문 · 같은 문제의") {
					if !post || kind == "other" || strings.Contains(msg, "판정자의 설명") || strings.Contains(msg, "다른 화면") {
						t.Error("unexpected input to a comparison")
					}
					sets := [][]int{{1, 2}}
					if strings.Contains(msg, "수정 범위 대조") {
						if kind == "split" {
							sets = [][]int{}
						}
						if kind == "partial" {
							return c.finish("partial", "자료 부족", "")
						}
					}
					c.record("groups", object{"sets": sets})
					return c.finish("done", "", "")
				}
				c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
				for _, id := range c.share() {
					if post != (id == "from-qa") {
						t.Errorf("unexpected rejudgment %s", id)
					}
					at := "app/main.py:4"
					if id == "case-1" {
						at = "app/main.py:1"
					}
					if post && kind == "other" {
						at = "app/main.py:3"
					}
					c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "판정자의 설명", "broken_promise": "수량 유지", "user_harm": "수량 변경", "locations": []string{at}})
				}
				return c.finish("done", "", "")
			})
			work := r.peer()
			if kind == "unaccepted" {
				work.decline = stagedoc.ByEffect
			}
			a := initialCases(r)
			items := a.before.List("code_review.problems")[:2]
			items[1]["locations"], items[1]["title"] = []any{"app/main.py:1"}, "다른 화면"
			a.before.Stages["code_review"].Lists["problems"] = items
			r.run(preliminary())
			first := inputHash(a.initial.first.lists, a.initial.first.talks)
			post = true
			at := "app/main.py:4"
			if kind == "other" {
				at = "app/main.py:3"
			}
			fresh := problem("from-qa", "error", "medium", object{"locations": []any{at}})
			a.before.Stages["app"] = &guide.StageResult{Status: "done", Lists: map[string][]guide.Entry{"problems": {guide.Entry(fresh)}}}
			r.run(stageTask("recheck"))
			n := 4
			if kind == "other" {
				n = 2
			}
			if len(work.work) != n || len(r.parts["recheck"].Lists["verdicts"]) != 3 || first != inputHash(a.initial.first.lists, a.initial.first.talks) {
				t.Fatalf("lost or repeated work, count %d", len(work.work))
			}
			for _, w := range work.work[2:] {
				if !slices.Contains(w.Predecessors, work.work[1].Key) || w.Resource != "read" {
					t.Fatal("premature comparison")
				}
			}
			if (a.initial.representatives["from-qa"] == "case-0") != (kind == "overlap") {
				t.Errorf("unexpected match %v", a.initial.representatives)
			}
			if (r.parts["recheck"].Status == guide.StatusPartial) != (kind == "partial" || kind == "unaccepted") {
				t.Error("incorrect coverage")
			}
		})
	}
}
