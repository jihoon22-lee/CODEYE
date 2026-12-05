package report

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// foldFinding is a verified investigation finding whose candidate cited one
// code range (the evidence ID names path and lines).
func foldFinding(id, category, validation, severity, path string, start, end int) Finding {
	ev := "ev_" + strings.ReplaceAll(path, "/", "_") + "_" + itoa(start) + "_" + itoa(end)
	loc := Location{SnapshotID: "snap", Path: path, StartLine: start, EndLine: end}
	b := FingerprintBasis{Scheme: FingerprintScheme, Producer: ProducerModel, Analyzer: AnalyzerReview, Rule: CauseCandidate + ":" + category,
		Paths: []string{path}, Symbols: []string{}, Context: ContextUnavailable}
	return Finding{ID: id, Title: "title of " + id, Category: category, Validation: validation, Severity: severity, Disposition: "open",
		Impact:             "impact of " + id,
		Conditions:         []Condition{{Statement: "condition of " + id, Status: "assumed", EvidenceIDs: []string{ev}}},
		Claims:             []Claim{{Assertion: "t", Kind: "inferred", EvidenceIDs: []string{ev}}},
		Evidence:           []Evidence{{ID: ev, Kind: "code", Location: &loc, BlobSHA256: strings.Repeat("a", 64)}},
		Locations:          []Location{loc},
		CounterevidenceIDs: []string{}, ObservationIDs: []string{},
		Fingerprint: "fp2:" + domain.Digest([]byte(id)), FingerprintBasis: &b}
}

// foldReport is a report of the findings whose candidates narrowed their
// cited code to the lines of their claims' evidence, as Build records them
// from the review records (record.OriginCited); a finding listed in whole
// cited only the windows it was sent.
func foldReport(whole []string, fs ...Finding) Report {
	r := Report{Findings: fs, narrowed: map[string]map[string][]lineSpan{}}
	for _, f := range fs {
		if slices.Contains(whole, f.ID) {
			continue
		}
		catalog := map[string]record.Excerpt{}
		for _, e := range f.Evidence {
			if e.Location != nil {
				catalog[e.ID] = record.Excerpt{ID: e.ID, Path: e.Location.Path, Start: e.Location.StartLine, End: e.Location.EndLine, Kind: e.Kind, Origin: record.OriginCited}
			}
		}
		if lines := narrowedLines(f.Claims[0].EvidenceIDs, catalog); len(lines) > 0 {
			r.narrowed[f.ID] = lines
		}
	}
	return r
}

func fold(fs ...Finding) []Finding { return foldDuplicateFindings(foldReport(nil, fs...)) }

func foldedIDs(fs []Finding) (kept []string, into map[string]string) {
	into = map[string]string{}
	for _, f := range fs {
		kept = append(kept, f.ID)
		for _, m := range f.MergedFindings {
			into[m.ID] = f.ID
		}
	}
	slices.Sort(kept)
	return kept, into
}

