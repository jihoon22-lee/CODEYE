package prcomment

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// notFoundAgainText starts the sentence on the earlier line comments whose
// problem did not come up again.
const notFoundAgainText = "이전 분석이 단 변경 줄 댓글"

// elsewhere is the staged report with the problems of app/loans.py found in
// another file instead, under identities that share nothing with theirs: to an
// earlier report of app/loans.py they are not found again.
func elsewhere(t *testing.T) report.Report {
	t.Helper()
	raw := string(readExampleReport(t, "report-stages-pull-request.json"))
	n := 0
	for _, f := range stagedReport(t).Findings {
		if len(f.Locations) == 0 || f.Locations[0].Path != "app/loans.py" {
			continue
		}
		n++
		raw = strings.ReplaceAll(raw, f.Fingerprint, fp(n))
		if b := f.FingerprintBasis; b != nil && b.MoveKey != "" {
			raw = strings.ReplaceAll(raw, b.MoveKey, fp(100+n))
		}
	}
	r, err := report.Unmarshal([]byte(strings.ReplaceAll(raw, "app/loans.py", "app/limits.py")))
	if err != nil {
		t.Fatal(err)
	}
	x := stage(t, r, "test")
	x.Status, x.Reason, x.Unblock = report.StageDone, "", ""
	return r
}

// inLoans moves the problem id to the declaration symbol of app/loans.py.
func inLoans(r report.Report, id, symbol string) report.Report {
	f := &r.Findings[slices.IndexFunc(r.Findings, func(f report.Finding) bool { return f.ID == id })]
	f.Locations[0].Path = "app/loans.py"
	f.FingerprintBasis.Paths, f.FingerprintBasis.Symbols = []string{"app/loans.py"}, []string{symbol}
	return r
}

// pushed is a pull request whose first commit was analyzed and commented on
// (two problems of app/loans.py and one of README.md) and whose second commit
// changed the commented lines of app/loans.py.
type pushed struct {
	fake *githubtest.Server
	m    *memStore
	p    *Poster
	// limit is the project's line-comment limit.
	limit int
}

func newPushed(t *testing.T) *pushed {
	t.Helper()
	files := []githubtest.File{
		{Filename: "app/loans.py", Status: "modified", Patch: patchOf("@@ -36,3 +36,7 @@", " a", "+b", "+c", "+d", "+e", " f", " g")},
		{Filename: "README.md", Status: "modified", Patch: patchOf("@@ -23,1 +23,1 @@", "-old", "+new")}}
	s := &pushed{fake: inlineFake(t, headA, files, map[string][][2]int{"app/loans.py": {{36, 42}}, "README.md": {{23, 23}}}), m: newMem(), limit: 10}
	s.p = inlinePoster(s.fake, s.m)
	if o := s.analyze(t, runA, headA, 100, stagedReport(t)); o.Inline.Posted != 3 {
		t.Fatalf("the first run posted %+v", o.Inline)
	}
	s.fake.SetHead("acme/widget", 7, headB)
	s.fake.SetOutdated("acme/widget", 7, "app/loans.py", true)
	return s
}

// analyze publishes r as the report of run and posts its comment.
func (s *pushed) analyze(t *testing.T, run, head string, version int64, r report.Report) postgres.CommentOutcome {
	t.Helper()
	body, err := report.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	s.m.versions[run] = version
	s.m.sources[run] = storedSource(postgres.CommentPreview{RunID: run, ProjectID: project, Pin: pin(head, true), Version: version, ReportRevision: 1, ReportBody: body, InlineLimit: s.limit})
	s.m.due = append(s.m.due, postgres.CommentJob{RunID: run, ProjectID: project, Pin: pin(head, true), Version: version, Attempts: 1, ReportRevision: 1})
	if _, err := s.p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if o := s.m.outcomes[run]; o.State != postgres.CommentPosted {
		t.Fatalf("the comment of %s: %+v", run, o)
	}
	return s.m.outcomes[run]
}

func (s *pushed) body() string { return s.fake.Comments("acme/widget", 7)[0].Body }

// TC-1836: a push changes the commented lines and the next analysis does not
// find the problems again: the result comment names those line comments with
// their addresses. The one whose problem is still there is counted as before,
// and nothing is written to the earlier comments.
func TestResultCommentNamesProblemsNotFoundAgain(t *testing.T) {
	s := newPushed(t)
	if strings.Contains(s.body(), notFoundAgainText) {
		t.Errorf("the first run speaks of an earlier one:\n%s", s.body())
	}
	writes := s.fake.Writes()
	s.analyze(t, runB, headB, 200, elsewhere(t))
	body := s.body()
	t.Logf("%s", body)
	lines := s.fake.Reviews("acme/widget", 7)[0].Comments
	want := "- " + notFoundAgainText + " 가운데 2건은 그 뒤에 줄이 바뀌었고, 이번 분석에서 같은 문제가 나오지 않았습니다. 고쳐졌다면 대화를 닫아도 됩니다: "
	for i, c := range lines[:2] {
		if i > 0 {
			want += ", "
		}
		want += "[`" + c.Path + ":" + []string{"40", "39"}[i] + "`](https://github.com/acme/widget/pull/7#discussion_r" + strconv.FormatInt(c.ID, 10) + ")"
	}
	if !strings.Contains(body, want+"\n") {
		t.Errorf("the comment lacks\n%s", want)
	}
	if !strings.Contains(body, "변경 줄 댓글: 확인된 문제 1건에 변경 줄 댓글이 있습니다(이번 분석 0건, 이전 분석 1건).") {
		t.Errorf("the problem still there is not counted:\n%s", body)
	}
	if n := s.fake.Writes() - writes; n != 1 {
		t.Errorf("%d writes besides the result comment", n-1)
	}
	// Another attempt writes the same text.
	s.analyze(t, runB, headB, 200, elsewhere(t))
	if s.body() != body {
		t.Errorf("another attempt says something else:\n%s", s.body())
	}
}

