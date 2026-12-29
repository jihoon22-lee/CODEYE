package stages

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

func TestReviewTeamTracksExecutableBoundaries(t *testing.T) {
	for _, tc := range []struct {
		units, flows, state int
		want                reviewPlan
	}{
		{1, 1, 0, reviewPlan{1, 2, 2, 1}},
		{2, 4, 1, reviewPlan{2, 3, 3, 2}},
		{1, 9, 3, reviewPlan{1, 3, 4, 2}},
		{6, 17, 5, reviewPlan{3, 4, 5, 3}},
	} {
		env, architecture := map[string][]guide.Entry{}, map[string][]guide.Entry{}
		for i := range tc.units {
			env["components"] = append(env["components"], guide.Entry{"id": fmt.Sprint(i), "kind": "library"})
		}
		for range tc.flows {
			architecture["flows"] = append(architecture["flows"], guide.Entry{})
		}
		for range tc.state {
			architecture["risks"] = append(architecture["risks"], guide.Entry{"kind": "shared_state"})
		}
		in := &guide.Result{Stages: map[string]*guide.StageResult{"environment": {Lists: env}, "structure": {Lists: architecture}}}
		if got := planReview(in); got != tc.want {
			t.Errorf("plan %+v want %+v", got, tc.want)
		}
		for _, n := range []int{0, 1, 9, 51, 200} {
			items := make([]guide.Entry, n)
			for i := range items {
				items[i] = guide.Entry{"id": fmt.Sprint(i), "location": fmt.Sprintf("f%d.go:4", i%4)}
			}
			in.Stages["checklist"] = &guide.StageResult{Lists: map[string][]guide.Entry{"items": items}}
			jobs := pairedReaders(in, "checklist.items", tc.want.pairs, 6)
			if len(jobs) != min(tc.want.pairs, n)*2 {
				t.Fatal("unneeded or missing assignment")
			}
			counts := map[string]int{}
			for i, j := range jobs {
				if i%2 == 0 && inputHash(j.shares) != inputHash(jobs[i+1].shares) {
					t.Fatal("did not overlap")
				}
				for _, s := range j.shares {
					chunk := s["checklist.items"]
					if len(chunk) == 0 || len(chunk) > 6 {
						t.Fatal("invalid batch")
					}
					for _, v := range chunk {
						counts[v.Str("id")]++
					}
				}
			}
			for i, v := range items {
				if v.Str("id") != fmt.Sprint(i) || counts[v.Str("id")] != 2 {
					t.Fatal("missed subject or modified input")
				}
			}
		}
	}
}

func TestIndependentReviewsRetainLoneEvidenceAndDisagreement(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		switch c.stage {
		case "checklist":
			if strings.Contains(c.texts[0], "약속에서 기능 찾기") {
				c.record("items", object{"id": "save", "kind": "api", "name": "주문 등록", "how_to_check": "등록한다", "location": "app/main.py:2"})
			} else {
				c.record("items", object{"id": "save", "kind": "api", "name": "주문 취소", "how_to_check": "취소한다", "location": "app/main.py:2"})
			}
		case "code_review":
			if slices.Contains(c.tools(), "run") || strings.Contains(c.texts[0], "상대 검토자 고유 근거") {
				t.Error("shared reasoning or unexpected command tool")
			}
			if len(c.share()) != 1 {
				t.Errorf("scope: %v", c.share())
				return c.finish("not_done", "범위", "범위")
			}
			id := c.share()[0]
			row := object{"checklist_id": id, "focus": "errors", "result": "clear", "files": []string{"app/main.py"}, "note": "정상 경로에서는 문제가 없다"}
			if _, refused := c.try("record", object{"list": "checks", "entry": row}); !refused {
				t.Error("read not required")
			}
			c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
			if strings.Contains(c.texts[0], "반례와 예외 경로") && id == "save" {
				e := problem("single", "error", "high", object{"locations": []string{"app/main.py:5"}, "checklist_id": id})
				if _, refused := c.try("record", object{"list": "problems", "entry": e}); !refused {
					t.Error("unread citation")
				}
				e["locations"] = []string{"app/main.py:4"}
				c.record("problems", e)
				row["result"] = "problem"
				row["note"] = "상대 검토자 고유 근거"
				row["problem_ids"] = []string{"single"}
			}
			c.record("checks", row)
		case "recheck":
			usage := strings.Contains(c.texts[0], "담당 질문 · 실제 사용 경로 대조")
			for _, note := range []string{"상대 검토자 고유 근거", "정상 경로에서는 문제가 없다"} {
				if strings.Contains(c.texts[0], note) == usage {
					t.Errorf("unexpected exposure of conflicting observation for use-path reader=%t", usage)
				}
			}
			c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
			v := object{"problem_id": "single", "verdict": "confirmed_by_code", "occurs": "usual", "locations": []string{"app/main.py:4"}, "reason": "음수 처리에서 증가한다", "broken_promise": "수량이 늘어나면 안 된다", "user_harm": "잘못된 수량"}
			if usage {
				v["locations"] = []string{"app/main.py:1", "app/main.py:4"}
				c.use("record", supportedUse(v))
			} else {
				c.record("verdicts", v)
			}
		default:
			return analyse(c)
		}
		return c.finish("done", "", "")
	})
	tasks := r.peer()
	for _, id := range []string{"environment", "structure", "checklist", "code_review", "recheck"} {
		r.run(stageTask(id))
	}
	if i := entryIDs(r.parts["checklist"].Lists["items"]); !slices.Equal(i, []string{"save", "save-2"}) {
		t.Fatal(i)
	}
	if len(r.docs["checklist"].Conversations) != 2 || len(r.docs["code_review"].Reviews) != 4 {
		t.Fatal("missing independent inspection")
	}
	if v := r.parts["code_review"]; v.Status != "done" || len(v.Lists["checks"]) != 2 || len(v.Lists["problems"]) != 1 {
		t.Fatalf("%+v", v)
	}
	if last := tasks.work[len(tasks.work)-1]; last.Role != "usage" {
		t.Fatalf("missing independent usage check: %s", last.Role)
	}
	if len(tasks.ended) != len(tasks.work) {
		t.Fatal("unclosed work")
	}
	if v := r.parts["recheck"].Lists["verdicts"]; len(v) != 1 || v[0]["verdict"] != "confirmed_by_code" {
		t.Fatalf("lost lone issue: %+v", v)
	}
}