// TC-631: findings two scopes wrote about the same narrowed lines fold, and
// findings that share a file but are distinct defects do not: other ranges,
// adjacent ranges, the same range in another category, another validation
// or disposition, an overlap below two fifths of the union, two candidates
// of one call, a refuted or unreviewed verdict, a diagnostic-bound
// hypothesis or triage finding, a lead-refined candidate.
func TestFoldTakesOnlyOneDefectOfTwoScopes(t *testing.T) {
	base := foldFinding("review_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 10, 20)
	if kept, into := foldedIDs(fold(base, foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 12, 20))); len(kept) != 1 || into["review_s001_investigate_1"] != "review_investigate_1" {
		t.Fatalf("one defect of two scopes did not fold: %v %v", kept, into)
	}
	// Two fifths of the union is the bound: lines 10-20 and 14-24 share 7
	// of 15 (folds); 10-20 and 15-25 share 6 of 16 (does not).
	if kept, _ := foldedIDs(fold(base, foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 14, 24))); len(kept) != 1 {
		t.Fatal("an overlap of 7 lines in 15 did not fold")
	}
	distinct := map[string]Finding{
		"other range":                 foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 40, 50),
		"adjacent range":              foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 21, 31),
		"other file":                  foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "b.go", 10, 20),
		"same range, other category":  foldFinding("review_s001_investigate_1", "concurrency", ValidationSupported, "medium", "a.go", 10, 20),
		"other validation":            foldFinding("review_s001_investigate_1", "error_handling", ValidationInconclusive, "medium", "a.go", 10, 20),
		"overlap below two fifths":    foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 15, 25),
		"one call's two candidates":   foldFinding("review_investigate_2", "error_handling", ValidationSupported, "medium", "a.go", 10, 20),
		"refuted":                     foldFinding("review_s001_investigate_1", "error_handling", ValidationRefuted, "medium", "a.go", 10, 20),
		"unreviewed":                  foldFinding("review_s001_investigate_1", "error_handling", ValidationUnreviewed, "medium", "a.go", 10, 20),
		"interpretation":              foldFinding("review_interpret_1", "error_handling", ValidationSupported, "medium", "a.go", 10, 20),
		"triage":                      foldFinding("review_t001_triage_1", "error_handling", ValidationSupported, "medium", "a.go", 10, 20),
		"linked observation":          foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 10, 20),
		"lead refinement":             foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 10, 20),
		"judged by a person":          foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 10, 20),
		"candidate cited a document":  foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 10, 20),
		"tool finding on those lines": foldFinding("fnd_0001", "error_handling", ValidationSupported, "medium", "a.go", 10, 20),
		"cites removed lines":         foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 10, 20),
	}
	// A finding that cites lines a pull request removed keeps them: it does
	// not fold, whichever side it would be on.
	x := distinct["cites removed lines"]
	x.Evidence = append(slices.Clone(x.Evidence), Evidence{ID: "rm", Kind: EvidenceRemoved, Removed: &RemovedLines{Path: "a.go", StartLine: 15, EndLine: 16, DiffSHA256: strings.Repeat("b", 64)}})
	distinct["cites removed lines"] = x
	if got := fold(x, base); len(got) != 2 || got[0].MergedFindings != nil || got[1].MergedFindings != nil {
		t.Fatalf("a finding citing removed lines folded: %+v", got)
	}
	x = distinct["linked observation"]
	x.ObservationIDs = []string{"obs_1"}
	distinct["linked observation"] = x
	x = distinct["lead refinement"]
	x.LeadRefinement = &LeadRefinement{TaskKey: "review.leads.s001", CandidateID: "investigate_1", Lead: "lead_1", OriginalTitle: "t"}
	distinct["lead refinement"] = x
	x = distinct["judged by a person"]
	v := int64(1)
	x.Disposition, x.DispositionVersion = "acknowledged", &v
	distinct["judged by a person"] = x
	x = distinct["candidate cited a document"]
	x.Evidence = []Evidence{x.Evidence[0]}
	x.Evidence[0].Kind = "document"
	distinct["candidate cited a document"] = x
	for name, other := range distinct {
		t.Run(name, func(t *testing.T) {
			got := fold(base, other)
			if len(got) != 2 || got[0].MergedFindings != nil || got[1].MergedFindings != nil {
				t.Fatalf("folded: %+v", got)
			}
		})
	}
}

