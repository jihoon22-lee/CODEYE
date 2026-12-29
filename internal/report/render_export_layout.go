package report

import (
	"cmp"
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
	// Areas are the default list by area as the builder counted them
	// (summary.areas, builder 36 on); when set they take the place of the
	// finding and severity counts, and Reference is the folded "참고" line
	// with its reasons.
	Areas     []exportSeverityCount
	Reference *exportReference
	// Earlier are the numbers of an analysis that went on from another
	// (earlierFacts), under EarlierLabel.
	EarlierLabel string
	Earlier      []exportSeverityCount
}

// exportReference is the folded "참고" count and its reasons, read from
// summary.areas.
type exportReference struct {
	Label   string
	Count   int
	Reasons []exportSeverityCount
}

// storedReference is the "참고" line of stored area counts.
func storedReference(l Locale, a AreaCounts) *exportReference {
	out := &exportReference{Label: l.Label("area.reference"), Count: a.Reference}
	for _, code := range ReferenceReasons {
		if n := a.ByReason[code]; n > 0 {
			out.Reasons = append(out.Reasons, exportSeverityCount{Code: code, Label: lab(l, "reference", code), Count: n})
		}
	}
	return out
}

type exportSeverityCount struct {
	// Code is the severity code, "" for a severity outside the known five.
	Code, Label string
	Count       int
	// Absent is an area that did not run (the AI code review without a
	// review): it shows a dash, not a zero.
	Absent bool
}

// Text is the count as shown: a dash for an area that did not run.
func (c exportSeverityCount) Text() string {
	if c.Absent {
		return "—"
	}
	return strconv.Itoa(c.Count)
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
	if a := r.Analysis; a != nil {
		x := a.Results
		for _, item := range []string{ItemError, ItemVulnerability, "broken", ItemDocGap, ItemImprovement} {
			n := x.Implementation.Broken
			if p := x.Of(item); p != nil {
				n = p.Count
			}
			label := lab(l, "analysis.item", item)
			if r.hasReadingSummary() {
				if item == "broken" {
					label = l.Label("assessment.level.broken")
				} else if group := x.Of(item); group != nil {
					if checks := pendingVerdicts(v.findings, *group); checks > 0 {
						label = tf(l, "assessment.pending", label, checks)
					}
				}
			}
			k.Areas = append(k.Areas, exportSeverityCount{Code: item, Label: label, Count: n})
		}
		k.GapsLabel, k.Gaps = l.Label("analysis.item.not_done"), x.NotDone.Count
		k.EarlierLabel, k.Earlier = l.Label("analysis.earlier"), earlierFacts(l, a)
		if r.Summary.Areas != nil {
			k.Reference = storedReference(l, *r.Summary.Areas)
		}
		return k
	}
	if a := r.Summary.Areas; a != nil {
		for _, area := range Areas {
			k.Areas = append(k.Areas, exportSeverityCount{Code: area, Label: lab(l, "area", area), Count: a.Of(area), Absent: area == AreaCodeReview && !AIReviewRan(r)})
		}
		k.Reference = storedReference(l, *a)
		k.Gaps = a.Gaps
		return k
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
			k.Severities = append(k.Severities, exportSeverityCount{Code: s, Label: lab(l, "severity", s), Count: n})
		}
	}
	if other > 0 {
		k.Severities = append(k.Severities, exportSeverityCount{Label: l.Label("keyfacts.severity_other"), Count: other})
	}
	return k
}

// exportFindingIndex lists every finding, the most severe first and the
// problems folded in their item last. Refuted findings stay in the list with
// their validation, so its rows match the findings the sections hold.
type exportFindingIndex struct {
	Heading string
	Rows    []exportFindingRow
	// From builder 36 Rows are the default list; Reference folds the
	// reference findings by reason and Judged those a person's judgement
	// closed, so every finding stays one fold away.
	Reference     []exportReferenceGroup
	ReferenceHead string
	Judged        []exportFindingRow
	JudgedHead    string
	// Measures says where the structure and duplication measurements the
	// area counts also hold are (they are not findings), so the list and
	// the first screen add up.
	Measures string
}

