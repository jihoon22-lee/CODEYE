package prcomment

import (
	"context"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"

	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// TC-637: when the report folded two review scopes' findings of one defect
// (report.MergedFinding), a pull request comment an earlier run posted under
// the folded finding's fingerprint counts for the finding that shows it now:
// it is not commented twice. A row of the folded fingerprint is paired only
// after every item that carries that fingerprint itself, so a listed
// occurrence never loses its row to the finding that folded another one.
func TestLineCommentsOfAFoldedFindingAreNotRepeated(t *testing.T) {
	shown := finding(1, "high", "svc/a.go", 2, 2)
	shown.MergedFindings = []report.MergedFinding{{ID: "review_s001_investigate_1", TaskKey: "review.investigate.s001", Severity: "high",
		Title: "t", Condition: "c", Impact: "i", Evidence: []report.MergedEvidence{{ID: "ev_1", Kind: "code"}}, CounterevidenceIDs: []string{}, Fingerprint: fp(2), FingerprintBasis: &report.FingerprintBasis{Scheme: "fp2", Producer: "model"}}}
	earlier := postgres.InlineComment{ID: "row-1", Fingerprint: fp(2), Ordinal: 1, Path: "svc/a.go", LocationStart: 2, LocationEnd: 2, State: postgres.InlinePosted}
	matched, next := matchOccurrences([]report.Finding{shown}, []postgres.InlineComment{earlier})
	if row, ok := matched[0]; !ok || row.ID != "row-1" {
		t.Fatalf("the folded finding's comment is not counted: %v", matched)
	}
	if next[fp(1)] != 0 {
		t.Fatalf("ordinals %v", next)
	}
	// The folded fingerprint is listed too (another occurrence): it keeps
	// its own row, and the finding that folded one is a new occurrence.
	listed := finding(2, "high", "svc/a.go", 30, 30)
	matched, _ = matchOccurrences([]report.Finding{shown, listed}, []postgres.InlineComment{earlier})
	if _, ok := matched[0]; ok || matched[1].ID != "row-1" {
		t.Fatalf("the listed occurrence lost its row: %v", matched)
	}
	// Without a fold nothing changes: another fingerprint's row is no match.
	plain := finding(1, "high", "svc/a.go", 2, 2)
	if matched, _ := matchOccurrences([]report.Finding{plain}, []postgres.InlineComment{earlier}); len(matched) != 0 {
		t.Fatalf("matched across fingerprints: %v", matched)
	}
}

// TC-642: a comment on a finding into which others were folded covers
// their occurrences: when a later report lists them on their own (the fold
// came apart), they count as commented and nothing is sent again, also when
// a folded finding shares the fingerprint of the one that showed it (no
// second occurrence of that fingerprint is commented). A new occurrence of a
// covered fingerprint is still commented.
func TestLineCommentCoversTheFoldedFindings(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}, {22, 24}}})
	m := newMem()
	p := inlinePoster(fake, m)
	ctx := context.Background()
	c := github.New(fake.URL, token)
	merged := func(slot string, fpn int) report.MergedFinding {
		return report.MergedFinding{ID: "review_" + slot + "_investigate_1", TaskKey: "review.investigate." + slot, Title: "t", Condition: "c", Impact: "i",
			Severity: "high", Evidence: []report.MergedEvidence{{ID: "ev_1", Kind: "code"}}, CounterevidenceIDs: []string{}, Fingerprint: fp(fpn),
			FingerprintBasis: &report.FingerprintBasis{Scheme: "fp2", Producer: "model"}}
	}
	shown := finding(1, "high", "svc/a.go", 2, 2)
	shown.MergedFindings = []report.MergedFinding{merged("s001", 2), merged("s002", 1)}
	res := p.inline(ctx, c, "codeye-bot", job(runA, headA, 1), source(runA, 10), &report.Report{Findings: []report.Finding{shown}}, headA, false)
	reviews := fake.Reviews("acme/widget", 7)
	if res.outcome.Posted != 1 || len(reviews) != 1 || len(reviews[0].Comments) != 1 {
		t.Fatalf("first %+v", res.outcome)
	}
	rows := m.postedRows()
	if len(rows) != 3 {
		t.Fatalf("rows %+v", rows)
	}
	for _, row := range rows {
		if row.CommentID == nil || !strings.Contains(reviews[0].Comments[0].Body, InlineMarker(row.ID)) {
			t.Fatalf("row %+v is not the comment's", row)
		}
	}
	// The fold came apart: the three findings are listed on their own.
	apart := []report.Finding{finding(1, "high", "svc/a.go", 2, 2), finding(2, "high", "svc/a.go", 3, 3), finding(1, "high", "svc/a.go", 4, 4)}
	apart[1].ID, apart[2].ID = "review_s001_investigate_1", "review_s002_investigate_1"
	res = p.inline(ctx, c, "codeye-bot", job(runB, headA, 1), source(runB, 10), &report.Report{Findings: apart}, headA, false)
	if res.outcome.Posted != 0 || res.outcome.Already != 3 || len(fake.Reviews("acme/widget", 7)) != 1 {
		t.Fatalf("apart %+v, %d reviews", res.outcome, len(fake.Reviews("acme/widget", 7)))
	}
	// A new occurrence of a covered fingerprint is still commented.
	more := append(apart, finding(2, "high", "svc/a.go", 22, 22))
	more[3].ID = "review_s003_investigate_1"
	runC := "cccccccc-0000-4000-8000-000000000003"
	res = p.inline(ctx, c, "codeye-bot", job(runC, headA, 1), source(runC, 10), &report.Report{Findings: more}, headA, false)
	if res.outcome.Posted != 1 || res.outcome.Already != 3 {
		t.Fatalf("new occurrence %+v", res.outcome)
	}
}
