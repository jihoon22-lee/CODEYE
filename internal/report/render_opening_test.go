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

// A revision of an earlier builder has no stored opening; the renderers decide
// it from the stored data the way they did before, and the validator refuses
// an opening such a revision claims to have.
func TestEarlierBuilderOpeningIsDecidedAtRender(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	stored := *r.Overview.Opening
	overview := *r.Overview
	overview.Opening = nil
	r.Overview = &overview
	r.Builder.Version = "28"
	if err := ValidateReport(r); err != nil {
		t.Fatal(err)
	}
	if got := r.opening(); !openingEqual(*got, stored) {
		t.Fatalf("render-time opening %+v, stored %+v", got, stored)
	}
	overview.Opening = &stored
	if err := ValidateReport(r); err == nil {
		t.Fatal("a builder-28 revision claimed an opening")
	}
	// From OpeningSince the opening is required and must be the builder's.
	r.Builder.Version = BuilderVersion
	overview.Opening = nil
	if err := ValidateReport(r); err == nil {
		t.Fatal("a current revision without an opening validated")
	}
	changed := stored
	changed.Actions = []string{}
	changed.Lead = OpeningLeadNoneFound
	overview.Opening = &changed
	if err := ValidateReport(r); err == nil {
		t.Fatal("an opening that differs from the report data validated")
	}
	// A code-free export keeps the stored model.
	overview.Opening = &stored
	if err := ValidateReport(Project(r, false)); err != nil {
		t.Fatal(err)
	}
	if p := Project(r, false); p.Overview.Opening == nil || !openingEqual(*p.Overview.Opening, stored) {
		t.Fatal("the code-free export changed the opening")
	}
}
