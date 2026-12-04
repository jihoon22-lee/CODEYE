package report

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// scanRecord is a review record of a pull request whose requests sent one
// removed block; scanned says whether the node's secrets analyzer had
// scanned its merge-base text.
func scanRecord(scanned bool) *record.Record {
	lim := []string{record.LimRemovedPatternScreened}
	ref := &record.ChangeRef{BaseSHA: strings.Repeat("1", 40), HeadSHA: strings.Repeat("2", 40), MergeBase: strings.Repeat("3", 40), Digest: strings.Repeat("a", 64),
		Files: 1, Removed: 3, Level: record.ChangeLevelFull, FilesListed: 1, Description: record.DescriptionNone,
		RemovedBlocks: []record.RemovedBlock{{Path: "a.go", Start: 1, End: 3}}}
	if scanned {
		lim = append(lim, record.LimRemovedSecretScanned)
		ref.BaseScan = &record.BaseScanRef{Analyzer: "gitleaks", Files: 1, Clean: 1}
	}
	return &record.Record{Limitations: lim, ChangeContext: ref}
}

// TC-807: the change block says the removed lines were scanned by the
// secrets analyzer only when every record that sent removed lines says so;
// a run that mixes an older node's records keeps only the pattern screen.
func TestSecretScannedOnlyWhenEveryRecordSaysSo(t *testing.T) {
	if c := pullRequestChange([]*record.Record{scanRecord(true), scanRecord(true)}); !slices.Contains(c.Limitations, record.LimRemovedSecretScanned) {
		t.Fatalf("all scanned %v", c.Limitations)
	}
	for _, recs := range [][]*record.Record{{scanRecord(true), scanRecord(false)}, {scanRecord(false), scanRecord(true)}} {
		c := pullRequestChange(recs)
		if slices.Contains(c.Limitations, record.LimRemovedSecretScanned) || !slices.Contains(c.Limitations, record.LimRemovedPatternScreened) {
			t.Fatalf("mixed %v", c.Limitations)
		}
	}
}

// TC-807: the change scope names the flagged merge-base files by path and
// rule (never a value), the rest as a count, and the not-scanned reasons by
// their labels, not their codes.
func TestBaseScanParagraphs(t *testing.T) {
	c := &PullRequestChange{State: ChangeComputed, MergeBase: strings.Repeat("3", 40), Level: record.ChangeLevelFull, Description: record.DescriptionNone, Limitations: []string{},
		BaseScan: &record.BaseScanRef{Analyzer: "gitleaks", Files: 25, Clean: 1, Flagged: 22, Findings: 22, NotScanned: 2,
			NotScannedReasons: []string{"size_budget", "tool_not_configured"}}}
	for i := range record.MaxBaseScanFlags {
		c.BaseScan.FlaggedFiles = append(c.BaseScan.FlaggedFiles, record.BaseScanFlag{Path: "cfg/f" + string(rune('a'+i)) + ".go", Rules: []string{"sidekiq-secret"}})
	}
	if !c.BaseScan.Valid() {
		t.Fatal("invalid scan")
	}
	text := strings.Join(changeParas(c, Korean), "\n")
	for _, want := range []string{"cfg/fa.go(규칙 sidekiq-secret)", "그 밖에 2개", Korean.Labels["pr.base_reason.size_budget"], Korean.Labels["pr.base_reason.tool_not_configured"]} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "tool_not_configured") {
		t.Errorf("a raw reason code: %s", text)
	}
}
