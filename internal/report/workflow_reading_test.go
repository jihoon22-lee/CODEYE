package report

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

func TestRelatedWorkflowReportKeepsFindingsAndTestStatus(t *testing.T) {
	r := exampleReport(t)
	const investigate = "review.investigate"
	section := r.Documents
	section.Conflicts, section.Questions, section.Quality, section.InstructionNotes = nil, nil, nil, nil
	document, read, change, test := "document", "read", "change", "test"
	section.Evidence = []SectionEvidence{
		{ID: document, Kind: "document", Path: "archive/README.md", StartLine: 1, EndLine: 3},
		{ID: read, Kind: "code", Path: "archive/routes.go", StartLine: 26, EndLine: 34},
		{ID: change, Kind: "code", Path: "archive/routes.go", StartLine: 35, EndLine: 42},
		{ID: test, Kind: "test", Path: "archive/routes_test.go", StartLine: 19, EndLine: 33},
	}
	const statement = "목록에서 책장을 비운 뒤 같은 항목을 조회하면 비어 있음을 안내한다."
	section.Contracts = []DocContract{{Statement: statement, AppliesTo: "archive"}}
	section.Comparisons = []DocComparison{{Statement: statement, AppliesTo: "archive", Status: "unknown", Reason: "빈 결과에 오류 응답을 내는 조회 처리기를 확인했다.",
		DocumentEvidenceIDs: []string{document}, CodeEvidenceIDs: []string{read},
		RelatedWorkflow: &RelatedWorkflow{ReadEvidenceID: read, ChangeEvidenceID: change, TestEvidenceID: test}}}
	comparison := section.Comparisons[0]
	ids := make(map[string]string)
	for i := range section.Evidence {
		e := &section.Evidence[i]
		p := filepath.Join("../../fixtures/modules/workflow-reading/input", filepath.FromSlash(e.Path))
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		e.BlobSHA256 = domain.Digest(raw)
		id := record.ExcerptID(r.Inputs.ManifestSHA256, e.Path, e.BlobSHA256, e.StartLine, e.EndLine)
		ids[e.ID], e.ID = id, id
		lines := strings.Split(string(raw), "\n")
		e.Excerpt = &sourceexcerpt.Excerpt{StartLine: e.StartLine, EndLine: e.EndLine, Text: strings.Join(lines[e.StartLine-1:e.EndLine], "\n")}
	}
	section.Contracts[0].EvidenceIDs = []string{ids[comparison.DocumentEvidenceIDs[0]]}
	first := &section.Comparisons[0]
	first.DocumentEvidenceIDs, first.CodeEvidenceIDs = slices.Clone(section.Contracts[0].EvidenceIDs), []string{ids[comparison.CodeEvidenceIDs[0]]}
	w := first.RelatedWorkflow
	w.ReadEvidenceID, w.ChangeEvidenceID, w.TestEvidenceID = ids[w.ReadEvidenceID], ids[w.ChangeEvidenceID], ids[w.TestEvidenceID]
	atBuilder(&r, strconv.Itoa(WorkflowReadingSince))
	fileOnlyLedgerForTest(&r)
	for i := range r.Artifacts {
		a := &r.Artifacts[i]
		if deref(a.TaskKey) == investigate && a.MediaType == record.MediaType {
			a.Decoder = strPtr(reviewRecordKey(record.SchemaVersionWorkflowReading).String())
		}
	}
	overview := currentOverview(r)
	r.Overview = &overview
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	// A later investigation record carries the same reading: with cited
	// lines, or offered leads.
	for since, decoder := range map[int]DecoderKey{CitedLinesSince: reviewRecordKey(record.SchemaVersionCitedLines), LeadsSince: reviewRecordKey(record.SchemaVersionLeads)} {
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var later Report
		if err := json.Unmarshal(raw, &later); err != nil {
			t.Fatal(err)
		}
		atBuilder(&later, strconv.Itoa(since))
		for i := range later.Artifacts {
			if a := &later.Artifacts[i]; deref(a.TaskKey) == investigate && a.MediaType == record.MediaType {
				a.Decoder = strPtr(decoder.String())
			}
		}
		if err := ValidateBuilt(later); err != nil {
			t.Fatalf("builder %d, %s: %v", since, decoder, err)
		}
	}
	testPath := "archive/routes_test.go:19-33"
	for _, include := range []bool{false, true} {
		projection := Project(r, include)
		if err := ValidateBuilt(projection); err != nil {
			t.Fatal(err)
		}
		for _, detail := range []string{DetailSummary, DetailFull} {
			html, err := RenderHTMLAt(projection, "digest", Korean, detail)
			if err != nil {
				t.Fatal(err)
			}
			for _, output := range []string{string(html), string(RenderMarkdownAt(projection, "digest", Korean, detail))} {
				for _, want := range []string{Korean.Label("workflow.heading"), Korean.Label("workflow.context"), testPath} {
					if !strings.Contains(output, want) && !strings.Contains(output, mdText(want)) {
						t.Fatalf("missing %q for code=%v detail=%s", want, include, detail)
					}
				}
				if strings.Contains(output, "http.StatusNoContent") != include {
					t.Fatal("the test assertion was displayed outside the code-included projection or lost within it")
				}
			}
		}
	}
	for name, modify := range map[string]func(*Report){
		"older version": func(bad *Report) { atBuilder(bad, strconv.Itoa(WorkflowReadingSince-1)) },
		"bad kind": func(bad *Report) {
			row := &bad.Documents.Comparisons[0]
			row.RelatedWorkflow.TestEvidenceID = row.CodeEvidenceIDs[0]
		},
		"missing ID": func(bad *Report) { bad.Documents.Comparisons[0].RelatedWorkflow.ReadEvidenceID = "missing" },
		"unaccepted": func(bad *Report) {
			for i := range bad.CodeReview.Roles {
				if bad.CodeReview.Roles[i].Key == investigate {
					bad.CodeReview.Roles[i].Result = "result_rejected"
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			var bad Report
			if err := json.Unmarshal(raw, &bad); err != nil {
				t.Fatal(err)
			}
			modify(&bad)
			if err := ValidateBuilt(bad); err == nil {
				t.Fatal("invalid related evidence was accepted")
			}
		})
	}
}
