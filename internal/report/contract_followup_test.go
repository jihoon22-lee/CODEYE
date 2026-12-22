package report

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

func TestContractFollowupCodeFreeUsesStoredStatusAndLocation(t *testing.T) {
	full := exampleReport(t)
	withAcceptedContractRole(t, &full)
	row := &full.Documents.Comparisons[0]
	row.Followup = true
	overview := currentOverview(full)
	full.Overview = &overview
	for _, include := range []bool{true, false} {
		r := Project(full, include)
		raw, err := Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Unmarshal(raw); err != nil {
			t.Fatal(err)
		}
		for _, detail := range []string{DetailSummary, DetailFull} {
			html, err := RenderHTMLAt(r, "0", Korean, detail)
			if err != nil {
				t.Fatal(err)
			}
			md := RenderMarkdownAt(r, "0", Korean, detail)
			for _, output := range []string{string(html), string(md)} {
				contains := func(s string) bool { return strings.Contains(output, s) || strings.Contains(output, mdText(s)) }
				if !contains(Korean.Label("decision.followup")) || !contains("gateway.go") || contains(row.Reason) != include {
					t.Fatalf("followup projection detail=%s include_code=%t is inconsistent", detail, include)
				}
			}
		}
	}
	full.Coverage.AIReview.OptionalTasks = nil
	if err := ValidateBuilt(full); err == nil {
		t.Fatal("followup without an accepted optional role validated")
	}
}

func withAcceptedContractRole(t *testing.T, full *Report) {
	t.Helper()
	atBuilder(full, BuilderVersion)
	full.Tasks = append(slices.DeleteFunc(full.Tasks, func(t Task) bool { return t.Key == record.TaskContract }),
		Task{ID: domain.NewID(), Key: record.TaskContract, Status: "succeeded"})
	role := AIReviewTask{Key: record.TaskContract, Result: "accepted", TaskStatus: strPtr("succeeded")}
	full.Coverage.AIReview.OptionalTasks = append(slices.DeleteFunc(full.Coverage.AIReview.OptionalTasks,
		func(t AIReviewTask) bool { return t.Key == record.TaskContract }), role)
	full.CodeReview.Roles = append(slices.DeleteFunc(full.CodeReview.Roles, func(t AIReviewTask) bool { return t.Key == record.TaskContract }), role)
	call := full.Coverage.ReviewCalls[0]
	call.Role, call.TaskKey = record.StageContract, record.TaskContract
	full.Coverage.ReviewCalls = append(full.Coverage.ReviewCalls, call)
	full.CodeReview.Calls++
	full.CodeReview.AcceptedCalls++
	countAddedCallForTest(full)
}

// additionalObservationReport is the example report with its first contract
// unresolved and an additional observation citing one more source range.
func additionalObservationReport(t *testing.T) (full Report, prior, extra SectionEvidence, priorOverview Overview, priorVerdict string) {
	t.Helper()
	full = exampleReport(t)
	withAcceptedContractRole(t, &full)
	for i := range full.Documents.Comparisons {
		full.Documents.Comparisons[i].Status = "unknown"
	}
	row := &full.Documents.Comparisons[0]
	row.Reason = "이전 조사에서는 공개 진입점까지 확인하지 못했습니다."
	priorOverview, priorVerdict = currentOverview(full), reportVerdict(full)
	prior = SectionEvidence{Path: "src/routes.go", Kind: "code", BlobSHA256: domain.Digest([]byte("routes")), StartLine: 1, EndLine: 7}
	extra = prior
	extra.StartLine, extra.EndLine = 20, 20
	for _, e := range []*SectionEvidence{&prior, &extra} {
		e.ID = record.ExcerptID(full.Inputs.ManifestSHA256, e.Path, e.BlobSHA256, e.StartLine, e.EndLine)
		full.Documents.Evidence = append(full.Documents.Evidence, *e)
	}
	row.CodeEvidenceIDs = []string{prior.ID}
	row.AdditionalObservation = &AdditionalCodeObservation{Reason: "유효한 항목에서 콜백을 호출하지만 공개 진입점과의 연결은 미확인입니다.",
		CodeEvidenceIDs: []string{prior.ID, extra.ID}}
	overview := currentOverview(full)
	full.Overview = &overview
	full.QualityVerdict = reportVerdict(full)
	return full, prior, extra, priorOverview, priorVerdict
}

