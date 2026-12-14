package report

import (
	"bytes"
	"encoding/json"
	"html"
	"os"
	"slices"
	"strings"
	"testing"
)

// openingFixtures are the stored examples whose openings the Markdown, the
// HTML and the web screen (web/src/reportOpening.test.tsx) must all show the
// same way: an action card with notices, an accepted review without one, and
// a review that was not performed.
var openingFixtures = []string{"../../examples/report.json", "../../examples/report-slices.json", "../../examples/report-pull-request.json"}

// openingOutput is what an output shows of an opening, in order. The web
// test reads the same file (testdata/opening-outputs.json) and checks that
// its screen shows these items, in this order, with these words.
type openingOutput struct {
	Actions    []string `json:"actions"`
	Candidates []string `json:"candidates"`
	Secondary  []string `json:"secondary"`
	Mismatches []int    `json:"mismatches"`
	Lead       string   `json:"lead"`
	Notes      []string `json:"notes"`
	Coverage   string   `json:"coverage"`
	Notices    []string `json:"notices"`
}

// inOrder reports whether every text occurs in out after the one before it,
// as the Markdown or the HTML writes it.
func inOrder(out string, texts []string) (string, bool) {
	at := 0
	for _, text := range texts {
		i := -1
		for _, form := range []string{text, mdText(text), html.EscapeString(text)} {
			if j := strings.Index(out[at:], form); j >= 0 && (i < 0 || j < i) {
				i = j
			}
		}
		if i < 0 {
			return text, false
		}
		at += i + 1
	}
	return "", true
}

