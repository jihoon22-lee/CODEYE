package report

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

const (
	limitProblem  = "test-create-loan-limit"
	repeatedLimit = "app-create-loan-limit"
)

func repeatProblem(t *testing.T, s *stagesRun, stage string) (entry, entry) {
	t.Helper()
	e := entry(maps.Clone(s.entry(t, "test", "problems", "id", limitProblem)))
	v := entry(maps.Clone(s.entry(t, "recheck", "verdicts", "problem_id", limitProblem)))
	e["id"], e["evidence"] = repeatedLimit, []any{"C11"}
	v["problem_id"] = repeatedLimit
	s.set(stage, "problems", append(s.list(stage, "problems"), map[string]any(e)))
	s.set("recheck", "verdicts", append(s.list("recheck", "verdicts"), map[string]any(v)))
	s.set("summary", "priorities", []any{
		map[string]any{"order": 1, "problem_id": repeatedLimit, "reason": "먼저 확인할 사유"},
		map[string]any{"order": 2, "problem_id": limitProblem, "reason": "같은 기록의 두 번째 사유"},
	})
	return e, v
}

// TC-1718, TC-1767: a later independent reproduction is linked to one
// problem without losing the command, its stage record or the original ID.
func TestSharedProblemEvidence(t *testing.T) {
	s := newStagesRun(t)
	base := s.build(t)
	s = newStagesRun(t)
	repeatProblem(t, s, "app")
	v := s.entry(t, "recheck", "verdicts", "problem_id", limitProblem)
	v["verdict"] = "confirmed_by_code"
	delete(v, "evidence")
	r := s.build(t)
	f := r.finding(t, "problem_"+limitProblem)
	if len(r.Findings) != len(base.Findings) || r.Summary.TotalFindings != base.Summary.TotalFindings ||
		r.Analysis.Results.Error.Count != base.Analysis.Results.Error.Count || f.Validation != ValidationReproduced ||
		f.Fingerprint != base.finding(t, f.ID).Fingerprint || f.Problem.Verdict != VerdictReproduced {
		t.Fatalf("lost identity, severity, verdict or count: %s, %v, %v", f.ID, f.Validation, r.Analysis.Results.Error)
	}
	for _, command := range []string{"C8", "C11", "C50"} {
		if !slices.Contains(f.Problem.Commands, command) || !slices.ContainsFunc(f.Evidence, func(e Evidence) bool {
			return e.CommandID == command && slices.Contains(f.Claims[0].EvidenceIDs, e.ID)
		}) {
			t.Errorf("missing linked command %s: %v", command, f.Problem.Commands)
		}
	}
	if !slices.ContainsFunc(f.Evidence, func(e Evidence) bool {
		return e.Kind == "tool" && deref(e.JSONPointer) == "/result/problems/1" && slices.ContainsFunc(r.Artifacts, func(a Artifact) bool {
			return a.ID == e.ArtifactID && deref(a.TaskKey) == "stage.app"
		})
	}) {
		t.Error("no pointer to the original app record")
	}
	if len(r.Analysis.Priorities) != 1 || r.Analysis.Priorities[0].FindingID != f.ID ||
		r.Analysis.Priorities[0].Reason != "먼저 확인할 사유" || !slices.Equal(r.Summary.Priorities, []string{f.ID}) {
		t.Errorf("original IDs did not converge: %v", r.Analysis.Priorities)
	}
	for _, checked := range r.Analysis.Checklist {
		if checked.ID == "create-loan" && (slices.Contains(checked.FindingIDs, "problem_"+repeatedLimit) ||
			!slices.Contains(checked.FindingIDs, f.ID)) {
			t.Errorf("checklist links: %v", checked.FindingIDs)
		}
	}
	if !strings.Contains(string(RenderMarkdownAt(r, "d", Korean, DetailFull)), stageTitle(r, "test")+" · "+stageTitle(r, "app")) {
		t.Error("the two sources are not both visible")
	}
	if err := ValidateStored(Project(r, false)); err != nil {
		t.Fatal(err)
	}
}