func TestAdditionalUnknownObservationRendersWithoutChangingVerdict(t *testing.T) {
	full, prior, extra, priorOverview, priorVerdict := additionalObservationReport(t)
	row := &full.Documents.Comparisons[0]
	refs := []string{prior.ID, extra.ID}
	originalCount := contractDifferences(full.Documents)
	for _, include := range []bool{true, false} {
		r := Project(full, include)
		raw, err := Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		read, err := Unmarshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		c := read.Documents.Comparisons[0]
		if c.AdditionalObservation == nil || c.Status != "unknown" || c.Followup || contractDifferences(read.Documents) != originalCount ||
			!slices.Equal(c.CodeEvidenceIDs, row.CodeEvidenceIDs) || !slices.Equal(c.AdditionalObservation.CodeEvidenceIDs, refs) {
			t.Fatalf("additional observation changed the original comparison or its references: %+v", c)
		}
		if !reflect.DeepEqual(*r.Overview, priorOverview) || r.QualityVerdict != priorVerdict {
			t.Fatal("observed source changed quality or coverage counts")
		}
		// Isolate the unresolved contract in the rendered overview.
		review := *r.CodeReview
		r.CodeReview = &review
		r.CodeReview.FindingIDs, r.CodeReview.Strengths = nil, nil
		decision := newSummaryView(r, "0", Korean).Decision
		if decision.Followup || !decision.AdditionalObservation || decision.State != Korean.Label("decision.comparison.unknown") {
			t.Fatalf("unresolved observation opening: %+v", decision)
		}
		if include {
			rows := decision.ComparisonRows
			if len(rows) != 2 || rows[0].Text != row.Statement || rows[1].Text != row.AdditionalObservation.Reason ||
				len(rows[1].Sources) != 2 || rows[1].Sources[0].Location != "src/routes.go:1-7" || rows[1].Sources[1].Location != "src/routes.go:20-20" {
				t.Fatalf("unresolved observation rows: %+v", decision)
			}
		} else if len(decision.ComparisonRows) != 0 || len(decision.Sources) != 3 || decision.Sources[2].Location != "src/routes.go:20-20" {
			t.Fatalf("unresolved projection: %+v", decision)
		}
		for _, detail := range []string{DetailSummary, DetailFull} {
			html, err := RenderHTMLAt(r, "0", Korean, detail)
			if err != nil {
				t.Fatal(err)
			}
			md := RenderMarkdownAt(r, "0", Korean, detail)
			for _, output := range []string{string(html), string(md)} {
				contains := func(s string) bool { return strings.Contains(output, s) || strings.Contains(output, mdText(s)) }
				if !contains(Korean.Label("decision.additional_observation")) || !contains("src/routes.go") ||
					contains(row.Reason) != include || contains(row.AdditionalObservation.Reason) != include {
					t.Fatalf("additional observation projection detail=%s include_code=%t is inconsistent", detail, include)
				}
			}
		}
	}
	detail := comparisonDetailsForTest(full, *row)
	for _, loc := range []string{"src/routes.go:1-7", "src/routes.go:20-20"} {
		if strings.Count(detail, loc) != 1 {
			t.Fatalf("detailed comparison did not show %s exactly once", loc)
		}
	}
	t.Run("historical builder", func(t *testing.T) {
		legacy := full
		atBuilder(&legacy, "12")
		fileOnlyLedgerForTest(&legacy)
		docs := *full.Documents
		docs.Comparisons = slices.Clone(docs.Comparisons)
		additional := *row.AdditionalObservation
		additional.CodeEvidenceIDs = []string{extra.ID}
		docs.Comparisons[0].AdditionalObservation = &additional
		legacy.Documents = &docs
		raw, err := Marshal(legacy)
		if err != nil {
			t.Fatal(err)
		}
		read, err := Unmarshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		observation := read.Documents.Comparisons[0].AdditionalObservation
		if read.Builder.Version != "12" || observation == nil || !slices.Equal(observation.CodeEvidenceIDs, []string{extra.ID}) {
			t.Fatalf("historical report was changed: %+v", read.Documents.Comparisons[0])
		}
	})
	row.AdditionalObservation.CodeEvidenceIDs = slices.Clone(row.CodeEvidenceIDs)
	if err := ValidateBuilt(full); err == nil {
		t.Fatal("additional observation with only the original lines validated")
	}
}

func comparisonDetailsForTest(r Report, c DocComparison) string {
	var locations []string
	for _, item := range newSecView(r, "0", Korean).comparisonDetails(c, r.Documents.Evidence) {
		for _, source := range item.Sources {
			locations = append(locations, source.Location)
		}
	}
	return strings.Join(locations, "\n")
}
