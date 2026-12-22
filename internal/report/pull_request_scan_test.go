package report

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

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