func TestReviewGroupingRequiresTheSameObservedCause(t *testing.T) {
	for _, variant := range []string{"same", "trigger", "line", "severity", "unconfirmed", "unread"} {
		t.Run(variant, func(t *testing.T) {
			s := newStagesRun(t)
			s.peer = true
			e, v := repeatProblem(t, s, "app")
			e["title"] = "최대 대여 수량을 넘는다"
			first := s.entry(t, "recheck", "verdicts", "problem_id", limitProblem)
			first["locations"] = []any{"app/loans.py:39"}
			v["locations"] = []any{"app/loans.py:37-44"}
			topic := domain.Digest([]byte("same trigger and effect"))
			s.causes = []stagedoc.Cause{{ProblemID: limitProblem, Location: "app/loans.py:39", Signature: topic}, {ProblemID: repeatedLimit, Location: "app/loans.py:39", Signature: topic}}
			switch variant {
			case "trigger":
				s.causes[1].Signature = domain.Digest([]byte("other trigger"))
			case "line":
				s.causes[1].Location = "app/loans.py:43"
			case "severity":
				e["severity"] = "high"
			case "unconfirmed":
				v["verdict"] = "unconfirmed"
			case "unread":
				v["locations"] = []any{"app/loans.py:41"}
			}
			r := s.build(t)
			ids := r.Analysis.Results.Error.FindingIDs
			if !slices.Contains(ids, "problem_"+limitProblem) || slices.Contains(ids, "problem_"+repeatedLimit) != (variant != "same") {
				t.Fatalf("unexpected ids %v", ids)
			}
			if variant == "same" {
				f := r.finding(t, "problem_"+limitProblem)
				for _, id := range []string{"C8", "C11", "C50"} {
					if !slices.Contains(f.Problem.Commands, id) {
						t.Errorf("lost %s", id)
					}
				}
			}
		})
	}
}

func TestKeepDistinctProblemsAtSamePlace(t *testing.T) {
	for _, field := range []string{"title", "condition", "impact", "fix", "checklist_id", "promise_id", "severity", "verdict", "stage", "locations"} {
		t.Run(field, func(t *testing.T) {
			s := newStagesRun(t)
			stage := "app"
			if field == "stage" {
				stage = "test"
			}
			e, v := repeatProblem(t, s, stage)
			switch field {
			case "title", "condition", "impact", "fix":
				e[field] = e.str(field) + " 다른 문제"
			case "checklist_id":
				e[field] = "list-books"
			case "promise_id":
				e[field] = "lend-book"
			case "severity":
				e[field] = "high"
			case "verdict":
				v[field] = "unconfirmed"
			case "locations":
				e[field] = []any{"app/loans.py:31-46"}
			}
			r := s.build(t)
			for _, id := range []string{limitProblem, repeatedLimit} {
				if !slices.Contains(r.Analysis.Results.Error.FindingIDs, "problem_"+id) {
					t.Errorf("%s disappeared", id)
				}
			}
		})
	}
}

func TestCombinedReferencesKeepOriginalRecords(t *testing.T) {
	original := entry{"problem_id": "two", "problem_ids": []any{"one", "two", "other"}}
	p := &foundProblem{f: Finding{Problem: &FindingProblem{ID: "one"}}}
	s := stagesRead{byID: map[string]*foundProblem{"one": p, "two": p}}
	got := s.relatedProblems(original)
	if got.str("problem_id") != "one" || !slices.Equal(got.strs("problem_ids"), []string{"one", "other"}) ||
		original.str("problem_id") != "two" || len(original.strs("problem_ids")) != 3 {
		t.Fatalf("got %v, original %v", got, original)
	}
}

func TestStagedPriorityProjections(t *testing.T) {
	for _, s := range []*stagesRun{newStagesRun(t), newStagedPullRequest(t), continuedRun(t, newStagesRun(t).build(t))} {
		r := s.build(t)
		var ids []string
		for _, p := range r.Analysis.Priorities {
			ids = append(ids, p.FindingID)
		}
		if len(ids) < 2 || !slices.Equal(ids, r.Summary.Priorities) || !slices.Equal(ids, r.Overview.Opening.Actions) {
			t.Fatalf("inconsistent order %v %v %v", ids, r.Summary.Priorities, r.Overview.Opening.Actions)
		}
		f := FirstProblems(r)
		if len(f) != len(ids) || f[0].ID != ids[0] {
			t.Fatalf("different priority in PR")
		}
		slices.Reverse(r.Summary.Priorities)
		if ValidateStored(r) == nil {
			t.Error("accepted a reordered projection")
		}
	}
	s := newStagedPullRequest(t)
	s.set("summary", "priorities", []any{})
	r := s.build(t)
	if len(r.Analysis.Priorities) == 0 || !slices.Equal(r.Summary.Priorities, r.Overview.Opening.Actions) {
		t.Fatal("missing fallback")
	}
	for _, p := range r.Analysis.Priorities {
		if p.Reason != textPriorityOrder || !slices.Contains(r.Analysis.Results.Of(r.finding(t, p.FindingID).Problem.ResultItem).FindingIDs, p.FindingID) {
			t.Fatalf("outside problem %s", p.FindingID)
		}
	}
}

