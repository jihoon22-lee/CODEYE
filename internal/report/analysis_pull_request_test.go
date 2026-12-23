package report

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// newStagedPullRequest is the fixture's run of a pull request that changes how
// a book is lent and one line of the README: two of its problems are on
// changed code, one on the changed line of the document, the others are not.
func newStagedPullRequest(t *testing.T) *stagesRun {
	t.Helper()
	s := newStagesRun(t)
	s.pull = testPin(domain.PullRequestFile{Path: "app/loans.py", Status: "modified", LinesKnown: true, Lines: [][2]int{{36, 42}}},
		domain.PullRequestFile{Path: "README.md", Status: "modified", LinesKnown: true, Lines: [][2]int{{23, 23}}}, domain.PullRequestFile{Path: "app/export.py", Status: "removed"})
	s.change = &stagedoc.Change{MergeBase: strings.Repeat("3", 40), DiffSHA256: strings.Repeat("d", 64), Files: 3, Told: 3, Added: 8, Removed: 41, Limitations: []string{},
		BaseScan: &record.BaseScanRef{Analyzer: "gitleaks", Files: 2, Clean: 2}, Near: []string{"app/loans.py:39", "app/loans.py:31-46", "README.md:23"},
		Promises: []string{"lend-book", "loan-limit", "overdue-mail"}}
	drop := func(stage, list, field string, values ...string) {
		s.set(stage, list, slices.DeleteFunc(slices.Clone(s.list(stage, list)), func(e any) bool { return slices.Contains(values, entry(e.(map[string]any)).str(field)) }))
	}
	drop("conformance", "checks", "promise_id", "install-steps", "import-encoding", "admin-delete", "data-path-setting")
	drop("conformance", "problems", "id", "doc-import-encoding-cp949")
	drop("recheck", "verdicts", "problem_id", "doc-import-encoding-cp949")
	return s
}

