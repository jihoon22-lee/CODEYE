package stages

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// toSeeFirst are the problems the summary was handed to choose the ones to
// see first from, in the order it was handed them.
func (r *rig) toSeeFirst() []string {
	r.t.Helper()
	_, rest, ok := strings.Cut(r.handed("summary"), "## 먼저 볼 문제의 후보")
	if !ok {
		r.t.Error("the summary is not told what to choose from")
	}
	var out []string
	for _, line := range strings.Split(rest, "\n")[1:] {
		var x struct {
			ProblemID string `json:"problem_id"`
		}
		if json.Unmarshal([]byte(line), &x) != nil {
			break
		}
		out = append(out, x.ProblemID)
	}
	return out
}

// TC-1906: the summary is handed the problems it chooses the ones to see first
// from, in the order to see them and as the recheck left them. Another problem
// is sent back, and without any there is nothing to choose.
func TestSummaryIsHandedWhatToSeeFirst(t *testing.T) {
	at := object{"locations": []string{"app/main.py:4"}}
	verdict := func(id, verdict, severity, occurs string) object {
		return object{"problem_id": id, "verdict": verdict, "severity": severity, "occurs": occurs, "reason": "그대로다", "locations": []string{"app/main.py:4"}, "broken_promise": "", "user_harm": "손해"}
	}
	choose := func(c *chat, id string) (string, bool) {
		return c.try("record", object{"list": "priorities", "entry": object{"order": 1, "problem_id": id, "reason": "여럿이 풀린다"}})
	}
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		for _, id := range []string{"p-odd", "p-open", "p-wrong"} {
			if said, refused := choose(c, id); !refused || !strings.Contains(said, "후보에서 고른다: p-late, p-better") {
				c.model.t.Errorf("%s: %s", id, said)
			}
		}
		if said, refused := choose(c, "p-better"); refused {
			c.model.t.Error(said)
		}
		return c.finish("not_done", "모의", "모의")
	})
	r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-better", "improvement", "medium", at), problem("p-late", "error", "low", at), problem("p-odd", "error", "medium", at),
		problem("p-open", "error", "high", at), problem("p-wrong", "error", "critical", at)}})
	r.given("recheck", "done", "", "", map[string][]object{"verdicts": {verdict("p-better", "confirmed_by_code", "medium", "usual"), verdict("p-late", "confirmed_by_code", "high", "sometimes"),
		verdict("p-odd", "confirmed_by_code", "medium", "rare"), verdict("p-open", "unconfirmed", "high", "usual"), verdict("p-wrong", "wrong", "critical", "none")}})
	r.run(stageTask("summary"))
	if got := r.toSeeFirst(); !slices.Equal(got, []string{"p-late", "p-better"}) {
		t.Errorf("handed %v", got)
	}
	if want := `{"occurs":"sometimes","problem_id":"p-late","result_item":"error","severity":"high","title":"p-late","verdict":"confirmed_by_code"}`; !strings.Contains(r.handed("summary"), want) {
		t.Error("a candidate is not told as the recheck left it")
	}

	r = newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		if said, refused := choose(c, "p-wrong"); !refused || !strings.Contains(said, "비워 둔다") {
			c.model.t.Error(said)
		}
		return c.finish("not_done", "모의", "모의")
	})
	r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-wrong", "error", "critical", at)}})
	r.given("recheck", "done", "", "", map[string][]object{"verdicts": {verdict("p-wrong", "wrong", "critical", "none")}})
	r.run(stageTask("summary"))
	if got := r.toSeeFirst(); len(got) != 0 || !strings.Contains(r.handed("summary"), "먼저 볼 문제는 비워 둔다") {
		t.Errorf("handed %v", got)
	}
}