type exportReferenceGroup struct {
	Code, Label string
	Rows        []exportFindingRow
}

type exportFindingRow struct {
	Severity, SeverityLabel, Title string
	// Link is the finding's own anchor in this page, "" when this export
	// variant does not draw the finding with one (the summary groups long
	// lists).
	Link                           string
	Location, Producer, Validation string
	// AI marks an AI item in a graded revision (Producer is then empty).
	AI string
	// Places are the other results this row stands for on a graded
	// default list: the same tool, rule and message at other places
	// (repeatKey). PlacesHead counts them all.
	Places     []exportFindingPlace
	PlacesHead string
}

type exportFindingPlace struct{ Location, Link string }

// repeatKey is what makes tool results on the default list one row: the
// same analyzer, rule and message of their first observation. An AI item,
// and a result whose message this export withholds (code-free), is always
// its own row.
func repeatKey(f Finding, ai map[string]bool, obs map[string]Observation) string {
	if ai[f.ID] || len(f.ObservationIDs) == 0 {
		return ""
	}
	o, ok := obs[f.ObservationIDs[0]]
	if !ok || o.RawMessage == nil || *o.RawMessage == "" {
		return ""
	}
	return o.Tool + "\x00" + o.RuleID + "\x00" + *o.RawMessage
}

// collapseRepeats folds the results of one repeatKey into the first row.
func collapseRepeats(l Locale, rows []exportFindingRow, keys []string) []exportFindingRow {
	out := []exportFindingRow{}
	first := map[string]int{}
	for i, row := range rows {
		k := keys[i]
		if j, ok := first[k]; ok && k != "" {
			out[j].Places = append(out[j].Places, exportFindingPlace{Location: row.Location, Link: row.Link})
			continue
		}
		if k != "" {
			first[k] = len(out)
		}
		out = append(out, row)
	}
	for i := range out {
		if n := len(out[i].Places); n > 0 {
			out[i].PlacesHead = tf(l, "keyfacts.index_places", n+1)
		}
	}
	return out
}