// A promise in a manual can be contradicted by a test. The staged
// priority stands even when every code quotation comes from a test.
func TestPriorityWithTestEvidence(t *testing.T) {
	s := assessmentRun(t)
	for _, id := range []string{"extend-closed", "branch-delay"} {
		s.entry(t, "code_review", "problems", "id", id)["locations"] = []any{"README.md:5-7"}
		s.entry(t, "recheck", "verdicts", "problem_id", id)["locations"] = []any{"tests/test_loans.py:8"}
	}
	setup := s.amend
	s.amend = func(d *stagedoc.Document) {
		setup(d)
		if d.Stage == "summary" {
			d.Conversations[0].Editorial.Notes[1].Source = "README.md:5-7"
		}
	}
	r := s.build(t)
	const priority = "problem_extend-closed"
	const pending = "problem_branch-delay"
	if !findingTestCode(r.finding(t, priority)) || !slices.Contains(r.Summary.Priorities, priority) {
		t.Fatal("missing test-backed priority")
	}
	for _, code := range []bool{true, false} {
		p := Project(r, code)
		o := p.Overview.Opening
		if !slices.Equal(o.Actions, r.Summary.Priorities) || !slices.Equal(o.Secondary, []string{pending}) ||
			!slices.Equal(o.Actions, p.Analysis.Assessment.Actions) {
			t.Fatalf("code %v: actions %v, secondary %v", code, o.Actions, o.Secondary)
		}
		if err := validateOpening(p); err != nil {
			t.Fatal(err)
		}
	}
	r.Overview.Opening.Secondary = append(r.Overview.Opening.Secondary, priority)
	if validateOpening(r) == nil || ValidateStored(r) == nil {
		t.Fatal("accepted an ID in both lists")
	}
}

func TestPrioritySummaryKeepsFirstFiveActionableChoices(t *testing.T) {
	s := newStagesRun(t)
	order := []string{"doc-overdue-mail-missing", "review-delete-book-any-member", "doc-import-encoding-cp949", "review-create-loan-double-lend", "test-create-loan-limit", "static-return-loan-undefined-name", "app-list-books-narrow-title-hidden"}
	var rows []any
	var ids []string
	for i, id := range order {
		rows = append(rows, map[string]any{"order": i + 1, "problem_id": id, "reason": "먼저 볼 문제"})
		ids = append(ids, "problem_"+id)
	}
	s.set("summary", "priorities", rows)
	r := s.build(t)
	if len(r.Analysis.Priorities) != 7 || !slices.Equal(r.Summary.Priorities, ids[:5]) || !slices.Equal(r.Overview.Opening.Actions, ids[:5]) {
		t.Fatalf("priorities = %v, %v, %v", r.Analysis.Priorities, r.Summary.Priorities, r.Overview.Opening.Actions)
	}
	slices.Reverse(r.Summary.Priorities)
	slices.Reverse(r.Overview.Opening.Actions)
	if ValidateStored(r) == nil {
		t.Fatal("accepted two lists disagreeing with the source order")
	}
}

func TestEmptyCoverageAndFoldedCounts(t *testing.T) {
	r := newStagesRun(t).build(t)
	p := analysisPage{v: secView{view: view{R: r, L: Korean}}, l: Korean, stages: map[string]string{"static_analysis": "정적 분석"}, statuses: map[string]string{}}
	for _, c := range []struct {
		status string
		total  int
		want   string
	}{
		{StageNotDone, 0, "미실행"}, {StageDone, 0, "도구 결과 없음"}, {StageNotApplicable, 0, "대상 없음"}, {StagePartial, 0, "확인 불가"}, {StageNotDone, 8, "8개를 읽지 못함"}, {StageDone, 8, "0/8"},
	} {
		p.statuses["static_analysis"] = c.status
		text := p.lookedAt([]AnalysisLookedAt{{Stage: "static_analysis", Unit: lookedToolResults, Total: c.total}})
		if !strings.Contains(text, c.want) || strings.Contains(text, "0/0") {
			t.Errorf("%s, %d: %s", c.status, c.total, text)
		}
	}
	if text := p.problemCount(AnalysisProblems{Count: 3, Folded: 3}); !strings.Contains(text, "펼쳐 둔 문제 0개") {
		t.Error(text)
	}
}

func TestUnsettledProblemKeepsPreviousBasis(t *testing.T) {
	r := continuedRun(t, newStagesRun(t).build(t)).build(t)
	f := r.finding(t, "problem_app-list-books-narrow-title-hidden")
	f.Problem.Verdict = VerdictUnconfirmed
	notes := problemNotes(Korean, r, f)
	for _, key := range []string{"earlier_basis", "pending", "verdict_reason"} {
		if !slices.ContainsFunc(notes, func(note secItem) bool { return note.Label == Korean.Label("analysis.problem."+key) && note.Text != "" }) {
			t.Errorf("missing %s", key)
		}
	}
}
