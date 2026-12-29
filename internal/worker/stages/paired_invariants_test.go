package stages

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

func TestPairedSharesAreBalancedAcrossReaders(t *testing.T) {
	const subject = "documents.promises"
	for _, n := range []int{1, 2, 5, 6, 7, 13, 19, 37, 60, 90, 91, 108, 113, 120, 199, 200} {
		items := make([]guide.Entry, n)
		for j := range items {
			items[j] = guide.Entry{"id": fmt.Sprint(j), "location": fmt.Sprintf("docs/tx.md:%d", n-j)}
		}
		before := &guide.Result{Stages: map[string]*guide.StageResult{"documents": {Lists: map[string][]guide.Entry{"promises": items}}}}
		for _, limit := range []int{1, 2, 6, 10, 200} {
			for pairs := 1; pairs <= 5; pairs++ {
				lanes := min(n, pairs)
				want := max(lanes, (n+limit-1)/limit)
				got := pairedReaders(before, subject, pairs, limit)
				if len(got) != 2*lanes {
					t.Fatal("missing pair")
				}
				for i, role := range []string{"trace", "counterexample"} {
					next, total := 1, 0
					for j := i; j < len(got); j += 2 {
						job := got[j]
						scope := job.scope.List(subject)
						if job.role != role {
							t.Fatal("unmatched reviewers")
						}
						for _, share := range job.shares {
							batch := share[subject]
							total++
							if len(batch) < n/want || len(batch) > (n+want-1)/want || len(batch) > limit {
								t.Fatalf("n=%d pairs=%d limit=%d batch=%d for %d groups", n, lanes, limit, len(batch), want)
							}
							for _, item := range batch {
								if len(scope) == 0 || scope[0].Str("id") != item.Str("id") || item.Str("id") != fmt.Sprint(n-next) {
									t.Fatalf("%s, n=%d, unexpected subject order or scope", role, n)
								}
								scope = scope[1:]
								next++
							}
						}
						if len(scope) != 0 {
							t.Fatal("unassigned scope")
						}
					}
					if total != want || next != n+1 || items[0].Str("id") != "0" {
						t.Fatalf("%s: n=%d pairs=%d limit=%d groups=%d want=%d", role, n, lanes, limit, total, want)
					}
				}
			}
		}
	}
}

func TestReviewBoundariesKeepRepeatedCitationsTogether(t *testing.T) {
	for _, tc := range []struct {
		files []string
		want  []int
	}{
		{[]string{"a:1", "a:4", "a:5", "a:5", "a:11", "a:12", "b:7"}, []int{4, 3}},
		{[]string{"a:1", "a:4", "a:5", "b:1", "b:1", "b:12", "b:17"}, []int{3, 4}},
		{[]string{"a:1", "a:3", "a:4", "a:11", "b:1", "b:3", "b:5"}, []int{4, 3}},
	} {
		items := make([]guide.Entry, len(tc.files))
		for i, loc := range tc.files {
			items[i] = guide.Entry{"id": fmt.Sprint(i), "location": loc}
		}
		in := &guide.Result{Stages: map[string]*guide.StageResult{"checklist": {Lists: map[string][]guide.Entry{"items": items}}}}
		jobs := pairedReaders(in, "checklist.items", 2, 6)
		var sizes []int
		for i := 0; i < len(jobs); i += 2 {
			sizes = append(sizes, len(jobs[i].scope.List("checklist.items")))
		}
		if !slices.Equal(sizes, tc.want) {
			t.Errorf("unnecessary split: %v want %v", sizes, tc.want)
		}
	}
}

func TestDocumentReviewDoesNotInheritChecklistAnswers(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, analyse)
	r.peer()
	a := r.h.attempt(r.job)
	before := &guide.Result{Stages: map[string]*guide.StageResult{
		"checklist": {Status: "done", Lists: map[string][]guide.Entry{"items": {{"id": "q", "how_to_check": "예상한 결론은 선결제다"}}}},
		"documents": {Status: "done", Lists: map[string][]guide.Entry{"promises": {{"id": "rule", "text": "배송 시점에 결제한다"}}}},
	}}
	st := a.guide.Stage("conformance")
	for _, j := range pairedReaders(before, st.Each[0], 2, 6) {
		role, ok := a.assignment(st, j.role)
		if !ok {
			t.Fatal("no role")
		}
		msg, err := prompt(promptInput{peer: true, pack: a.guide, stage: role, before: j.scope, share: j.shares[0], mask: func(s string) string { return s }})
		if err != nil || strings.Contains(msg, "예상한 결론은 선결제다") || !strings.Contains(msg, "배송 시점에 결제한다") {
			t.Fatalf("%s got a proposed answer or no document", j.role)
		}
	}
	old := r.h.cfg.Guide
	b, err := old.Given(old.Stage("conformance"), before, nil)
	if err != nil || !strings.Contains(string(b), "예상한 결론은 선결제다") {
		t.Fatal("changed old procedure")
	}
	if !slices.Contains(a.guide.Stage("summary").Receives, "checklist.items") || !slices.Contains(a.guide.Stage("recheck").Receives, "checklist.items") {
		t.Fatal("other stages lost the checklist")
	}
}