// The builder decides the opening once (overview.opening) and the three
// outputs show that model: the same cards, candidates, secondary items and
// document mismatches in the same order, with the same lead, notes, coverage
// line and notices.
func TestStoredOpeningIsWhatEveryOutputShows(t *testing.T) {
	outputs := map[string]openingOutput{}
	for _, path := range openingFixtures {
		r := exampleFile(t, path)
		o := r.Overview.Opening
		if o == nil || !builderAtLeast(r.Builder.Version, OpeningSince) {
			t.Fatalf("%s: builder %s stored no opening", path, r.Builder.Version)
		}
		if want := openingOf(r); !openingEqual(*want, *o) {
			t.Fatalf("%s: the stored opening is not the builder's", path)
		}
		a := newSummaryView(r, "", Korean).Actions
		var cards, candidates, secondary []string
		for _, c := range a.Cards {
			cards = append(cards, c.FindingID)
		}
		for _, row := range a.Candidates.Rows {
			candidates = append(candidates, row.Link)
		}
		for _, row := range a.Secondary.Rows {
			secondary = append(secondary, row.Link)
		}
		if !slices.Equal(cards, o.Actions) || len(candidates) != len(o.Candidates) || len(secondary) != len(o.Secondary) ||
			len(a.Mismatches)+len(a.MismatchMore) != len(o.Mismatches) {
			t.Fatalf("%s: the view shows cards %v, candidates %v, secondary %v; stored %+v", path, cards, candidates, secondary, o)
		}
		for i, link := range candidates {
			if link != "" && link != o.Candidates[i] {
				t.Fatalf("%s: candidate %d is %s, stored %s", path, i, link, o.Candidates[i])
			}
		}
		var notices []string
		for _, n := range a.Notices {
			notices = append(notices, n.Text)
		}
		got := openingOutput{Actions: o.Actions, Candidates: o.Candidates, Secondary: o.Secondary, Mismatches: o.Mismatches,
			Lead: a.Lead, Notes: a.Paras, Coverage: a.CoverageLine, Notices: notices}
		if got.Notes == nil {
			got.Notes = []string{}
		}
		if got.Notices == nil {
			got.Notices = []string{}
		}
		// The Markdown and the HTML of both detail levels say it in order.
		texts := append(append([]string{}, a.Lead), a.Paras...)
		texts = append(texts, notices...)
		for _, detail := range []string{DetailSummary, DetailFull} {
			md, h := renderBoth(t, r, detail)
			for format, out := range map[string]string{"markdown": md, "html": h} {
				if missing, ok := inOrder(out, texts); !ok {
					t.Errorf("%s %s %s: %q is missing or out of order", path, detail, format, missing)
				}
				if a.CoverageLine != "" {
					if _, ok := inOrder(out, []string{a.CoverageLine}); !ok {
						t.Errorf("%s %s %s: the coverage line is missing", path, detail, format)
					}
				}
				for i := 1; i < len(cards); i++ {
					if strings.Index(out, `id="action-`+cards[i-1]+`"`) > strings.Index(out, `id="action-`+cards[i]+`"`) {
						t.Errorf("%s %s %s: card %s is not before %s", path, detail, format, cards[i-1], cards[i])
					}
				}
			}
		}
		outputs[strings.TrimPrefix(path, "../../examples/")] = got
	}
	b, err := json.MarshalIndent(outputs, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	const golden = "testdata/opening-outputs.json"
	if os.Getenv("CODEYE_UPDATE_EXAMPLES") == "1" {
		if err := os.WriteFile(golden, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, want) {
		t.Fatalf("%s is not what the outputs show; rerun with CODEYE_UPDATE_EXAMPLES=1", golden)
	}
}

// openingEqual compares two openings as they are stored.
func openingEqual(a, b OverviewOpening) bool {
	key := func(o OverviewOpening) string {
		b, _ := json.Marshal(o)
		return string(b)
	}
	return key(a) == key(b)
}

// readStored stores r and reads it back the way every API reads a revision.
func readStored(t *testing.T, r Report) Report {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal(b)
	if err != nil {
		t.Fatalf("a stored revision does not open: %v", err)
	}
	return got
}

// renderStored renders the Markdown and the HTML of both detail levels of a
// stored revision as it is, without deciding its opening again.
func renderStored(t *testing.T, r Report) []string {
	t.Helper()
	digest := strings.Repeat("0", 64)
	var out []string
	for _, detail := range []string{DetailSummary, DetailFull} {
		out = append(out, string(RenderMarkdownAt(r, digest, Korean, detail)))
		h, err := RenderHTMLAt(r, digest, Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(h))
	}
	return out
}

// withLabel gives the catalog a text for code (or takes it away for an empty
// text) until the test ends, as a later release might.
func withLabel(t *testing.T, code, text string) {
	t.Helper()
	for i, table := range []map[string]string{Korean.Codes, Korean.ModelReasons} {
		before, had := table[code]
		switch {
		case text == "":
			delete(table, code)
		case i == 0:
			table[code] = text
		}
		t.Cleanup(func() {
			if had {
				table[code] = before
			} else {
				delete(table, code)
			}
		})
	}
	if text == "" {
		if _, ok := Korean.CodeLabel(code); ok {
			t.Fatalf("%s is still worded", code)
		}
	}
}

// The stored opening does not depend on which codes the label catalog words:
// a review reason no label names yet is stored as its code, and a stored
// revision keeps opening and showing that note when a later release adds the
// label or takes a known one away. The review reason note is a note of the
// AI-centred opening before builder 36.
func TestStoredReviewReasonOutlivesTheCatalog(t *testing.T) {
	const future = "review_reason_from_a_later_release"
	if _, ok := Korean.CodeLabel(future); ok {
		t.Fatal("the code is already worded")
	}
	r := exampleFile(t, "../../examples/report-pull-request.json")
	atBuilder(&r, "35")
	ai := &r.Coverage.AIReview
	reason := future
	ai.Reason = &reason
	overview := *r.Overview
	r.Overview = &overview
	r.Overview.Opening = openingOf(r)
	if !slices.ContainsFunc(r.Overview.Opening.Notes, func(n OpeningNote) bool { return n.Code == OpeningReviewReason && n.Reason == future }) {
		t.Fatalf("the opening dropped the review reason no label names: %+v", r.Overview.Opening.Notes)
	}
	shows := func(t *testing.T, r Report, text string) {
		t.Helper()
		for _, out := range renderStored(t, readStored(t, r)) {
			if _, ok := inOrder(out, []string{text}); !ok {
				t.Fatalf("an output does not show %q", text)
			}
		}
	}
	// Today: the code itself.
	shows(t, r, future)
	// A later release words the code: the same stored revision opens and says it.
	t.Run("label added", func(t *testing.T) {
		withLabel(t, future, "나중 릴리스가 정한 사유입니다")
		shows(t, r, "나중 릴리스가 정한 사유입니다")
	})
	// A later release takes away the label of the code the example recorded.
	t.Run("label removed", func(t *testing.T) {
		known := exampleFile(t, "../../examples/report-pull-request.json")
		atBuilder(&known, "35")
		known = reopened(known)
		code := *known.Coverage.AIReview.Reason
		if _, ok := Korean.CodeLabel(code); !ok {
			t.Fatalf("%s has no label", code)
		}
		withLabel(t, code, "")
		shows(t, known, code)
	})
}

// Reading a stored revision checks the opening's structure and does not
// decide it again: a model that differs from what today's rules would decide
// but is well formed opens, and the outputs show the stored model (of a
// builder 35 revision, whose opening holds the AI review's notes).
func TestStoredOpeningIsNotDecidedAgainOnRead(t *testing.T) {
	r := storedExample(t, "../../examples/report-slices.json")
	atBuilder(&r, "35")
	r = reopened(r)
	stored := *r.Overview.Opening
	if len(stored.Candidates) < 2 || !slices.ContainsFunc(stored.Notes, func(n OpeningNote) bool { return n.Code == OpeningNoneNotAProof }) {
		t.Fatal("the example changed; revisit this test")
	}
	changed := stored
	changed.Candidates = slices.Clone(stored.Candidates)
	slices.Reverse(changed.Candidates)
	changed.Notes = slices.DeleteFunc(slices.Clone(stored.Notes), func(n OpeningNote) bool { return n.Code == OpeningNoneNotAProof })
	overview := *r.Overview
	overview.Opening = &changed
	r.Overview = &overview
	if openingEqual(*openingOf(r), changed) {
		t.Fatal("the edit did not change the model")
	}
	got := readStored(t, r)
	if !openingEqual(*got.opening(), changed) {
		t.Fatal("reading replaced the stored opening")
	}
	proof := Korean.Label("actions.none_not_a_proof")
	for _, out := range renderStored(t, got) {
		if strings.Contains(out, proof) || strings.Contains(out, html.EscapeString(proof)) {
			t.Fatal("an output shows a note the stored opening does not have")
		}
	}
	a := newSummaryView(got, "", Korean).Actions
	var candidates []string
	for _, row := range a.Candidates.Rows {
		candidates = append(candidates, row.Link)
	}
	for i, link := range candidates {
		if link != "" && link != changed.Candidates[i] {
			t.Fatalf("candidate %d is %s, stored %s", i, link, changed.Candidates[i])
		}
	}
	// What the structure check still refuses.
	refuse := func(base Report, name string, edit func(o *OverviewOpening)) {
		t.Helper()
		bad := *base.Overview.Opening
		bad.Candidates = slices.Clone(bad.Candidates)
		bad.Secondary = slices.Clone(bad.Secondary)
		bad.Notes = slices.Clone(bad.Notes)
		edit(&bad)
		overview := *base.Overview
		overview.Opening = &bad
		base.Overview = &overview
		if err := ValidateBuilt(base); err == nil {
			t.Errorf("%s validated", name)
		}
	}
	refuse(r, "a count that is not its list's", func(o *OverviewOpening) { o.Candidates = o.Candidates[1:] })
	refuse(r, "an unknown note", func(o *OverviewOpening) { o.Notes = append(o.Notes, OpeningNote{Code: "all_clear"}) })
	actions := storedExample(t, "../../examples/report.json")
	atBuilder(&actions, "35")
	actions = reopened(actions)
	o := actions.Overview.Opening
	listed := slices.Concat(o.Actions, o.Candidates, o.Secondary, o.RemainingPriorities)
	i := slices.IndexFunc(actions.Findings, func(f Finding) bool { return f.Validation == ValidationRefuted && !slices.Contains(listed, f.ID) })
	if i < 0 || len(o.Notes) > 0 {
		t.Fatal("the example changed; revisit this test")
	}
	refuse(actions, "a refuted finding among the secondary items", func(o *OverviewOpening) { o.Secondary = append(o.Secondary, actions.Findings[i].ID) })
	refuse(actions, "a refuted finding as a card", func(o *OverviewOpening) { o.Actions = append(slices.Clone(o.Actions), actions.Findings[i].ID) })
}

// A revision of an earlier builder has no stored opening; the renderers decide
// it from the stored data the way they did before, and the validator refuses
// an opening such a revision claims to have.
func TestEarlierBuilderOpeningIsDecidedAtRender(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	// The rules before builder 36 decide the same opening at render time;
	// a graded opening is the builder's own (TestGradedOpeningListsEveryArea).
	before := r
	atBuilder(&before, "35")
	stored := *openingOf(before)
	overview := *r.Overview
	overview.Opening = nil
	r.Overview = &overview
	atBuilder(&r, "28")
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if got := r.opening(); !openingEqual(*got, stored) {
		t.Fatalf("render-time opening %+v, stored %+v", got, stored)
	}
	overview.Opening = &stored
	if err := ValidateBuilt(r); err == nil {
		t.Fatal("a builder-28 revision claimed an opening")
	}
	// From OpeningSince the opening is required and must be the builder's.
	atBuilder(&r, BuilderVersion)
	overview.Opening = nil
	if err := ValidateBuilt(r); err == nil {
		t.Fatal("a current revision without an opening validated")
	}
	// A code-free export keeps the stored model.
	graded := *openingOf(r)
	overview.Opening = &graded
	if err := ValidateBuilt(Project(r, false)); err != nil {
		t.Fatal(err)
	}
	if p := Project(r, false); p.Overview.Opening == nil || !openingEqual(*p.Overview.Opening, graded) {
		t.Fatal("the code-free export changed the opening")
	}
}