// TC-639: a shared window is not a shared defect. Two scopes cite the same
// excerpt window (one evidence location, same category and validation) but
// narrow it to different lines: they do not fold. A candidate that cited a
// window whole, without lines of its own, never folds, even with another
// that cited the same window whole; a stored revision, which keeps no
// narrowed lines, folds nothing.
func TestSharedWindowIsNotOneDefect(t *testing.T) {
	window := Location{SnapshotID: "snap", Path: "a.go", StartLine: 1, EndLine: 80}
	withLines := func(id string, start, end int) (Finding, map[string][]lineSpan) {
		f := foldFinding(id, "correctness", ValidationSupported, "medium", "a.go", 1, 80)
		f.Evidence[0].Location = &window
		f.Locations = []Location{window}
		return f, map[string][]lineSpan{"a.go": {{Start: start, End: end}}}
	}
	a, la := withLines("review_investigate_1", 12, 14)
	b, lb := withLines("review_s001_investigate_1", 60, 63)
	r := Report{Findings: []Finding{a, b}, narrowed: map[string]map[string][]lineSpan{a.ID: la, b.ID: lb}}
	if got := foldDuplicateFindings(r); len(got) != 2 {
		t.Fatalf("one window, different narrowed lines folded: %+v", got)
	}
	// The same pair narrowed to one place folds.
	r.narrowed[b.ID] = map[string][]lineSpan{"a.go": {{Start: 12, End: 15}}}
	if got := foldDuplicateFindings(r); len(got) != 1 {
		t.Fatal("one window, the same narrowed lines did not fold")
	}
	// Whole windows: no narrowed lines on either side.
	if got := foldDuplicateFindings(foldReport([]string{a.ID, b.ID}, a, b)); len(got) != 2 {
		t.Fatal("two whole-window citations folded")
	}
	if got := foldDuplicateFindings(foldReport([]string{b.ID}, a, b)); len(got) != 2 {
		t.Fatal("a whole-window citation folded into a narrowed one")
	}
	if got := foldDuplicateFindings(Report{Findings: []Finding{a, b}}); len(got) != 2 {
		t.Fatal("a report without narrowed lines folded")
	}
	// Only cited excerpts count: the same lines sent as context, header,
	// declaration or explored code are no narrowing.
	for _, origin := range []string{"context", record.OriginHeader, record.OriginDeclaration, record.OriginExplored, ""} {
		catalog := map[string]record.Excerpt{"e": {ID: "e", Path: "a.go", Start: 12, End: 14, Kind: "code", Origin: origin}}
		if got := narrowedLines([]string{"e"}, catalog); len(got) != 0 {
			t.Errorf("origin %q counted as narrowed: %v", origin, got)
		}
	}
	// A window of one line names that line, as a range would.
	if got := narrowedLines([]string{"h"}, map[string]record.Excerpt{"h": {ID: "h", Path: "a.go", Start: 1, End: 1, Kind: "code", Origin: record.OriginHeader}}); !slices.Equal(got["a.go"], []lineSpan{{Start: 1, End: 1}}) {
		t.Fatalf("a one-line window is not its line: %v", got)
	}
	catalog := map[string]record.Excerpt{
		"x": {ID: "x", Path: "a.go", Start: 20, End: 22, Kind: "code", Origin: record.OriginCited},
		"y": {ID: "y", Path: "a.go", Start: 12, End: 14, Kind: "code", Origin: record.OriginCited},
		"z": {ID: "z", Path: "a.go", Start: 15, End: 16, Kind: "code", Origin: record.OriginCited},
		"d": {ID: "d", Path: "README.md", Start: 1, End: 4, Kind: "document", Origin: record.OriginCited},
	}
	if got := narrowedLines([]string{"x", "y", "z", "d", "missing"}, catalog); len(got) != 1 || !slices.Equal(got["a.go"], []lineSpan{{Start: 12, End: 16}, {Start: 20, End: 22}}) {
		t.Fatalf("narrowed lines %v", got)
	}
}