func TestIndependentDiscoveryKeepsUserWork(t *testing.T) {
	saved := savedList(func(s *checklist.Saved) {
		s.Compared = false
		s.Items[0].Origin = checklist.ByUser
		s.Items[0].Name = "직접 입력"
		s.Removed = []checklist.Removed{{Item: savedItem("dropped", "app/main.py:9"), RemovedBy: checklist.ByUser}}
	})
	r := savedRig(t, saved, func(c *chat) opencode.Reply {
		if c.stage != "checklist" {
			return analyse(c)
		}
		c.record("items", object{"id": "item-a", "kind": "screen", "name": "바꿀 수 없다", "how_to_check": "읽는다", "location": "app/main.py:4"})
		c.record("items", object{"id": "renamed", "kind": "api", "name": "주문 dropped", "how_to_check": "되살리지 않는다", "location": "app/main.py:9"})
		return c.finish("done", "", "")
	})
	r.peer()
	r.run(stageTask("checklist"))
	out := r.parts["checklist"].Lists["items"]
	if len(out) != 2 || out[0]["name"] != "직접 입력" || out[0]["kind"] != "api" {
		t.Fatalf("lost user edit or resurrected removal %+v", out)
	}
}

func TestIndependentDiscoverySharesTheChangeLimit(t *testing.T) {
	r := changeRig(t, func(c *chat) opencode.Reply {
		role := "behavior"
		if strings.Contains(c.texts[0], "약속에서 기능 찾기") {
			role = "contract"
		}
		for i := range maxChangeItems {
			label := fmt.Sprintf("%s-%d", role, i)
			c.record("items", object{"id": label, "kind": "api", "name": label, "how_to_check": "등록한다", "location": "app/store.py:4"})
		}
		return c.finish("done", "", "")
	}, storeChange)
	r.peer()
	r.run(stageTask("checklist"))
	l := r.parts["checklist"]
	ids := entryIDs(l.Lists[listItems])
	if len(ids) != maxChangeItems || !slices.Contains(ids, "behavior-0") || !slices.Contains(ids, "contract-0") || l.Status != guide.StatusPartial {
		t.Fatalf("missed a reader or concealed the shared limit: %v %s", ids, l.Status)
	}
}

func TestStructureComparisonKeepsItsOwnProblem(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, analyse)
	r.peer()
	a := r.h.attempt(r.job)
	a.prepare()
	var answers []submission
	for _, trigger := range []string{"마감 뒤 취소", "마감 전 수량 변경"} {
		row := problem("same", "error", "high", object{"condition": trigger, "locations": []any{"app/main.py:2"}})
		comparison := guide.Entry{"id": "linked", "subject": "수량 대조", "locations": []any{"app/main.py:2", "app/main.py:4"}, "result": "conflict", "note": trigger, "problem_ids": []any{"same"}}
		answers = append(answers, submission{outcome: outcome{lists: map[string][]guide.Entry{listProblems: {guide.Entry(row)}, "comparisons": {comparison}}}})
	}
	m := a.newMerge(a.guide.Stage("structure"), facts{}, answers)
	m.identified(listProblems, a.reservedProblems())
	m.identified("comparisons", map[string]bool{})
	l := m.book.Lists()
	if len(l["comparisons"]) != 2 || len(l[listProblems]) != 2 || m.omitted != 0 {
		t.Fatalf("dropped a unique problem: %+v", l)
	}
	for i, e := range l["comparisons"] {
		if !slices.Equal(e.Strs("problem_ids"), []string{l[listProblems][i].Str("id")}) || e.Str("note") != l[listProblems][i].Str("condition") {
			t.Errorf("misattributed reference: %+v", e)
		}
	}
	m.remap[1]["same"] = ""
	if _, ok := m.references(1, answers[1].lists["comparisons"][0]); ok {
		t.Fatal("an omitted issue was linked to another claim")
	}
}

func TestNewAnalysisOrderPreservesOldTaskNames(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, analyse)
	r.peer()
	plan, err := r.h.Plan(t.Context(), r.job)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range plan {
		if strings.HasPrefix(s.Key, "stage.") {
			got = append(got, strings.TrimPrefix(s.Key, "stage."))
		}
	}
	want := []string{"environment", "documents", "build", "static_analysis", "structure", "checklist", "code_review", "conformance", "judgment", "test", "app", "load", "recheck", "summary"}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if domain.TaskStages[6] != domain.StageTest {
		t.Fatal("mutated legacy order")
	}
}