func (v secView) FindingIndex() exportFindingIndex {
	l, r := v.L, v.R
	if len(r.Findings) == 0 {
		return exportFindingIndex{}
	}
	findings := make([]*Finding, len(r.Findings))
	for i := range r.Findings {
		findings[i] = &r.Findings[i]
	}
	folded := r.Analysis.folded()
	slices.SortStableFunc(findings, func(a, b *Finding) int {
		return cmp.Or(cmp.Compare(count(folded[a.ID]), count(folded[b.ID])), sevRank(b.Severity)-sevRank(a.Severity))
	})
	anchors := v.anchorSet()
	ai := aiFindings(r)
	row := func(f *Finding) exportFindingRow {
		row := exportFindingRow{
			Severity:      f.Severity,
			SeverityLabel: lab(l, "severity", f.Severity),
			Title:         v.FindingTitle[f.ID],
			Validation:    lab(l, "validation", f.Validation),
		}
		if anchors[f.ID] {
			row.Link = f.ID
		}
		if len(f.Locations) > 0 {
			row.Location = f.Locations[0].Path + ":" + strconv.Itoa(f.Locations[0].StartLine)
		}
		if r.Summary.Areas != nil {
			// Graded revisions: the AI chip marks AI items only, and a
			// tool finding shows no validation (a tool result is not checked
			// by the AI review); a judged one shows its judgement.
			row.Validation = ""
			if ai[f.ID] {
				row.AI = l.Label("keyfacts.producer_model")
				if f.Problem != nil {
					row.AI = stageTitle(r, f.Problem.Stage)
				}
				row.Validation = findingState(l, *f)
			} else if len(f.ObservationIDs) > 0 {
				if j := v.observations[f.ObservationIDs[0]].Judgement; j != nil {
					row.Validation = judgementText(l, *j)
				}
			}
			if hiddenDisposition[f.Disposition] {
				row.Validation = lab(l, "disposition", f.Disposition)
			}
			return row
		}
		if b := f.FingerprintBasis; b != nil {
			switch b.Producer {
			case "tool":
				row.Producer = l.Label("keyfacts.producer_tool")
			case "model":
				row.Producer = l.Label("keyfacts.producer_model")
			}
		}
		return row
	}
	out := exportFindingIndex{}
	if a := r.Summary.Areas; a != nil {
		groups := map[string][]exportFindingRow{}
		var keys []string
		for _, f := range findings {
			switch {
			case hiddenDisposition[f.Disposition]:
				out.Judged = append(out.Judged, row(f))
			case f.Reference != "":
				groups[f.Reference] = append(groups[f.Reference], row(f))
			default:
				out.Rows = append(out.Rows, row(f))
				keys = append(keys, repeatKey(*f, ai, v.observations))
			}
		}
		results := len(out.Rows)
		out.Rows = collapseRepeats(l, out.Rows, keys)
		n := 0
		for _, code := range ReferenceReasons {
			if rows := groups[code]; len(rows) > 0 {
				out.Reference = append(out.Reference, exportReferenceGroup{code, tf(l, "keyfacts.reference_reason", lab(l, "reference", code), len(rows)), rows})
				n += len(rows)
			}
		}
		out.Heading = tf(l, "keyfacts.index_default", results)
		if len(out.Rows) < results {
			out.Heading = tf(l, "keyfacts.index_default_rows", results, len(out.Rows))
		}
		if n > 0 {
			out.ReferenceHead = tf(l, "keyfacts.index_reference", n)
		}
		if len(out.Judged) > 0 {
			out.JudgedHead = tf(l, "keyfacts.index_judged", len(out.Judged))
		}
		shown, folded := 0, 0
		for _, o := range r.Observations {
			switch {
			case o.Metric == nil || o.Suppressed:
			case o.Reference != "":
				folded++
			default:
				shown++
			}
		}
		if shown+folded > 0 {
			out.Measures = tf(l, "keyfacts.index_measures", shown, folded)
		}
		return out
	}
	refuted := 0
	for _, f := range findings {
		if f.Validation == ValidationRefuted {
			refuted++
		}
		out.Rows = append(out.Rows, row(f))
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

// GuideLabels indexes this export's translations once. A paragraph of
// any part may be a measurement meaning, in the selected locale.
func (v secView) GuideLabels() map[string]bool {
	guide := make(map[string]bool)
	for _, key := range guideLabelKeys {
		guide[v.L.Label(key)] = true
	}
	for key, label := range v.L.Labels {
		if strings.HasPrefix(key, "measurement.meaning.") {
			guide[label] = true
		}
	}
	return guide
}

func splitGuide(guide map[string]bool, paras []string) guideParas {
	out := guideParas{Before: paras}
	for i, p := range paras {
		if guide[p] {
			if len(out.Guide) == 0 {
				out.Before = paras[:i]
			}
			out.Guide = append(out.Guide, p)
		} else if len(out.Guide) > 0 {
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

// mdAreaLine is the first screen's default list by area, what became of the
// last analysis's problems and the reference count with its reasons, in the
// Markdown exports of a graded revision.
func mdAreaLine(p func(...string), k exportKeyFacts) {
	if k.Areas == nil {
		return
	}
	parts := make([]string, 0, len(k.Areas)+1)
	for _, a := range k.Areas {
		parts = append(parts, "**"+mdText(a.Label)+"** "+a.Text())
	}
	parts = append(parts, mdText(k.GapsLabel)+" "+strconv.Itoa(k.Gaps))
	p(strings.Join(parts, " · "))
	p()
	if k.Earlier != nil {
		parts = parts[:0]
		for _, x := range k.Earlier {
			parts = append(parts, mdText(x.Label)+" "+x.Text())
		}
		p("**", mdText(k.EarlierLabel), "** ", strings.Join(parts, " · "))
		p()
	}
	if ref := k.Reference; ref != nil {
		line := mdText(ref.Label) + " " + strconv.Itoa(ref.Count)
		if len(ref.Reasons) > 0 {
			reasons := make([]string, 0, len(ref.Reasons))
			for _, x := range ref.Reasons {
				reasons = append(reasons, mdText(x.Label)+" "+strconv.Itoa(x.Count))
			}
			line += " (" + strings.Join(reasons, " · ") + ")"
		}
		p(line)
		p()
	}
}