// TC-632: which finding stays and its ID do not depend on the order the
// calls ran in or the findings were listed: the highest severity stays,
// then the lowest finding ID. A finding that stays takes one finding of each
// other scope, folding is the same done twice, and the stays' own fields
// are unchanged.
func TestFoldIsDeterministic(t *testing.T) {
	a := foldFinding("review_investigate_3", "correctness", ValidationSupported, "low", "a.go", 10, 20)
	b := foldFinding("review_s002_investigate_1", "correctness", ValidationSupported, "high", "a.go", 10, 20)
	c := foldFinding("review_s001_investigate_4", "correctness", ValidationSupported, "high", "a.go", 11, 20)
	d := foldFinding("review_s001_investigate_5", "correctness", ValidationSupported, "high", "a.go", 10, 19)
	orders := [][]Finding{{a, b, c, d}, {d, c, b, a}, {b, d, a, c}, {c, a, d, b}}
	var want []Finding
	var wantReport Report
	for i, order := range orders {
		r := foldReport(nil, order...)
		got := foldDuplicateFindings(r)
		slices.SortFunc(got, func(x, y Finding) int { return strings.Compare(x.ID, y.ID) })
		if i == 0 {
			want, wantReport = got, r
			continue
		}
		if len(got) != len(want) {
			t.Fatalf("order %d: %d findings, %d first", i, len(got), len(want))
		}
		for j := range got {
			if got[j].ID != want[j].ID || !slices.EqualFunc(got[j].MergedFindings, want[j].MergedFindings, func(x, y MergedFinding) bool { return x.ID == y.ID }) {
				t.Fatalf("order %d: %+v differs from %+v", i, got[j], want[j])
			}
		}
	}
	kept, into := foldedIDs(want)
	// s001_4 (high) stays; s002_1 (high, other scope) and investigate_3
	// (low, other scope) fold into it; s001_5 is a second candidate of the
	// stay's own scope and stays apart.
	if !slices.Equal(kept, []string{"review_s001_investigate_4", "review_s001_investigate_5"}) ||
		into["review_s002_investigate_1"] != "review_s001_investigate_4" || into["review_investigate_3"] != "review_s001_investigate_4" {
		t.Fatalf("kept %v folded %v", kept, into)
	}
	stay := want[slices.IndexFunc(want, func(f Finding) bool { return f.ID == "review_s001_investigate_4" })]
	if stay.Severity != "high" || stay.Fingerprint != c.Fingerprint || stay.Validation != c.Validation {
		t.Fatalf("the stay's own fields changed: %+v", stay)
	}
	wantReport.Findings = want
	if again := foldDuplicateFindings(wantReport); len(again) != len(want) {
		t.Fatal("folding twice folds again")
	}
}

// TC-633: a folded finding loses nothing and lends nothing. Its title,
// condition, impact, every evidence item it carried with its place, the
// evidence its verdict cited against it, its task, severity and identity
// are recorded on its merged entry; the finding that shows it keeps exactly
// its own evidence, counterevidence, locations, claims and validation, so
// what is said about that finding (its sources, fix request, locations) is
// its own verify call's.
func TestFoldKeepsEverything(t *testing.T) {
	a := foldFinding("review_investigate_1", "correctness", ValidationInconclusive, "medium", "a.go", 10, 20)
	b := foldFinding("review_s003_investigate_2", "correctness", ValidationInconclusive, "low", "a.go", 10, 20)
	b.Evidence[0].ID = "ev_other_window"
	b.Claims[0].EvidenceIDs = []string{"ev_other_window"}
	counter := Location{SnapshotID: "snap", Path: "b.go", StartLine: 1, EndLine: 4, Symbol: "Close"}
	b.Evidence = append(b.Evidence, Evidence{ID: "ev_counter", Kind: "code", Location: &counter, BlobSHA256: strings.Repeat("b", 64)})
	b.CounterevidenceIDs = []string{"ev_counter"}
	b.Locations = append(b.Locations, counter)
	own := a
	got := fold(b, a)
	if len(got) != 1 {
		t.Fatalf("%d findings", len(got))
	}
	f := got[0]
	m := f.MergedFindings[0]
	if f.ID != "review_investigate_1" || m.ID != b.ID || m.TaskKey != "review.investigate.s003" || m.Severity != "low" ||
		m.Title != b.Title || m.Condition != b.Conditions[0].Statement || m.Impact != b.Impact ||
		m.Fingerprint != b.Fingerprint || m.FingerprintBasis == nil || !slices.Equal(m.CounterevidenceIDs, []string{"ev_counter"}) ||
		len(m.Evidence) != 2 || m.Evidence[0].ID != "ev_other_window" || m.Evidence[1].ID != "ev_counter" || *m.Evidence[1].Location != counter || m.Evidence[1].BlobSHA256 != strings.Repeat("b", 64) {
		t.Fatalf("merged %+v", m)
	}
	f.MergedFindings = nil
	if !reflect.DeepEqual(f, own) {
		t.Fatalf("the finding that stays changed: %+v", f)
	}
	if n := FingerprintOccurrences(got); n[a.Fingerprint] != 1 || n[b.Fingerprint] != 1 || MergedCount(got) != 1 {
		t.Fatalf("occurrences %v", n)
	}
	// The renderers show the folded finding in a disclosure of its own: its
	// statement, places and task, none of it as the stay's evidence.
	lines := strings.Join(mergedDetails(Korean, m), "\n")
	for _, want := range []string{b.Conditions[0].Statement, b.Impact, "a.go:10-20", "b.go:1-4 (반대 근거)", "review.investigate.s003"} {
		if !strings.Contains(lines, want) {
			t.Errorf("disclosure lacks %q: %s", want, lines)
		}
	}
}

