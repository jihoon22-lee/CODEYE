package report

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
)

//go:embed reportui/overview_glossary.json
var overviewGlossaryJSON []byte

//go:embed reportui/reading_guide_ko.json
var readingGuideJSON []byte

var koreanGuideLines = func() []string {
	var entries struct{ Export []string }
	if err := json.Unmarshal(readingGuideJSON, &entries); err != nil {
		panic(err)
	}
	return entries.Export
}()

func (v view) ReadingGuide() secPart {
	if v.R.Analysis != nil {
		guide := "analysis.guide"
		if v.R.hasReadingSummary() {
			guide = "assessment.guide"
		}
		lines := strings.Split(v.L.Label(guide), "\n")
		if len(v.R.Analysis.folded()) > 0 {
			lines = append(lines, v.L.Label("analysis.guide_folded"))
		}
		if e := v.R.Analysis.Earlier; e != nil {
			lines = append(lines, v.L.Label("analysis.guide_earlier"))
			if e.Fixed > 0 {
				lines = append(lines, v.L.Label("analysis.guide_fixed"))
			}
		}
		return secPart{Fold: v.L.Label("reading.guide"), Paras: lines}
	}
	return secPart{Fold: v.L.Label("reading.guide"), Paras: v.L.GuideLines}
}

type reportTerm struct {
	Name, Definition, Pattern string
	Source                    bool
	match                     *regexp.Regexp
}

var overviewGlossary = func() []reportTerm {
	var terms []reportTerm
	if err := json.Unmarshal(overviewGlossaryJSON, &terms); err != nil {
		panic(err)
	}
	for i := range terms {
		if terms[i].Pattern != "" {
			terms[i].match = regexp.MustCompile("(?i)" + terms[i].Pattern)
		}
	}
	return terms
}()

func decisionGlossary(d projectDecision) []reportTerm {
	texts := []string{d.Title, d.DocumentClaim, d.Reason, d.Condition, d.Boundary, d.Limitation, d.Next}
	hasSources := len(d.Sources) > 0
	for _, row := range d.ComparisonRows {
		texts = append(texts, row.Text)
		hasSources = hasSources || len(row.Sources) > 0
	}
	var terms []reportTerm
	for _, term := range overviewGlossary {
		if term.Source && hasSources {
			terms = append(terms, term)
		} else if term.match != nil {
			for _, text := range texts {
				if term.match.MatchString(text) {
					terms = append(terms, term)
					break
				}
			}
		}
	}
	return terms
}
