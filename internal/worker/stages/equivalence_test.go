package stages

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func TestCrossBatchReviewIsIndependentAndKeepsIndividualClaims(t *testing.T) {
	for _, variant := range []string{"both", "split", "lost", "partial"} {
		t.Run(variant, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{Batch: 1}, func(c *chat) opencode.Reply {
				msg := c.texts[0]
				effect := strings.Contains(msg, "담당 질문 · 같은 문제의 사용자 영향 대조")
				remedy := strings.Contains(msg, "담당 질문 · 같은 문제의 수정 범위 대조")
				if !effect && !remedy {
					c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
					for _, id := range c.share() {
						c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "검사 전에 먼저 계산한다", "locations": []string{"app/main.py:4"}, "broken_promise": "재고가 늘지 않는다", "user_harm": "재고 증가"})
					}
					return c.finish("done", "", "")
				}
				if effect == remedy || strings.Contains(msg, "검사 전에 먼저 계산한다") || strings.Contains(msg, "confirmed_by_code") {
					t.Errorf("another judgment leaked")
				}
				tools := c.tools()
				slices.Sort(tools)
				if !slices.Equal(tools, []string{"finish", "record", "records"}) {
					t.Errorf("unexpected access: %v", tools)
				}
				if !strings.Contains(msg, "app/main.py:4") {
					t.Error("no common location")
				}
				if variant == "partial" && remedy {
					return c.finish("partial", "대조를 마치지 못했다", "")
				}
				for _, sets := range [][][]int{{{1}}, {{1, 4}}, {{1, 2}, {2, 3}}, {{0, 2}}} {
					if _, failed := c.try("record", object{"list": "groups", "entry": object{"sets": sets}}); !failed {
						t.Error("accepted malformed partition")
					}
				}
				if _, failed := c.try("record", object{"list": "verdicts", "entry": object{"problem_id": "case-0", "verdict": "wrong"}}); !failed {
					t.Error("verdict changed by comparator")
				}
				sets := [][]int{{1, 2, 3}}
				if remedy && variant == "split" {
					sets = [][]int{{3, 2}}
				}
				c.record("groups", object{"sets": sets})
				return c.finish("done", "", "")
			})
			admissions := r.peer()
			if variant == "lost" {
				admissions.decline = stagedoc.ByRemedy
			}
			a := initialCases(r)
			r.run(preliminary())
			if len(admissions.work) != 5 || len(a.initial.first.lists[listVerdicts]) != 3 {
				t.Fatalf("got %d sessions, %d verdicts", len(admissions.work), len(a.initial.first.lists[listVerdicts]))
			}
			for _, job := range admissions.work[3:] {
				if len(job.Predecessors) != 3 || job.Resource != "read" {
					t.Fatalf("dependency mismatch %+v", job)
				}
			}
			want := map[string]int{"both": 1, "split": 2, "lost": 3, "partial": 3}[variant]
			if len(a.initial.requests) != want {
				t.Fatalf("unexpected QA coverage: %d, want %d", len(a.initial.requests), want)
			}
			r.run(stageTask("recheck"))
			if len(a.articles()) != want || len(r.parts["recheck"].Lists["verdicts"]) != 3 {
				t.Fatal("original records or editorial selection changed")
			}
			if (r.parts["judgment"].Status == guide.StatusDone) != (variant == "both" || variant == "split") {
				t.Errorf("incomplete work mislabeled: %v", r.parts["judgment"].Status)
			}
		})
	}
}

func TestMatchBatchesPreserveCompleteConditionsAndTheirIndexes(t *testing.T) {
	var inputs []guide.Entry
	for n := range 119 {
		inputs = append(inputs, guide.Entry{"id": string(rune('가' + n)), "condition": strings.Repeat("같은 경로 ", 55) + string(rune('가'+n)), "impact": "항목마다 다른 결과"})
	}
	jobs := comparisonJobs(inputs, minPromptBytes)
	if len(jobs) != 2 || len(jobs[0].shares) < 2 || len(jobs[0].shares) != len(jobs[1].shares) {
		t.Fatal("both readers require the same bounded assignments")
	}
	offset := 0
	for i, part := range jobs[0].shares {
		keys := shareIDs(part)
		ids := shareIDs(jobs[1].shares[i])
		slices.Reverse(ids)
		if !slices.Equal(keys, ids) || len(keys) > 100 || len(keys) < 2 {
			t.Fatal("assignment changed")
		}
		for _, entry := range part[comparisonClaims] {
			if entry.Str("condition") != inputs[offset].Str("condition") {
				t.Error("lost distinguishing suffix")
			}
			offset++
		}
	}
	if offset != len(inputs) {
		t.Fatal("lost a batch")
	}
}

func TestMatchAssignmentRequiresSeparateBatchesAndConfirmedEvidence(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.peer()
	a := editorialCases(r, 3)
	share := func(number int, ids ...string) stagedoc.Conversation {
		return stagedoc.Conversation{Number: number, Share: ids, Role: "verdict", Finish: &stagedoc.Finish{Status: "done"}}
	}
	out := outcome{lists: a.before.Stages["recheck"].Lists, talks: []stagedoc.Conversation{share(1, "case-0", "case-1", "case-2")}}
	if len(a.comparisonRows(out)) != 0 {
		t.Error("unnecessary second judgment")
	}
	out.talks = []stagedoc.Conversation{share(1, "case-0", "case-1"), share(2, "case-2")}
	if len(a.comparisonRows(out)) != 3 {
		t.Error("overlapping batches were missed")
	}
	out.lists[listVerdicts][2]["verdict"] = "unconfirmed"
	if len(a.comparisonRows(out)) > 0 {
		t.Error("pending claim grouped")
	}
}