// TC-1837: what does not show that a problem is gone keeps the line out: the
// same commit, a comment whose lines still stand, a problem that may be the
// same one under another name, a stage that did not finish or worked in
// another way, a newer run, an earlier report that cannot be read, a deleted
// comment, line comments turned off. None of it changes the outcome of the
// result comment.
func TestResultCommentKeepsQuietWithoutProofThatAProblemIsGone(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, s *pushed) report.Report{
		"the problem moved to another file": func(t *testing.T, s *pushed) report.Report {
			r, old := elsewhere(t), stagedReport(t)
			for i, f := range old.Findings {
				if b := f.FingerprintBasis; b != nil && r.Findings[i].FingerprintBasis != nil {
					r.Findings[i].FingerprintBasis.MoveKey = b.MoveKey
				}
			}
			return r
		},
		"a problem of the same item in the file": func(t *testing.T, s *pushed) report.Report {
			return inLoans(elsewhere(t), "problem_review-import-books-partial-save", "return_loan")
		},
		"a problem of the same function under another item": func(t *testing.T, s *pushed) report.Report {
			return inLoans(elsewhere(t), "problem_review-list-books-page-over-end", "create_loan")
		},
		"the stage did not finish": func(t *testing.T, s *pushed) report.Report {
			r := elsewhere(t)
			x := stage(t, r, "code_review")
			x.Status, x.Reason = report.StagePartial, "시간이 모자랐다"
			return r
		},
		// The two problems are of one function and share an identity.
		"the stage of one of the two did not finish": func(t *testing.T, s *pushed) report.Report {
			r := elsewhere(t)
			x := stage(t, r, "test")
			x.Status, x.Reason = report.StagePartial, "시간이 모자랐다"
			return r
		},
		"another guide": func(t *testing.T, s *pushed) report.Report {
			r := elsewhere(t)
			for _, id := range []string{"code_review", "test"} {
				stage(t, r, id).GuideSHA256 = strings.Repeat("8", 64)
			}
			return r
		},
		"the lines still stand": func(t *testing.T, s *pushed) report.Report {
			s.fake.SetOutdated("acme/widget", 7, "app/loans.py", false)
			return elsewhere(t)
		},
		"the comments were deleted": func(t *testing.T, s *pushed) report.Report {
			s.fake.DeleteReviewComments("acme/widget", 7)
			return elsewhere(t)
		},
		"the earlier report is broken": func(t *testing.T, s *pushed) report.Report {
			src := s.m.sources[runA]
			src.ReportSHA256 = domain.Digest([]byte("other"))
			s.m.sources[runA] = src
			return elsewhere(t)
		},
		"the earlier report is gone": func(t *testing.T, s *pushed) report.Report {
			delete(s.m.sources, runA)
			return elsewhere(t)
		},
		"the database fails": func(t *testing.T, s *pushed) report.Report {
			s.m.failSide = errors.New("database down")
			return elsewhere(t)
		},
		"GitHub refuses the listing": func(t *testing.T, s *pushed) report.Report {
			s.fake.FailPrefix, s.fake.FailMethod, s.fake.FailStatus = "/repos/acme/widget/pulls/7/comments", http.MethodGet, 403
			return elsewhere(t)
		},
		"the other run is newer": func(t *testing.T, s *pushed) report.Report {
			src := s.m.sources[runA]
			src.Version = 300
			s.m.sources[runA] = src
			return elsewhere(t)
		},
		"line comments are off": func(t *testing.T, s *pushed) report.Report {
			s.limit = 0
			return elsewhere(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newPushed(t)
			r := change(t, s)
			s.analyze(t, runB, headB, 200, r)
			if strings.Contains(s.body(), notFoundAgainText) {
				t.Errorf("%s", s.body())
			}
		})
	}
	// A push after the analysis: what GitHub shows now is of a commit nobody
	// analyzed.
	s := newPushed(t)
	s.fake.SetHead("acme/widget", 7, strings.Repeat("c", 40))
	s.analyze(t, runB, headB, 200, elsewhere(t))
	if strings.Contains(s.body(), notFoundAgainText) {
		t.Errorf("the head moved:\n%s", s.body())
	}
	// The same commit analyzed again.
	s = newPushed(t)
	s.fake.SetHead("acme/widget", 7, headA)
	s.analyze(t, runB, headA, 200, elsewhere(t))
	if strings.Contains(s.body(), notFoundAgainText) {
		t.Errorf("the same commit:\n%s", s.body())
	}
}

// TC-1836: at most ten of them are named and the rest counted, and one whose
// address GitHub did not give, or that is no address, is named without a link.
func TestEarlierCommentsLine(t *testing.T) {
	l := []EarlierComment{{Path: "a.go", Line: 1, URL: "https://github.com/acme/widget/pull/7#discussion_r1001"}, {Path: "b`.go", Line: 2}, {Path: "c.go", Line: 3, URL: "https://x/) [y](z"}}
	for len(l) < 12 {
		l = append(l, EarlierComment{Path: "d.go", Line: len(l) + 1})
	}
	line := earlierLine(l)
	for _, want := range []string{"가운데 12건은", ": [`a.go:1`](https://github.com/acme/widget/pull/7#discussion_r1001), ", ", `c.go:3`, ", ", `d.go:10` 외 2건"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q lacks %q", line, want)
		}
	}
	if strings.Contains(line, "d.go:11") || strings.Contains(line, "[y]") || earlierLine(nil) != "" {
		t.Errorf("%q", line)
	}
}
