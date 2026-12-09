package report

import (
	"slices"
	"strconv"
	"strings"
)

// The saved HTML page reads like the web report (docs/DECISIONS.md A132):
// the result in numbers beside the title, the items to check first, every
// finding on one line each, then the sections. These views are read only by
// the HTML template; the Markdown export and the stored document do not
// change with them.

// exportKeyFacts is the result in numbers, counted from the structured
// findings and gaps of the report, never from its prose.
type exportKeyFacts struct {
	Label, FindingsLabel, RefutedLabel, GapsLabel string
	// Findings are the findings not refuted; Refuted the refuted ones.
	Findings, Refuted int
	Severities        []exportSeverityCount
	// Gaps is the number of analysis gaps. Zero is drawn as zero, not as
	// "everything analysed": the gap section says what ran.
	Gaps int
}

type exportSeverityCount struct {
	// Code is the severity code, "" for a severity outside the known five.
	Code, Label string
	Count       int
}

var keyFactSeverities = []string{"critical", "high", "medium", "low", "info"}

func (v secView) KeyFacts() exportKeyFacts {
	l, r := v.L, v.R
	k := exportKeyFacts{
		Label:         l.Label("keyfacts.label"),
		FindingsLabel: l.Label("keyfacts.findings"),
		RefutedLabel:  l.Label("validation.refuted"),
		GapsLabel:     l.Label("section.gaps"),
		Gaps:          len(r.Gaps),
	}
	bySeverity := map[string]int{}
	other := 0
	for _, f := range r.Findings {
		if f.Validation == ValidationRefuted {
			k.Refuted++
			continue
		}
		k.Findings++
		if slices.Contains(keyFactSeverities, f.Severity) {
			bySeverity[f.Severity]++
		} else {
			other++
		}
	}
	for _, s := range keyFactSeverities {
		if n := bySeverity[s]; n > 0 {
			k.Severities = append(k.Severities, exportSeverityCount{s, lab(l, "severity", s), n})
		}
	}
	if other > 0 {
		k.Severities = append(k.Severities, exportSeverityCount{"", l.Label("keyfacts.severity_other"), other})
	}
	return k
}

// exportFindingIndex lists every finding, the most severe first. Refuted
// findings stay in the list with their validation, so its rows match the
// findings the sections hold.
type exportFindingIndex struct {
	Heading string
	Rows    []exportFindingRow
}

type exportFindingRow struct {
	Severity, SeverityLabel, Title string
	// Link is the finding's own anchor in this page, "" when this export
	// variant does not draw the finding with one (the summary groups long
	// lists).
	Link                           string
	Location, Producer, Validation string
}

func (v secView) FindingIndex() exportFindingIndex {
	l, r := v.L, v.R
	if len(r.Findings) == 0 {
		return exportFindingIndex{}
	}
	findings := slices.Clone(r.Findings)
	slices.SortStableFunc(findings, func(a, b Finding) int { return sevRank(b.Severity) - sevRank(a.Severity) })
	anchors := v.anchorSet()
	out := exportFindingIndex{}
	refuted := 0
	for _, f := range findings {
		if f.Validation == ValidationRefuted {
			refuted++
		}
		row := exportFindingRow{
			Severity:      f.Severity,
			SeverityLabel: lab(l, "severity", f.Severity),
			Title:         findingDisplayTitle(l, r, f),
			Validation:    lab(l, "validation", f.Validation),
		}
		if anchors[f.ID] {
			row.Link = f.ID
		}
		if len(f.Locations) > 0 {
			row.Location = f.Locations[0].Path + ":" + strconv.Itoa(f.Locations[0].StartLine)
		}
		if b := f.FingerprintBasis; b != nil {
			switch b.Producer {
			case "tool":
				row.Producer = l.Label("keyfacts.producer_tool")
			case "model":
				row.Producer = l.Label("keyfacts.producer_model")
			}
		}
		out.Rows = append(out.Rows, row)
	}
	out.Heading = tf(l, "keyfacts.index", len(findings)-refuted)
	if refuted > 0 {
		out.Heading += tf(l, "keyfacts.index_refuted", refuted)
	}
	return out
}

// guideParas splits the paragraphs of a section part into those that stay
// on the page and the reading guidance (what a section is and how to read
// it), which the page folds into one closed line at the place of the first
// one. Only the paragraphs of guideLabelKeys and of the measurement meanings
// are guidance; a stage line, a limit or a model note never is.
type guideParas struct {
	Before, Guide, After []string
}

var guideLabelKeys = []string{"static.lead", "metrics.lead", "secrets.lead"}

func isGuideParagraph(l Locale, text string) bool {
	for _, key := range guideLabelKeys {
		if l.Label(key) == text {
			return true
		}
	}
	for key, label := range l.Labels {
		if strings.HasPrefix(key, "measurement.meaning.") && label == text {
			return true
		}
	}
	return false
}

func splitGuide(l Locale, paras []string) guideParas {
	var out guideParas
	for _, p := range paras {
		switch {
		case isGuideParagraph(l, p):
			out.Guide = append(out.Guide, p)
		case out.Guide == nil:
			out.Before = append(out.Before, p)
		default:
			out.After = append(out.After, p)
		}
	}
	return out
}

// CoverageCount and CoverageFirst are the visible line of the folded
// coverage note: how many limits and the first of them.
func (a actionBlock) CoverageCount(l Locale) string {
	return tf(l, "actions.coverage_count", a.coverageNotes)
}
func (a actionBlock) CoverageFirst() string { return a.coverageFirst }