// TC-634: reading checks a fold's structure only (A107): a merged finding
// in a builder 31 revision, a merged ID that is also a listed finding, one
// of the stay's own scope, of a task that was not planned, without its
// statement or its evidence, with evidence outside the snapshot or
// counterevidence it does not carry, is refused; a builder 32 revision
// whose findings today's rule would still fold opens on read and is refused
// only at build time.
func TestFoldedFindingsValidation(t *testing.T) {
	r := storedExample(t, "testdata/report-folded.json")
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(r.Findings, func(f Finding) bool { return len(f.MergedFindings) > 0 })
	if at < 0 {
		t.Fatal("the fixture folds nothing")
	}
	for name, change := range map[string]func(r *Report){
		"builder 31":               func(r *Report) { r.Builder.Version = "31" },
		"listed twice":             func(r *Report) { r.Findings[at].MergedFindings[0].ID = r.Findings[at].ID },
		"own scope":                func(r *Report) { r.Findings[at].MergedFindings[0].ID = "review_investigate_9" },
		"task not planned":         func(r *Report) { r.Findings[at].MergedFindings[0].TaskKey = "review.investigate.s999" },
		"no title":                 func(r *Report) { r.Findings[at].MergedFindings[0].Title = " " },
		"no condition":             func(r *Report) { r.Findings[at].MergedFindings[0].Condition = "" },
		"impact omitted with code": func(r *Report) { r.Findings[at].MergedFindings[0].Impact = textOmitted },
		"no evidence":              func(r *Report) { r.Findings[at].MergedFindings[0].Evidence = nil },
		"evidence of another snapshot": func(r *Report) {
			l := *r.Findings[at].MergedFindings[0].Evidence[0].Location
			l.SnapshotID = "snap_other"
			r.Findings[at].MergedFindings[0].Evidence[0].Location = &l
		},
		"counter not evidence":  func(r *Report) { r.Findings[at].MergedFindings[0].CounterevidenceIDs = []string{"ev_missing"} },
		"no identity with code": func(r *Report) { r.Findings[at].MergedFindings[0].Fingerprint = "" },
		"empty":                 func(r *Report) { r.Findings[at].MergedFindings = []MergedFinding{} },
		"on a refuted finding":  func(r *Report) { r.Findings[at].Validation = ValidationRefuted },
	} {
		t.Run(name, func(t *testing.T) {
			x := storedExample(t, "testdata/report-folded.json")
			change(&x)
			if err := ValidateStored(x); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	// Today's rule is applied at build time only: a rule that would fold
	// more refuses the built report there; reading never applies it.
	more := currentRules()
	more.fold = func(r Report) []Finding { return r.Findings[:len(r.Findings)-1] }
	if err := validateReport(r, more); err == nil || !strings.Contains(err.Error(), "not folded") {
		t.Fatalf("building accepts a fold today's rule would extend: %v", err)
	}
	if err := ValidateStored(r); err != nil {
		t.Fatal(err)
	}
	// The section's count of folded findings is checked against the
	// findings when the report is built; a negative count never opens.
	miscount := storedExample(t, "testdata/report-folded.json")
	miscount.CodeReview.MergedFindings++
	if err := ValidateBuilt(miscount); err == nil {
		t.Fatal("a miscounted section was built")
	}
	if err := ValidateStored(miscount); err != nil {
		t.Fatalf("reading applies the build-time count: %v", err)
	}
	miscount.CodeReview.MergedFindings = -1
	if err := ValidateStored(miscount); err == nil {
		t.Fatal("a negative count opened")
	}
	// A builder before the fold is not held to it.
	old := Report{Builder: Builder{Version: "31"}, Findings: []Finding{}}
	if err := validateMergedFindings(old, more); err != nil {
		t.Fatalf("builder 31 held to the fold: %v", err)
	}
	// The code-free export keeps the folded findings' structure and none of
	// their text or identity.
	free := Project(r, false)
	m := free.Findings[at].MergedFindings[0]
	if m.Title != textOmitted || m.Condition != textOmitted || m.Impact != textOmitted || m.Fingerprint != "" || m.FingerprintBasis != nil || len(m.Evidence) == 0 {
		t.Fatalf("code-free merged finding %+v", m)
	}
	if err := ValidateStored(free); err != nil {
		t.Fatalf("code-free export: %v", err)
	}
}

// TC-643: what a report says about the finding that shows a folded one is
// that finding's own: its fix request and its SARIF result and related
// locations name none of the folded finding's places, and the Markdown and
// HTML show those places only inside the disclosure of the folded finding.
func TestFoldedEvidenceStaysInItsDisclosure(t *testing.T) {
	r := storedExample(t, "testdata/report-folded.json")
	at := slices.IndexFunc(r.Findings, func(f Finding) bool { return len(f.MergedFindings) > 0 })
	elsewhere := Location{SnapshotID: r.Inputs.SnapshotID, Path: "zz/folded_only.go", StartLine: 5, EndLine: 6}
	r.Findings[at].MergedFindings[0].Evidence = append(r.Findings[at].MergedFindings[0].Evidence,
		MergedEvidence{ID: "ev_folded_only", Kind: "code", Location: &elsewhere, BlobSHA256: strings.Repeat("c", 64)})
	if err := ValidateStored(r); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("0", 64)
	sarif, err := RenderSARIF(r, digest, Korean)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sarif), elsewhere.Path) {
		t.Fatal("SARIF names a folded finding's place")
	}
	fix, err := BuildFixRequest(FixRequestInput{Report: r, FindingID: r.Findings[at].ID}, Korean)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fix.Title+fix.Body, elsewhere.Path) {
		t.Fatal("the fix request names a folded finding's place")
	}
	md := string(RenderMarkdownAt(r, digest, Korean, DetailFull))
	escaped := mdText(elsewhere.Path)
	shown := 0
	for _, line := range strings.Split(md, "\n") {
		if strings.Contains(line, escaped) {
			shown++
			if !strings.Contains(line, mdText(Korean.Label("finding.merged_locations"))) {
				t.Fatalf("a folded finding's place outside its disclosure: %q", line)
			}
		}
	}
	html, err := RenderHTMLAt(r, digest, Korean, DetailFull)
	if err != nil {
		t.Fatal(err)
	}
	if n, inside := strings.Count(string(html), elsewhere.Path), strings.Count(string(html), Korean.Label("finding.merged_locations")+" · "); shown == 0 || n == 0 || n > inside {
		t.Fatalf("the folded place is shown %d times in Markdown, %d in HTML with %d disclosures", shown, n, inside)
	}
}
