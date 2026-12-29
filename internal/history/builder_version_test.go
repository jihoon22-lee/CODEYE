package history

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// Analysis summaries and additional evidence can change between revisions
// that still compare the same findings by fp2 and rule context.
func TestEarlierBuilderBaselinesAgainstCurrentBuilder(t *testing.T) {
	if report.BuilderVersion != "49" {
		t.Fatalf("builder version %s: revisit this test", report.BuilderVersion)
	}
	for _, version := range []string{"4", "12", "13", "14", "15", "16", "17", "18", "19", "20", "21", "22", "23", "24", "25", "26", "27", "28", "29", "30", "31", "32", "33", "34", "35", "36", "37", "38", "39", "40", "41", "42", "43", "44", "45", "46", "47", "48"} {
		t.Run(version, func(t *testing.T) { checkHistoricalBaseline(t, version) })
	}
}

func checkHistoricalBaseline(t *testing.T, version string) {
	t.Helper()
	gone := vetFinding("f2", "b.go", 9, msg)
	base := vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, vetFinding("f1", "a.go", 5, msg), gone)
	base.Report.Builder.Version = version
	old := vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, vetFinding("f1", "a.go", 5, msg), vetFinding("f3", "c.go", 2, msg))
	old.Report.Builder.Version = version
	cur := old
	cur.Report.Builder.Version = report.BuilderVersion
	cur.Report.Overview = &report.Overview{Sections: []report.OverviewSection{}, Attention: []report.Attention{},
		Opening: &report.OverviewOpening{Lead: report.OpeningLeadNotAssessed, Notes: []report.OpeningNote{{Code: report.OpeningNotAssessed}}, Actions: []string{},
			Notices: []report.Attention{}, Mismatches: []int{}, Candidates: []string{}, Secondary: []string{}, Coverage: []report.OpeningNote{},
			RemainingAttention: []report.Attention{}, RemainingPriorities: []string{}}}
	cur.Report.StaticAnalysis = &report.StaticAnalysisSection{Languages: []report.StaticLanguage{}}
	// Builder 35 names the credential kind and host of the Git fetch.
	cur.Report.Inputs.SourceCredential = &report.SourceCredential{Kind: "personal", Host: "github.com"}
	// Builder 33 states the change the review saw and each finding's relation
	// to it.
	cur.Report.PullRequest = &report.PullRequestSection{Number: 7, Items: []report.PullRequestItem{},
		Change: &report.PullRequestChange{State: report.ChangeComputed, MergeBase: "0123456789abcdef0123456789abcdef01234567", FilesChanged: 1,
			LinesAdded: 2, LinesRemoved: 1, Level: "full", FilesListed: 1, Description: "sent", Limitations: []string{}}}
	cur.Report.Documents = &report.DocumentsSection{Comparisons: []report.DocComparison{{Status: "match", Statement: "same behavior", Followup: true}}}
	cur.Report.Gaps = []report.Gap{{Section: report.SectionDocuments, Code: "document_scope_items_omitted"}}
	cur.Report.CodeReview = &report.CodeReviewSection{
		Strengths: []record.Strength{{Title: "guarded return"}},
		Ledger: &report.ReviewLedger{Files: []report.LedgerFile{{Path: "a.go", ModuleID: "go:.", TotalLines: 12,
			SentLines: 4, ReviewedLines: 4, Investigation: "accepted"}}},
		LeadFollowups: &report.LeadFollowups{LeadsAsked: 2, LeadsResolved: 1, LeadsUnresolved: map[string]int{record.LeadDefinitionMissing: 1},
			TasksPlanned: 1, TasksRun: 1, TasksAccepted: 1, TasksNotRun: map[string]int{}, Calls: 1, NewExcerpts: 1, NewLines: 6,
			Dispositions: map[string]int{"kept": 1}},
	}
	cur.Report.Findings = slices.Clone(old.Report.Findings)
	cur.Report.Findings[0].ChangeRelation = report.RelationOnChangedLines
	cur.Report.Findings[0].Evidence = []report.Evidence{{Kind: "code", Excerpt: &sourceexcerpt.Excerpt{StartLine: 5, EndLine: 5, Text: "return nil"}},
		{Kind: "code", ExcerptOmitted: report.ReasonExcerptNotStored},
		// Builder 31 names the credential screen and the bundle caps.
		{Kind: "code", ExcerptOmitted: report.ReasonExcerptCredentialScreen}}
	// Builder 29 words its own sentences in the polite style.
	cur.Report.Findings[0].Impact = "도구가 보고한 진단입니다. 실제 영향은 검토하지 않았습니다(validation=unreviewed)."
	cur.Report.Findings[0].Verification = []string{"같은 도구를 다시 실행해 진단이 사라지는지 확인합니다."}
	// Builder 36 grades the results and counts the default list by area.
	cur.Report.Findings[1].Reference = report.RefExtraCheck
	cur.Report.Summary.Areas = &report.AreaCounts{StaticAnalysis: 1, Reference: 1}
	want, got := Compare(old, base), Compare(cur, base)
	var extra []Difference
	builderChanged := false
	for _, d := range got.Differences {
		if d.Key == "builder_version" {
			if builderChanged || d.Baseline == nil || *d.Baseline != version || d.Current == nil || *d.Current != report.BuilderVersion {
				t.Fatalf("builder_version difference %+v", d)
			}
			builderChanged = true
			continue
		}
		extra = append(extra, d)
	}
	for _, d := range want.Differences {
		if d.Key == "builder_version" {
			t.Fatalf("same builder reported as a difference: %+v", d)
		}
	}
	if !builderChanged || len(extra) != len(want.Differences) {
		t.Fatalf("differences %+v, want %+v plus builder_version", got.Differences, want.Differences)
	}
	got.Differences, want.Differences = nil, nil
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(got)
	if string(a) != string(b) {
		t.Fatalf("builder %s compares differently against builder %s:\nsame builder %s\ncurrent builder %s", report.BuilderVersion, version, a, b)
	}
	if !got.Comparable || got.Counts["resolved_candidate"]+got.Counts["new"]+got.Counts["persisting"] == 0 {
		t.Fatalf("comparison %+v", got)
	}
}
