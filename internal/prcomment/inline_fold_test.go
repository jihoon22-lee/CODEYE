package prcomment

import (
	"testing"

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
		EvidenceIDs: []string{"ev_1"}, CounterevidenceIDs: []string{}, Fingerprint: fp(2), FingerprintBasis: &report.FingerprintBasis{Scheme: "fp2", Producer: "model"}}}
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
