package review

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// foldScript is the slices example's script with one more whole-run
// candidate: it narrows a context window to the first line of a file whose
// one-line header a module slot is sent, and the slot's candidate cites that
// header, which names the same line. The two verify
// calls each see one of them and judge both alike, as two scopes do that
// read the same code.
func foldScript(t *testing.T) map[string]func(int, opencode.Request) opencode.Reply {
	s := coverageScript(t)
	s["investigate"] = func(_ int, q opencode.Request) opencode.Reply {
		in := decodeAs[investigateInput](t, q)
		candidates := []map[string]any{{"title": "설정 주소 검증 누락", "condition": "주소가 비어 있는 경우", "mechanism": "빈 주소가 검사 없이 연결에 쓰인다.", "impact": "서비스가 잘못된 주소로 시작한다.",
			"improvement": "주소를 검사한다.", "counterpoint": "기본값이 항상 채워질 수 있다.", "evidence_ids": []string{shippedExcerpt(in.Scope.Excerpts).ID}}}
		for _, e := range in.Scope.Excerpts {
			if e.Path == "store/bucket.go" && e.Origin == "context" && e.Start == 1 && shippedExcerpt(in.Scope.Excerpts).Path != e.Path {
				candidates = append(candidates, map[string]any{"title": "버킷 열기 실패를 무시함", "condition": "버킷 파일을 열 수 없는 경우", "mechanism": "첫 줄의 열기 결과를 검사하지 않는다.",
					"impact": "빈 버킷으로 계속 처리한다.", "improvement": "열기 오류를 돌려준다.", "counterpoint": "호출자가 미리 검사할 수 있다.", "evidence_ids": []string{e.ID + ":1-1"}})
			}
		}
		return asJSON(map[string]any{"candidates": candidates})
	}
	return s
}

// TC-630: two review scopes that report one defect on the same cited lines
// give one finding. The whole-run candidate and the module slot's candidate
// cite the same line and get the same verdict from their own verify calls;
// the report shows the one that sorts first (same severity, so the lower
// ID) and records the other as merged with its evidence, its task and its
// identity. The built report validates with and without code, reads back,
// and renders in every format. Before the builder folded (builder 31) the
// report held both findings.
func TestTwoScopesReportingOneDefectFold(t *testing.T) {
	j := coverageJob(t)
	j.RunID, j.AttemptID = "0195f3a0-0000-7000-8000-000000000631", "0195f3a0-0000-7000-8000-000000000632"
	caller := &scriptedCaller{script: foldScript(t)}
	r := sliceReportWithCaller(t, j, sliceExampleStatic(t), sliceExampleCap, &exampleIDs{n: 0x630}, caller)
	var folded []report.Finding
	for _, f := range r.Findings {
		if len(f.MergedFindings) > 0 {
			folded = append(folded, f)
		}
		if f.ID == "review_s005_investigate_1" {
			t.Fatalf("the slot's finding is still listed: %+v", f)
		}
	}
	if len(folded) != 1 {
		t.Fatalf("%d findings carry merged ones: %v", len(folded), r.Findings)
	}
	f := folded[0]
	m := f.MergedFindings[0]
	if f.ID != "review_investigate_2" || len(f.MergedFindings) != 1 || m.ID != "review_s005_investigate_1" || m.TaskKey != "review.investigate.s005" ||
		m.Severity != f.Severity || !report.ValidFingerprint(m.Fingerprint) || m.FingerprintBasis == nil {
		t.Fatalf("folded finding %s merged %+v", f.ID, f.MergedFindings)
	}
	// The folded finding keeps its own statement and evidence; the finding
	// that shows it keeps only what its own verify call established.
	if m.Title != "설정 주소 검증 누락" || m.Condition == "" || m.Impact == "" || len(m.Evidence) == 0 {
		t.Fatalf("merged finding lost its statement or evidence: %+v", m)
	}
	// Both candidates name the same line, so they may share that evidence
	// item; every item of the merged entry keeps its place.
	if !slices.ContainsFunc(m.Evidence, func(e report.MergedEvidence) bool {
		return e.Location != nil && e.Location.Path == "store/bucket.go" && e.Location.StartLine == 1
	}) {
		t.Fatalf("the merged entry lacks the line both cited: %+v", m.Evidence)
	}
	for _, e := range m.Evidence {
		if e.Location == nil {
			t.Fatalf("merged evidence %s has no place", e.ID)
		}
	}
	if err := report.ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateBuilt(report.Project(r, false)); err != nil {
		t.Fatalf("code-free export: %v", err)
	}
	for _, x := range report.Project(r, false).Findings {
		for _, m := range x.MergedFindings {
			if m.Fingerprint != "" || m.FingerprintBasis != nil {
				t.Fatal("the code-free export carries a merged finding's identity")
			}
		}
	}
	raw, err := report.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	back, err := report.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateStored(back); err != nil {
		t.Fatal(err)
	}
	if r.Summary.TotalFindings != len(r.Findings) {
		t.Fatalf("summary counts %d findings of %d", r.Summary.TotalFindings, len(r.Findings))
	}
	md := string(report.RenderMarkdownAt(r, strings.Repeat("0", 64), report.Korean, report.DetailFull))
	html, err := report.RenderHTMLAt(r, strings.Repeat("0", 64), report.Korean, report.DetailFull)
	if err != nil {
		t.Fatal(err)
	}
	label := "같은 결함으로 합친 다른 검토 범위의 결과"
	if !strings.Contains(md, label) || !strings.Contains(string(html), label) || !strings.Contains(string(html), `data-merged="review_s005_investigate_1"`) {
		t.Fatal("the merged finding is not shown")
	}
	// The disclosure holds the folded finding's own statement and task, and
	// the code review section says how many were folded.
	for _, want := range []string{m.Title, m.Condition, m.Impact, "review.investigate.s005"} {
		escaped := strings.ReplaceAll(want, ".", "\\.") // Markdown escapes the full stop
		if !strings.Contains(md, escaped) || !strings.Contains(string(html), want) {
			t.Fatalf("the disclosure lacks %q", want)
		}
	}
	if r.CodeReview == nil || r.CodeReview.MergedFindings != 1 || !strings.Contains(md, "결과 1건을 한 발견에 합쳤습니다") || !strings.Contains(string(html), "결과 1건을 한 발견에 합쳤습니다") {
		t.Fatal("the report does not count the folded finding")
	}
	if _, err := report.RenderSARIF(r, strings.Repeat("0", 64), report.Korean); err != nil {
		t.Fatal(err)
	}
	writeOrCompare(t, r, "../../report/testdata/report-folded.json")
}
