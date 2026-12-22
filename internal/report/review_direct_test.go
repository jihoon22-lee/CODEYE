package report

import (
	"encoding/json"
	"html"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// Reports of a run whose AI review read the repository in sessions, as
// earlier builders published them: examples/report-direct has every recheck
// outcome, -static the recheck of the tool rows, -unrechecked findings the
// recheck did not answer.
const (
	directExample      = "../../examples/report-direct"
	staticExample      = "../../examples/report-direct-static"
	unrecheckedExample = "../../examples/report-direct-unrechecked"

	leakTitle  = "The file handle leaks on error"
	raceTitle  = "The counter is written without a lock"
	limitTitle = "The retry limit is off by one"
	testTitle  = "The test helper ignores the error"

	// The tool rows of the static example, the last without an answer.
	supportedRow    = "obs_8352168de05d1b2815a3"
	refutedRow      = "obs_67f58fb65302db399bb2"
	inconclusiveRow = "obs_f0f3d4d047014cdcc1e4"
	unansweredRow   = "obs_aaaaaaaaaaaaaaaaaaaa"
)

// directReport opens a stored example (stem.json) and checks that its
// Markdown is what stem.md holds.
func directReport(t *testing.T, stem string) (Report, []byte) {
	t.Helper()
	body, err := os.ReadFile(stem + ".json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Unmarshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateStored(r); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(stem + ".md")
	if err != nil || string(RenderMarkdown(r, Digest(body), Korean)) != string(want) {
		t.Fatalf("%s.md is not what the stored report renders (%v)", stem, err)
	}
	return r, body
}

// refusedEdits applies each edit to a copy of r, which reading must refuse.
func refusedEdits(t *testing.T, r Report, edits map[string]func(*Report)) {
	t.Helper()
	b, err := encodeCanonical(r)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range edits {
		var x Report
		if err := json.Unmarshal(b, &x); err != nil {
			t.Fatal(err)
		}
		edit(&x)
		if err := ValidateStored(x); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func findingByTitle(r Report, title string) *Finding {
	for i := range r.Findings {
		if r.Findings[i].Title == title {
			return &r.Findings[i]
		}
	}
	return nil
}

// TC-1558: every candidate of the accepted sessions is an AI review finding
// with its recheck. Only a supported one is "문제 의심" and an item to check
// first; refuted and inconclusive ones are reference with their reason, a
// test-code one the recheck did not answer is test code, none is deleted. A candidate two sessions submitted is one
// finding naming both. Severity and category are the model's. A refuted
// finding carries the lines the recheck cited and its questions; the
// code-free export drops the questions.
func TestDirectReviewFindings(t *testing.T) {
	r, _ := directReport(t, directExample)
	if len(r.CodeReview.FindingIDs) != 4 {
		t.Fatalf("AI review findings %v", r.CodeReview.FindingIDs)
	}
	want := map[string]struct{ outcome, validation, ref, severity, category string }{
		leakTitle:  {RecheckOutcomeSupported, "supported", "", "high", "resource_lifecycle"},
		raceTitle:  {RecheckOutcomeRefuted, "refuted", RefRecheckRefuted, "medium", "concurrency"},
		limitTitle: {RecheckOutcomeInconclusive, "inconclusive", RefRecheckInconclusive, "low", "correctness"},
		testTitle:  {RecheckOutcomeNotRechecked, "unreviewed", RefTestCode, "low", "test_gap"},
	}
	for title, w := range want {
		f := findingByTitle(r, title)
		if f == nil || f.Recheck == nil {
			t.Fatalf("no finding %q", title)
		}
		if f.Recheck.Outcome != w.outcome || f.Validation != w.validation || f.Reference != w.ref || f.Severity != w.severity || f.Category != w.category ||
			f.SeverityReason != "AI가 매긴 심각도입니다." {
			t.Errorf("%q: recheck %+v validation %s reference %q severity %s %s", title, *f.Recheck, f.Validation, f.Reference, f.Severity, f.Category)
		}
	}
	leak := findingByTitle(r, leakTitle)
	if !slices.Equal(leak.Recheck.Sessions, []string{"d01", "d02"}) || leak.Recheck.RunsDone != 2 || leak.Recheck.RunsPlanned != 2 {
		t.Errorf("merged candidate %+v", *leak.Recheck)
	}
	if !slices.Contains(r.Summary.Priorities, leak.ID) || r.Summary.ActionableFindings != 1 {
		t.Errorf("supported finding is not an item to check first: %v %d", r.Summary.Priorities, r.Summary.ActionableFindings)
	}
	race := findingByTitle(r, raceTitle)
	if len(race.Recheck.RefutingEvidenceIDs) != 1 || !slices.Equal(race.CounterevidenceIDs, race.Recheck.RefutingEvidenceIDs) || race.Recheck.RunsPlanned != 1 ||
		len(race.Recheck.Questions) != 2 {
		t.Fatalf("refuted finding %+v counter %v", *race.Recheck, race.CounterevidenceIDs)
	}
	ev := race.Evidence[len(race.Evidence)-1]
	if ev.ID != race.Recheck.RefutingEvidenceIDs[0] || ev.Location == nil || ev.Location.StartLine != 2 || ev.Location.EndLine != 4 {
		t.Fatalf("refuting evidence %+v", ev)
	}
	if a := r.Summary.Areas; a.CodeReview != 1 || a.ByReason[RefRecheckRefuted] != 1 || a.ByReason[RefRecheckInconclusive] != 1 {
		t.Errorf("areas %+v", *a)
	}
	free := Project(r, false)
	for _, f := range free.Findings {
		if f.Recheck != nil && len(f.Recheck.Questions) != 0 {
			t.Fatalf("code-free export keeps questions of %s", f.ID)
		}
	}
}

// TC-1562: a stored direct run of builder 40 reads and renders, and one of
// builder 39 (direct_review_not_shown) says as it did that its sessions'
// results are not shown.
func TestDirectReviewCompatibility(t *testing.T) {
	for version, path := range map[string]string{"40": "testdata/builder40/report-direct.json", "39": "testdata/builder39/report-direct.json"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Unmarshal(b)
		if err != nil || r.Builder.Version != version {
			t.Fatalf("stored builder-%s direct run: %v", version, err)
		}
		if _, err := RenderHTML(r, Digest(b), Korean); err != nil {
			t.Fatal(err)
		}
		if version != "39" {
			continue
		}
		if r.Coverage.AIReview.Status != AIReviewNotPerformed || deref(r.Coverage.AIReview.Reason) != record.LimDirectReviewNotShown || r.CodeReview.Sessions != nil {
			t.Fatalf("stored builder-39 direct run %+v", r.Coverage.AIReview)
		}
		if !strings.Contains(string(RenderMarkdown(r, Digest(b), Korean)), "직접 검토 세션의 결과") {
			t.Errorf("the builder-39 direct run no longer says its sessions were not shown")
		}
	}
}

// TC-1563: reading checks the direct review parts against the revision's
// own lists: a recheck or the direct review counts before builder 40, counts
// that do not sum or do not match the findings, an AI review status that
// does not follow them, a reference grade that does not follow the recheck,
// and a recheck on a finding outside a direct review are rejected.
func TestDirectReviewValidation(t *testing.T) {
	r, _ := directReport(t, directExample)
	refusedEdits(t, r, map[string]func(*Report){
		"earlier builder":   func(x *Report) { x.Builder.Version = "39" },
		"counts do not sum": func(x *Report) { x.CodeReview.Recheck.Supported++ },
		"sessions":          func(x *Report) { x.CodeReview.Sessions.Failed++ },
		"status": func(x *Report) {
			x.Coverage.AIReview.Status, x.Coverage.AIReview.Reason = AIReviewPerformed, nil
		},
		"grade":              func(x *Report) { findingByTitle(*x, raceTitle).Reference = "" },
		"outcome":            func(x *Report) { findingByTitle(*x, raceTitle).Recheck.Outcome = RecheckOutcomeSupported },
		"parts apart":        func(x *Report) { x.CodeReview.SessionCoverage = nil },
		"unknown session":    func(x *Report) { findingByTitle(*x, leakTitle).Recheck.Sessions = []string{"d05"} },
		"coverage ranges":    func(x *Report) { x.CodeReview.SessionCoverage.Files[0].Ranges[0].End = 0 },
		"session reason":     func(x *Report) { x.CodeReview.SessionList[0].Reason = "session_no_result:d01" },
		"session sum":        func(x *Report) { x.CodeReview.Sessions.NotRun++ },
		"refuting not count": func(x *Report) { findingByTitle(*x, raceTitle).CounterevidenceIDs = []string{} },
	})
}

// TC-1573: the Markdown and HTML exports, full and summary, show the
// recheck of each AI review finding, the questions and the refuting lines
// of a refuted one, the two reference labels, the path that ran, the
// list of reviews and what the AI read. TC-1575: their wording uses none
// of the internal words (outside the machine codes a task table quotes).
func TestDirectReviewExports(t *testing.T) {
	body, err := os.ReadFile("../../examples/report-direct.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Unmarshal(body)
	if err != nil {
		t.Fatal(err)
	}
	full := []string{
		"다시 확인: 문제 의심 · 확인 2번 중 2번 답함 · AI 코드 검토 d01, d02에서 찾음",
		"다시 확인한 질문 · Where is the file closed?",
		"다시 확인에서 문제가 아니라는 근거로 든 줄",
		"다시 확인: 문제 아님", "다시 확인: 판단 보류",
		"AI가 저장소를 직접 읽음", "AI 코드 검토 2번 중 2번 결과를 받음",
		"시간 한도에서 마무리", "40분", "AI가 읽은 범위", "제품 코드 파일 1개 중 1개를 읽음",
	}
	for _, detail := range []string{DetailFull, DetailSummary} {
		md := string(RenderMarkdownAt(r, Digest(body), Korean, detail))
		page, err := RenderHTMLAt(r, Digest(body), Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		want := full
		if detail == DetailSummary {
			want = []string{"다시 확인: 문제 의심", "확인 2번 중 2번 답함 · AI 코드 검토 d01, d02에서 찾음"}
		}
		for _, w := range want {
			if !strings.Contains(md, mdText(w)) && !strings.Contains(md, w) {
				t.Errorf("%s markdown lacks %q", detail, w)
			}
			if !strings.Contains(html.UnescapeString(string(page)), w) {
				t.Errorf("%s HTML lacks %q", detail, w)
			}
		}
		// Words outside code spans and anchors: the codes a task table
		// quotes are machine codes, not wording.
		words := regexp.MustCompile("`[^`]*`|<a id=\"[^\"]*\"></a>").ReplaceAllString(md, "")
		for _, internal := range []string{"candidate", "slot", "barrier", "session profile"} {
			if strings.Contains(words, internal) {
				t.Errorf("%s markdown uses %q", detail, internal)
			}
		}
	}
}

// TC-1574: the JSON export carries each finding's recheck, the counts, the
// list of reviews and what the AI read; the code-free export keeps them
// and the refuting place but drops the questions, which quote the model.
func TestDirectReviewJSONExport(t *testing.T) {
	body, err := os.ReadFile("../../examples/report-direct.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Unmarshal(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, includeCode := range []bool{true, false} {
		out, err := Marshal(Project(r, includeCode))
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Findings []struct {
				Recheck *struct {
					Outcome   string   `json:"outcome"`
					Refuting  []string `json:"refuting_evidence_ids"`
					Questions []string `json:"questions"`
				} `json:"recheck"`
			} `json:"findings"`
			CodeReview struct {
				ReviewPath      *ReviewPathChoice `json:"review_path"`
				Sessions        *SessionCounts    `json:"sessions"`
				Recheck         *RecheckCounts    `json:"recheck"`
				SessionList     []DirectSession   `json:"session_list"`
				SessionCoverage *SessionCoverage  `json:"session_coverage"`
			} `json:"code_review"`
		}
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatal(err)
		}
		c := doc.CodeReview
		if c.ReviewPath == nil || c.Sessions == nil || c.Recheck == nil || len(c.SessionList) != 2 || c.SessionCoverage == nil {
			t.Fatalf("code %v: direct parts %+v", includeCode, c)
		}
		rechecked, questions := 0, 0
		for _, f := range doc.Findings {
			if f.Recheck == nil {
				continue
			}
			rechecked++
			questions += len(f.Recheck.Questions)
			if f.Recheck.Outcome == RecheckOutcomeRefuted && len(f.Recheck.Refuting) != 1 {
				t.Errorf("code %v: refuted finding without its refuting lines", includeCode)
			}
		}
		if rechecked != 4 || (questions == 0) == includeCode {
			t.Errorf("code %v: %d rechecked findings, %d questions", includeCode, rechecked, questions)
		}
	}
}

// TC-1573: a review not requested (source not approved for the AI) draws no
// list of reviews or read coverage; one no review of which ended with a
// result still lists how each ended; a cut list of files not opened says how
// many it leaves out.
func TestDirectReviewExportsEdges(t *testing.T) {
	r, _ := directReport(t, directExample)
	r.Coverage.AIReview.Status = AIReviewNotRequested
	page, err := RenderHTML(r, "", Korean)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{string(RenderMarkdown(r, "", Korean)), html.UnescapeString(string(page))} {
		if strings.Contains(out, "AI가 저장소를 직접 읽은 검토") || strings.Contains(out, "AI가 읽은 범위") {
			t.Error("a review not requested draws the direct block")
		}
	}
	var text func(parts []secPart) []string
	text = func(parts []secPart) []string {
		var out []string
		for _, p := range parts {
			for _, it := range p.List {
				out = append(out, it.Text)
			}
			if p.Table != nil {
				for _, row := range p.Table.Rows {
					for _, cell := range row {
						out = append(out, cell.Text)
					}
				}
			}
			out = append(append(append(out, p.Fold, p.Heading), p.Paras...), text(p.Parts)...)
		}
		return out
	}
	n := 5
	got := strings.Join(text(directParts(Korean, CodeReviewSection{ReviewPath: &ReviewPathChoice{Setting: "direct", Path: "direct"},
		Sessions: &SessionCounts{Planned: 2, Failed: 2}, Recheck: &RecheckCounts{},
		SessionList: []DirectSession{{Key: "d01", Kind: record.SessionKindCode, Outcome: record.SessionFailed, Reason: "session_no_result", Areas: []string{}},
			{Key: "d02", Outcome: record.SessionFailed, Areas: []string{}}},
		SessionCoverage: &SessionCoverage{Complete: true, FilesInScope: 5, NotOpened: []string{"a.go", "b.go"}, NotOpenedFiles: &n}})), "\n")
	for _, want := range []string{"외 3개", "AI 코드 검토 2번 중 0번 결과를 받음", "d01", "실패"} {
		if !strings.Contains(got, want) {
			t.Errorf("the direct block lacks %q:\n%s", want, got)
		}
	}
}

// TC-1560: a path choice carries both its setting and its reason, or neither
// when no session of the run left a record.
func TestDirectReviewPathChoice(t *testing.T) {
	for name, c := range map[string]struct {
		version string
		choice  ReviewPathChoice
		valid   bool
	}{
		"both":                   {"41", ReviewPathChoice{Setting: "direct", Path: "direct", Reason: "review_path_configured"}, true},
		"neither":                {"41", ReviewPathChoice{Path: "direct"}, true},
		"neither, builder 40":    {"40", ReviewPathChoice{Path: "direct"}, false},
		"setting without reason": {"41", ReviewPathChoice{Setting: "direct", Path: "direct"}, false},
		"reason without setting": {"41", ReviewPathChoice{Path: "direct", Reason: "review_path_configured"}, false},
	} {
		if validPathChoice(c.version, c.choice) != c.valid {
			t.Errorf("%s: valid %v", name, !c.valid)
		}
	}
}

// TC-1559: a supported finding in the reference group (here its evidence is
// all test code) is neither actionable nor an item to check first; builder
// 39's rule counted it.
func TestReferenceFindingIsNotActionable(t *testing.T) {
	findings := []Finding{{ID: "review_sc_aaaaaaaaaaaaaaaaaaaa", Severity: "low", Validation: ValidationSupported, Disposition: "open", Reference: RefTestCode}}
	if s := ComputeSummary(findings, nil); s.ActionableFindings != 0 || len(s.Priorities) != 0 {
		t.Errorf("summary %+v", s)
	}
	if old := ComputeSummaryAt("39", findings, nil); old.ActionableFindings != 1 || len(old.Priorities) != 1 {
		t.Errorf("builder 39 summary %+v", old)
	}
}

func findingOfObservation(r Report, id string) *Finding {
	for i := range r.Findings {
		if slices.Contains(r.Findings[i].ObservationIDs, id) {
			return &r.Findings[i]
		}
	}
	return nil
}

// TC-1570: a static analysis row the report shows first is placed by its
// recheck alone: supported stays on the default list, refuted and
// inconclusive go to reference with their own reason, a slot without an
// answer leaves the row where it was. The tool's diagnostic is unchanged;
// a moved row carries the recheck, and a refuted one the questions and the
// cited lines. The counts follow the placement.
func TestStaticRecheckPlacement(t *testing.T) {
	r, _ := directReport(t, staticExample)
	want := map[string]struct{ outcome, ref string }{
		supportedRow:    {RecheckOutcomeSupported, ""},
		refutedRow:      {RecheckOutcomeRefuted, RefRecheckRefuted},
		inconclusiveRow: {RecheckOutcomeInconclusive, RefRecheckInconclusive},
		unansweredRow:   {"", ""},
	}
	vet := readDoc(t)
	messages := map[string]string{}
	for _, o := range vet["observations"].([]any) {
		m := o.(map[string]any)
		messages[m["id"].(string)] = m["raw_message"].(string)
	}
	for id, w := range want {
		f := findingOfObservation(r, id)
		if f == nil {
			t.Fatalf("no finding of %s", id)
		}
		outcome := ""
		if f.Recheck != nil {
			outcome = f.Recheck.Outcome
		}
		if outcome != w.outcome || f.Reference != w.ref {
			t.Errorf("%s: recheck %q reference %q", id, outcome, f.Reference)
		}
		for _, o := range r.Observations {
			if o.ID == id && (o.Reference != w.ref || messages[id] != "" && deref(o.RawMessage) != messages[id]) {
				t.Errorf("%s observation %q %q", id, o.Reference, deref(o.RawMessage))
			}
		}
	}
	refuted := findingOfObservation(r, refutedRow)
	if len(refuted.Recheck.RefutingEvidenceIDs) != 1 || len(refuted.Recheck.Questions) != 2 || len(refuted.Recheck.Sessions) != 0 {
		t.Errorf("refuted row recheck %+v", *refuted.Recheck)
	}
	if cut := findingOfObservation(r, inconclusiveRow); !cut.Recheck.InvestigationCut {
		t.Error("the cut investigation is not shown")
	}
	if o := r.CodeReview.StaticRecheck; o == nil || *o != (StaticRecheckCounts{Rows: 4, Planned: 4, Answered: 3, Supported: 1, Refuted: 1, Inconclusive: 1, NotRechecked: 1,
		RunsPlanned: 7, RunsAnswered: 5, RunsFailed: 0}) {
		t.Errorf("static counts %+v", r.CodeReview.StaticRecheck)
	}
	a := r.Summary.Areas
	if a.StaticAnalysis != 2 || a.ByReason[RefRecheckRefuted] != 1 || a.ByReason[RefRecheckInconclusive] != 1 {
		t.Errorf("areas %+v", *a)
	}
	if r.Coverage.AIReview.Status != AIReviewPartial {
		t.Errorf("a static slot without an answer leaves the review %s", r.Coverage.AIReview.Status)
	}
	// The counts follow the recheck as a candidate's do: the supported row
	// is actionable and checked first, the refuted one is neither actionable
	// nor pending, the inconclusive one and the row without an answer are
	// pending. Builder 40's rule counted every tool row as pending.
	supported := findingOfObservation(r, supportedRow)
	if s := r.Summary; s.ActionableFindings != 2 || s.RefutedFindings != 1 || !slices.Contains(s.Priorities, supported.ID) || slices.Contains(s.Priorities, refuted.ID) {
		t.Errorf("summary %+v", s)
	}
	old := ComputeSummaryAt("40", r.Findings, r.Observations)
	if old.RefutedFindings != 0 || old.PendingCandidates != r.Summary.PendingCandidates+2 {
		t.Errorf("builder 40 summary %+v, builder 41 %+v", old, r.Summary)
	}
}

// TC-1571: reading checks the placement of the rechecked tool rows and the
// counts.
func TestStaticRecheckValidation(t *testing.T) {
	r, _ := directReport(t, staticExample)
	refusedEdits(t, r, map[string]func(*Report){
		"earlier builder": func(x *Report) { x.Builder.Version = "40" },
		"counts":          func(x *Report) { x.CodeReview.StaticRecheck.Supported++ },
		"placement": func(x *Report) {
			findingOfObservation(*x, supportedRow).Recheck.Outcome = RecheckOutcomeRefuted
		},
		"row without its recheck": func(x *Report) { findingOfObservation(*x, refutedRow).Recheck = nil },
		"sessions on a row": func(x *Report) {
			findingOfObservation(*x, supportedRow).Recheck.Sessions = []string{"d01"}
		},
	})
}

// TC-1647: a product-code finding the recheck did not answer stays on the
// default list without a reference reason, unreviewed, named "다시 확인 못
// 함" with the runs that answered ("확인 2번 중 1번 답함"); a finding whose
// slot never started shows the name without runs. Neither is "문제 의심",
// an action item or an item to check first.
func TestUnrecheckedFindingsListed(t *testing.T) {
	r, body := directReport(t, unrecheckedExample)
	race, limit, leak := findingByTitle(r, raceTitle), findingByTitle(r, limitTitle), findingByTitle(r, leakTitle)
	for _, f := range []*Finding{race, limit} {
		if f.Reference != "" || f.Validation != ValidationUnreviewed || !UnrecheckedListed(*f) {
			t.Errorf("%s: reference %q validation %s", f.Title, f.Reference, f.Validation)
		}
		if slices.Contains(r.Summary.Priorities, f.ID) || slices.Contains(r.Overview.Opening.Actions, f.ID) {
			t.Errorf("%s is an item to check first", f.Title)
		}
	}
	if race.Recheck.Outcome != RecheckOutcomeNotRechecked || race.Recheck.RunsDone != 1 || race.Recheck.RunsPlanned != 2 ||
		limit.Recheck.Outcome != RecheckOutcomeNotRun || limit.Recheck.RunsPlanned != 0 {
		t.Fatalf("rechecks %+v %+v", *race.Recheck, *limit.Recheck)
	}
	if UnrecheckedListed(*leak) || r.Summary.ActionableFindings != 1 || !slices.Contains(r.Summary.Priorities, leak.ID) || r.CodeReview.Recheck.Supported != 1 {
		t.Errorf("summary %+v recheck %+v", r.Summary, *r.CodeReview.Recheck)
	}
	if a := r.Summary.Areas; a.CodeReview != 3 || a.ByReason[RefRecheckNotDone] != 0 {
		t.Errorf("areas %+v", *a)
	}
	if got, want := recheckText(Korean, *race), "다시 확인 못 함 · 확인 2번 중 1번 답함 · AI 코드 검토 d01에서 찾음"; got != want {
		t.Errorf("recheck line %q, want %q", got, want)
	}
	if got, want := recheckText(Korean, *limit), "다시 확인 못 함 · AI 코드 검토 d01에서 찾음"; got != want {
		t.Errorf("recheck line %q, want %q", got, want)
	}
	if got := recheckText(Korean, *leak); !strings.Contains(got, "확인 2번 중 2번 답함") {
		t.Errorf("supported recheck line %q", got)
	}
	// The code-free export keeps the placement.
	for _, f := range Project(r, false).Findings {
		if (f.ID == race.ID || f.ID == limit.ID) && !UnrecheckedListed(f) {
			t.Errorf("code-free export moves %s", f.ID)
		}
	}
	for _, detail := range []string{DetailFull, DetailSummary} {
		md := strings.ReplaceAll(string(RenderMarkdownAt(r, Digest(body), Korean, detail)), "\\", "")
		page, err := RenderHTMLAt(r, Digest(body), Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		for i, out := range []string{md, html.UnescapeString(string(page))} {
			if !strings.Contains(out, "확인 2번 중 1번 답함") || !strings.Contains(out, "다시 확인 못 함") || strings.Contains(out, "확인 0번 중 0번 답함") {
				t.Errorf("%s export %d does not name the unrechecked findings with their runs", detail, i)
			}
		}
		// The list of findings states the name where it states a validation,
		// and "문제 의심" counts only the supported finding.
		if !strings.Contains(md, "**The counter is written without a lock** · 다시 확인 못 함 · ") {
			t.Errorf("%s Markdown list does not name the unrechecked finding", detail)
		}
		if !strings.Contains(md, "찾은 문제 3건: 문제 의심 1 · 문제 아님 0 · 판단 보류 0 · 다시 확인 못 함 2") ||
			detail == DetailSummary && !strings.Contains(md, "AI 후보 3건 중 문제 의심·재현됨 1건") {
			t.Errorf("%s Markdown counts more than the supported finding as 문제 의심", detail)
		}
	}
}

// TC-1648: findings the recheck did not answer are pending: with nothing
// to check first and an AI review performed, the conclusion is 보류
// (inconclusive). The rule is generator 42's; generator 41's summary rules
// would have put such a finding on the items to check first.
func TestUnrecheckedFindingsHoldTheVerdict(t *testing.T) {
	findings := []Finding{
		{ID: "review_sc_aaaaaaaaaaaaaaaaaaaa", Severity: "high", Validation: ValidationUnreviewed, Disposition: "open",
			Recheck: &FindingRecheck{Outcome: RecheckOutcomeNotRechecked, RunsDone: 1, RunsPlanned: 2, Sessions: []string{"d01"}}},
		{ID: "review_sc_bbbbbbbbbbbbbbbbbbbb", Severity: "medium", Validation: ValidationUnreviewed, Disposition: "open",
			Recheck: &FindingRecheck{Outcome: RecheckOutcomeNotRun, Sessions: []string{"d01"}}},
	}
	s := ComputeSummaryAt(strconv.Itoa(UnrecheckedListedSince), findings, nil)
	if s.ActionableFindings != 0 || len(s.Priorities) != 0 || s.PendingCandidates != 2 {
		t.Fatalf("summary %+v", s)
	}
	if v := DecideVerdict(StatusCompleted, s, AIReviewPerformed); v != VerdictInconclusive {
		t.Errorf("verdict %s", v)
	}
	if old := ComputeSummaryAt(strconv.Itoa(UnrecheckedListedSince-1), findings, nil); len(old.Priorities) != 2 {
		t.Errorf("generator 41 summary %+v", old)
	}
}

// builder41Unrechecked are the SHA-256 digests of what generator 41 rendered
// for testdata/builder41/report-direct-unrechecked.json (the run of
// examples/report-direct-unrechecked as generator 41 built it, its two
// unrechecked findings in reference as recheck_not_done).
var builder41Unrechecked = map[string]string{
	"markdown-full":    "eee3c2a438ad0ac0621630be98294eecaff7c40f3cc135af237d2b507d078b24",
	"html-full":        "a5843afee174092ddef4565e9151b28d2010a353cce9d1540f5f5f3b1ad27f05",
	"markdown-summary": "22926edb862ed2a8238be759eec4854b527243e5879a17b91d8e6f6683c952f7",
	"html-summary":     "82c0827e7627fd6a5e0dc90bd197a861b917014986ad8eb8c0b091ee57ff3306",
}

// TC-1649: a generator-41 revision whose unrechecked findings are in
// reference as recheck_not_done reads, validates and renders as it was
// stored; a generator-42 report that sends such a finding to reference,
// and a generator-41 one that lists it, are refused.
func TestUnrecheckedStoredRevision(t *testing.T) {
	body, err := os.ReadFile("testdata/builder41/report-direct-unrechecked.json")
	if err != nil {
		t.Fatal(err)
	}
	old, err := Unmarshal(body)
	if err != nil || old.Builder.Version != "41" {
		t.Fatalf("stored generator-41 revision: %v", err)
	}
	for _, title := range []string{raceTitle, limitTitle} {
		if f := findingByTitle(old, title); f.Reference != RefRecheckNotDone || UnrecheckedListed(*f) {
			t.Errorf("%s: reference %q", title, f.Reference)
		}
	}
	if old.Summary.Areas.ByReason[RefRecheckNotDone] != 2 {
		t.Errorf("areas %+v", *old.Summary.Areas)
	}
	for _, detail := range []string{DetailFull, DetailSummary} {
		page, err := RenderHTMLAt(old, Digest(body), Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		for kind, out := range map[string][]byte{"markdown-": RenderMarkdownAt(old, Digest(body), Korean, detail), "html-": page} {
			if got := domain.Digest(out); got != builder41Unrechecked[kind+detail] {
				t.Errorf("%s%s of the stored generator-41 revision changed: %s", kind, detail, got)
			}
		}
	}
	listed := old
	listed.Findings = slices.Clone(old.Findings)
	for i := range listed.Findings {
		if listed.Findings[i].Reference == RefRecheckNotDone {
			listed.Findings[i].Reference = ""
		}
	}
	listed.Summary = ComputeSummaryAt(listed.Builder.Version, listed.Findings, listed.Observations)
	listed.Summary.Areas = computeAreas(listed)
	if err := ValidateStored(listed); err == nil || !strings.Contains(err.Error(), "recheck grade") {
		t.Errorf("a generator-41 revision that lists an unrechecked finding: %v", err)
	}
	now, _ := directReport(t, unrecheckedExample)
	now.Findings = slices.Clone(now.Findings)
	findingByTitle(now, raceTitle).Reference = RefRecheckNotDone
	now.Summary = ComputeSummaryAt(now.Builder.Version, now.Findings, now.Observations)
	now.Summary.Areas = computeAreas(now)
	if err := ValidateStored(now); err == nil || !strings.Contains(err.Error(), "recheck grade") {
		t.Errorf("a generator-42 report with recheck_not_done: %v", err)
	}
}