// TC-1767: a report of a pull request's analysis by stages tells the problems
// of the change from the others, lists the promises the change concerns and
// says what the stages were handed. The example is what the builder writes;
// CODEYE_UPDATE_EXAMPLES=1 rewrites it.
func TestStagedPullRequestReport(t *testing.T) {
	r := newStagedPullRequest(t).build(t)
	want := map[string][2][]string{
		ItemError: {{"problem_review-create-loan-double-lend", "problem_app-list-books-narrow-title-hidden", "problem_test-create-loan-limit"},
			{"problem_static-return-loan-undefined-name", "problem_review-import-books-partial-save"}},
		ItemVulnerability: {{}, {"problem_review-delete-book-any-member"}},
		ItemDocGap:        {{"problem_doc-overdue-mail-missing"}, nil},
		ItemImprovement:   {{}, {"problem_load-list-books-slow", "problem_review-list-books-page-over-end", "problem_test-import-books-untested"}},
	}
	for item, w := range want {
		x := r.Analysis.Results.Of(item)
		if !slices.Equal(x.FindingIDs, w[0]) || !slices.Equal(x.OutsideFindingIDs, w[1]) || x.Count != len(w[0]) || x.Unconfirmed != 0 {
			t.Errorf("%s: %v, outside %v", item, x.FindingIDs, x.OutsideFindingIDs)
		}
	}
	if p := r.Analysis.Results.Vulnerability; len(p.WrongFindingIDs) != 1 {
		t.Errorf("a wrong problem stays with the wrong ones: %+v", p)
	}
	if got := r.Analysis.Priorities; len(got) != 2 || got[0].FindingID != "problem_review-create-loan-double-lend" || got[1].FindingID != "problem_test-create-loan-limit" {
		t.Errorf("to see first: %+v", got)
	}
	var promises []string
	for _, p := range r.Analysis.Promises {
		promises = append(promises, p.ID+" "+p.Result)
	}
	if c := r.Analysis.Results.DocGap.Promises; !slices.Equal(promises, []string{"lend-book partial", "loan-limit different", "overdue-mail missing", "admin-delete not_tried"}) || c.OutsideChange != 3 || c.NotTried != 1 {
		t.Errorf("%v %+v", promises, c)
	}
	pr := r.PullRequest
	if c := pr.Change; c.State != ChangeComputed || c.Level != record.ChangeLevelMap || c.FilesChanged != 3 || c.FilesListed != 3 || c.LinesAdded != 8 || c.LinesRemoved != 41 || c.RemovedBlocks != 0 || c.BaseScan == nil || c.BaseScan.Clean != 2 {
		t.Errorf("%+v", c)
	}
	if pr.Review.SentToModel != nil || !slices.Contains(r.Coverage.Notes, NotePullRequestChange) || slices.Contains(r.Coverage.Notes, NotePullRequestFocus) {
		t.Errorf("%+v %v", pr.Review, r.Coverage.Notes)
	}
	for _, detail := range []string{DetailSummary, DetailFull} {
		page, err := RenderHTMLAt(r, "d", Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		for name, text := range map[string]string{"markdown": string(RenderMarkdownAt(r, "d", Korean, detail)), "html": string(page)} {
			for _, w := range []string{"이 PR의 변경 밖 2건", "이 PR과 관련 없음 3", "333333333333부터 바뀐 파일 3개(추가 8줄, 삭제 41줄)와 관련된 것만 분석했습니다", "이 PR의 문제 4건, 이 PR의 변경 밖 문제 6건", "삭제된 파일은 1개입니다", "바뀌기 전 파일 2개를"} {
				if !strings.Contains(strings.ReplaceAll(text, "\\", ""), w) {
					t.Errorf("%s %s does not say %q", detail, name, w)
				}
			}
			for _, w := range []string{"AI 검토를 하지 않아", "변경 파일을 먼저 검토", "AI에 보냈습니다", "검토 기록에 변경 내용이 없습니다"} {
				if strings.Contains(text, w) {
					t.Errorf("%s %s says %q", detail, name, w)
				}
			}
		}
	}
	if p := Project(r, false); !slices.Equal(p.Analysis.Results.Error.OutsideFindingIDs, r.Analysis.Results.Error.OutsideFindingIDs) || p.Analysis.Results.DocGap.Promises.OutsideChange != 3 {
		t.Error("the code-free export loses what is outside the change")
	}

	got, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	const name = "../../examples/report-stages-pull-request.json"
	if os.Getenv("CODEYE_UPDATE_EXAMPLES") == "1" {
		if err := os.WriteFile(name, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, stored) {
		t.Fatalf("%s is not what the builder writes; rerun with CODEYE_UPDATE_EXAMPLES=1", name)
	}
	if _, err := Unmarshal(stored); err != nil {
		t.Fatal(err)
	}
}

// TC-1767: what the report says when the lines of the change are not known,
// when the pull request was too large to compare, and when no stage left a
// record.
func TestStagedPullRequestWithoutADiff(t *testing.T) {
	s := newStagedPullRequest(t)
	s.change = &stagedoc.Change{Unavailable: source.ChangeMergeBaseNotFound, Files: 2, Told: 2, Limitations: []string{}, Near: s.change.Near, Promises: s.change.Promises}
	r := s.build(t)
	if c := r.PullRequest.Change; c.State != ChangeUnavailable || c.Unavailable != source.ChangeMergeBaseNotFound || c.FilesChanged != 0 {
		t.Errorf("%+v", c)
	}
	says := func(r Report, want string) {
		t.Helper()
		if md := string(RenderMarkdownAt(r, "d", Korean, DetailSummary)); !strings.Contains(strings.ReplaceAll(md, "\\", ""), want) {
			t.Errorf("the summary does not say %q", want)
		}
	}
	says(r, "바뀐 줄을 계산하지 못해(merge base를 찾지 못함) 바뀐 파일 2개 전체를 이 PR의 변경으로 보았습니다.")

	s = newStagedPullRequest(t)
	s.change.Limitations, s.change.Files, s.change.Told = []string{source.ChangeHunksNotComputed}, 450, 400
	r = s.build(t)
	if c := r.PullRequest.Change; c.Level != record.ChangeLevelFiles || !slices.Equal(c.Limitations, []string{source.ChangeHunksNotComputed}) {
		t.Errorf("%+v", c)
	}
	says(r, "바뀐 파일 50개는 단계에 알리지 않았습니다. 저장소 설정이 제외했거나 한 번에 알리는 수를 넘은 파일입니다.")

	s = newStagedPullRequest(t)
	for _, st := range fixtureStages {
		s.noRecord[st.id], s.status[st.id] = true, "failed"
	}
	r = s.build(t)
	if c := r.PullRequest.Change; c.State != ChangeNotRecorded {
		t.Errorf("%+v", c)
	}
	says(r, "단계가 남긴 기록이 없어 무엇을 보았는지 알 수 없습니다.")
}

// TC-1767: a problem stands outside the change only in a pull request's
// report, once, and only when it has a place.
func TestProblemsOutsideTheChangeAreChecked(t *testing.T) {
	for name, edit := range map[string]func(*Report){
		"no pull request": func(r *Report) { r.PullRequest = nil },
		"in both lists": func(r *Report) {
			x := &r.Analysis.Results.Error
			x.OutsideFindingIDs = append(slices.Clone(x.OutsideFindingIDs), x.FindingIDs[0])
		},
		"in no list": func(r *Report) { r.Analysis.Results.Vulnerability.OutsideFindingIDs = nil },
		"a problem of no place": func(r *Report) {
			x := &r.Analysis.Results.Error
			i := slices.IndexFunc(x.FindingIDs, func(id string) bool { return len(r.finding(t, id).Locations) == 0 })
			x.OutsideFindingIDs, x.FindingIDs, x.Count = append(slices.Clone(x.OutsideFindingIDs), x.FindingIDs[i]), slices.Delete(slices.Clone(x.FindingIDs), i, i+1), 2
		},
	} {
		r := newStagedPullRequest(t).build(t)
		edit(&r)
		if validateAnalysis(r, &rules{}) == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}
