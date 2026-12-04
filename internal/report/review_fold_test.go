package report

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// foldFinding is a verified investigation finding whose candidate cited one
// code range (the evidence ID names path and lines).
func foldFinding(id, category, validation, severity, path string, start, end int) Finding {
	ev := "ev_" + strings.ReplaceAll(path, "/", "_") + "_" + itoa(start) + "_" + itoa(end)
	loc := Location{SnapshotID: "snap", Path: path, StartLine: start, EndLine: end}
	b := FingerprintBasis{Scheme: FingerprintScheme, Producer: ProducerModel, Analyzer: AnalyzerReview, Rule: CauseCandidate + ":" + category,
		Paths: []string{path}, Symbols: []string{}, Context: ContextUnavailable}
	return Finding{ID: id, Category: category, Validation: validation, Severity: severity, Disposition: "open",
		Claims:             []Claim{{Assertion: "t", Kind: "inferred", EvidenceIDs: []string{ev}}},
		Evidence:           []Evidence{{ID: ev, Kind: "code", Location: &loc, BlobSHA256: strings.Repeat("a", 64)}},
		Locations:          []Location{loc},
		CounterevidenceIDs: []string{}, ObservationIDs: []string{},
		Fingerprint:        "fp2:" + domain.Digest([]byte(id)), FingerprintBasis: &b}
}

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

// TC-631: findings two scopes wrote about the same cited lines fold, and
// findings that share a file but are distinct defects do not: other ranges,
// adjacent ranges, the same range in another category, another validation
// or disposition, an overlap below two fifths of the union, two candidates
// of one call, a refuted or unreviewed verdict, a diagnostic-bound
// hypothesis or triage finding, a lead-refined candidate.
func TestFoldTakesOnlyOneDefectOfTwoScopes(t *testing.T) {
	base := foldFinding("review_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 10, 20)
	if kept, into := foldedIDs(foldDuplicateFindings([]Finding{base, foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 12, 20)})); len(kept) != 1 || into["review_s001_investigate_1"] != "review_investigate_1" {
		t.Fatalf("one defect of two scopes did not fold: %v %v", kept, into)
	}
	// Two fifths of the union is the bound: lines 10-20 and 14-24 share 7
	// of 15 (folds); 10-20 and 15-25 share 6 of 16 (does not).
	if kept, _ := foldedIDs(foldDuplicateFindings([]Finding{base, foldFinding("review_s001_investigate_1", "error_handling", ValidationSupported, "medium", "a.go", 14, 24)})); len(kept) != 1 {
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
	}
	x := distinct["linked observation"]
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
	x.Evidence[0].Kind = "document"
	distinct["candidate cited a document"] = x
	for name, other := range distinct {
		t.Run(name, func(t *testing.T) {
			got := foldDuplicateFindings([]Finding{base, other})
			if len(got) != 2 || got[0].MergedFindings != nil || got[1].MergedFindings != nil {
				t.Fatalf("folded: %+v", got)
			}
		})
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
	for i, order := range orders {
		got := foldDuplicateFindings(order)
		slices.SortFunc(got, func(x, y Finding) int { return strings.Compare(x.ID, y.ID) })
		if i == 0 {
			want = got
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
	if again := foldDuplicateFindings(want); len(again) != len(want) {
		t.Fatal("folding twice folds again")
	}
}

// TC-633: a folded finding loses nothing. Every evidence item it carried is
// in the finding that shows it and listed on its record with the evidence
// its verdict cited against it, which stays counterevidence; its task,
// severity and identity are recorded. The validation is the one both share,
// never raised.
func TestFoldKeepsEverything(t *testing.T) {
	a := foldFinding("review_investigate_1", "correctness", ValidationInconclusive, "medium", "a.go", 10, 20)
	b := foldFinding("review_s003_investigate_2", "correctness", ValidationInconclusive, "low", "a.go", 10, 20)
	b.Evidence[0].ID = "ev_other_window"
	b.Claims[0].EvidenceIDs = []string{"ev_other_window"}
	counter := Location{SnapshotID: "snap", Path: "b.go", StartLine: 1, EndLine: 4}
	b.Evidence = append(b.Evidence, Evidence{ID: "ev_counter", Kind: "code", Location: &counter, BlobSHA256: strings.Repeat("b", 64)})
	b.CounterevidenceIDs = []string{"ev_counter"}
	got := foldDuplicateFindings([]Finding{b, a})
	if len(got) != 1 {
		t.Fatalf("%d findings", len(got))
	}
	f := got[0]
	m := f.MergedFindings[0]
	if f.ID != "review_investigate_1" || f.Validation != ValidationInconclusive || f.Severity != "medium" ||
		m.ID != b.ID || m.TaskKey != "review.investigate.s003" || m.Severity != "low" || m.Fingerprint != b.Fingerprint || m.FingerprintBasis == nil ||
		!slices.Equal(m.EvidenceIDs, []string{"ev_other_window", "ev_counter"}) || !slices.Equal(m.CounterevidenceIDs, []string{"ev_counter"}) {
		t.Fatalf("folded %+v merged %+v", f, m)
	}
	ids := []string{}
	for _, e := range f.Evidence {
		ids = append(ids, e.ID)
	}
	if !slices.Equal(ids, []string{a.Evidence[0].ID, "ev_other_window", "ev_counter"}) || !slices.Contains(f.CounterevidenceIDs, "ev_counter") ||
		!slices.Contains(f.Locations, counter) {
		t.Fatalf("evidence %v counter %v locations %v", ids, f.CounterevidenceIDs, f.Locations)
	}
	if n := FingerprintOccurrences(got); n[a.Fingerprint] != 1 || n[b.Fingerprint] != 1 {
		t.Fatalf("occurrences %v", n)
	}
}

// TC-634: reading checks a fold's structure only (A107): a merged finding
// in a builder 31 revision, a merged ID that is also a listed finding, one
// of the stay's own scope, of a task that was not planned, or evidence the
// finding lacks is refused; a builder 32 revision whose findings today's
// rule would still fold opens on read and is refused only at build time.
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
		"builder 31":            func(r *Report) { r.Builder.Version = "31" },
		"listed twice":          func(r *Report) { r.Findings[at].MergedFindings[0].ID = r.Findings[at].ID },
		"own scope":             func(r *Report) { r.Findings[at].MergedFindings[0].ID = "review_investigate_9" },
		"task not planned":      func(r *Report) { r.Findings[at].MergedFindings[0].TaskKey = "review.investigate.s999" },
		"evidence it lacks":     func(r *Report) { r.Findings[at].MergedFindings[0].EvidenceIDs = []string{"ev_missing"} },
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
	more.fold = func(f []Finding) []Finding { return f[:len(f)-1] }
	if err := validateReport(r, more); err == nil || !strings.Contains(err.Error(), "not folded") {
		t.Fatalf("building accepts a fold today's rule would extend: %v", err)
	}
	if err := ValidateStored(r); err != nil {
		t.Fatal(err)
	}
	// A builder before the fold is not held to it.
	old := Report{Builder: Builder{Version: "31"}, Findings: []Finding{}}
	if err := validateMergedFindings(old, more); err != nil {
		t.Fatalf("builder 31 held to the fold: %v", err)
	}
}
