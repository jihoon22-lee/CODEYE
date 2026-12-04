package report

import (
	"cmp"
	"slices"
	"strings"
)

// Folding duplicate AI review findings (docs/REPORT.md#같은-결함의-검토-결과-합치기,
// docs/DECISIONS.md A108).
//
// Each review scope (the whole-run investigation and every module slot
// review.investigate.sNNN) is verified by its own verify call, which sees only
// that scope's candidates. When a model reads source through tools, two
// scopes can read the same code and report the same defect, and both are
// verified. The builder folds such a pair into one finding. The identity is
// structural only, never the wording: two verified investigation findings
// of different scopes with the same category, validation and disposition
// whose own cited code lines overlap in at least FoldOverlapNumerator /
// FoldOverlapDenominator of their union.
const (
	FoldOverlapNumerator   = 2
	FoldOverlapDenominator = 5
)

// MergedFinding is an AI review finding folded into another one. ID is the
// finding ID it would have had and TaskKey the investigation task whose
// candidate it was. EvidenceIDs are every evidence it carried (its
// candidate's citations and its verdict's), all present in the finding's
// Evidence; CounterevidenceIDs are those its verdict cited against it. The
// fingerprint and its basis identify it for comparison and pull request
// comments; the code-free export leaves them out like the finding's own.
type MergedFinding struct {
	ID                 string            `json:"id"`
	TaskKey            string            `json:"task_key"`
	Severity           string            `json:"severity"`
	EvidenceIDs        []string          `json:"evidence_ids"`
	CounterevidenceIDs []string          `json:"counterevidence_ids"`
	Fingerprint        string            `json:"fingerprint,omitempty"`
	FingerprintBasis   *FingerprintBasis `json:"fingerprint_basis,omitempty"`
}

// foldScope returns the review scope of a finding that may take part in
// folding ("" for the whole-run investigation, "sNNN" for a slot) and
// whether it may: a verified (supported or inconclusive) investigation
// finding with a model identity, no linked tool observation and no lead
// refinement. Interpretations and triage findings are bound to diagnostics
// and their own tables; refuted and unreviewed findings carry no verdict
// that two scopes could share.
func foldScope(f Finding) (string, bool) {
	m := investigateFindingID.FindStringSubmatch(f.ID)
	if m == nil || len(f.ObservationIDs) != 0 || f.LeadRefinement != nil || f.FingerprintBasis == nil || f.FingerprintBasis.Producer != ProducerModel ||
		(f.Validation != ValidationSupported && f.Validation != ValidationInconclusive) {
		return "", false
	}
	return strings.TrimSuffix(m[1], "_"), true
}

// investigateTaskOf names the investigation task of a scope.
func investigateTaskOf(scope string) string {
	if scope == "" {
		return "review.investigate"
	}
	return "review.investigate." + scope
}

type lineSpan struct{ start, end int }

// citedLines are the code lines the finding's candidate cited, per path,
// as sorted disjoint spans. A review finding's first claim carries its
// candidate's citations (reviewFinding); the verdict's evidence is not part
// of the identity.
func citedLines(f Finding) map[string][]lineSpan {
	out := map[string][]lineSpan{}
	if len(f.Claims) == 0 {
		return out
	}
	byID := map[string]Evidence{}
	for _, e := range f.Evidence {
		byID[e.ID] = e
	}
	for _, id := range f.Claims[0].EvidenceIDs {
		e, ok := byID[id]
		if !ok || e.Kind != "code" || e.Location == nil || e.Location.StartLine < 1 || e.Location.EndLine < e.Location.StartLine {
			continue
		}
		out[e.Location.Path] = append(out[e.Location.Path], lineSpan{e.Location.StartLine, e.Location.EndLine})
	}
	for p, spans := range out {
		slices.SortFunc(spans, func(a, b lineSpan) int { return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.end, b.end)) })
		merged := []lineSpan{spans[0]}
		for _, s := range spans[1:] {
			last := &merged[len(merged)-1]
			if s.start <= last.end+1 {
				last.end = max(last.end, s.end)
				continue
			}
			merged = append(merged, s)
		}
		out[p] = merged
	}
	return out
}

func lineCount(m map[string][]lineSpan) int {
	n := 0
	for _, spans := range m {
		for _, s := range spans {
			n += s.end - s.start + 1
		}
	}
	return n
}

// sharedLines counts the lines both sets hold.
func sharedLines(a, b map[string][]lineSpan) int {
	n := 0
	for p, x := range a {
		y := b[p]
		i, j := 0, 0
		for i < len(x) && j < len(y) {
			lo, hi := max(x[i].start, y[j].start), min(x[i].end, y[j].end)
			if lo <= hi {
				n += hi - lo + 1
			}
			if x[i].end < y[j].end {
				i++
			} else {
				j++
			}
		}
	}
	return n
}

// sameDefect reports the structural identity of two foldable findings of
// different scopes.
func sameDefect(a, b Finding, la, lb map[string][]lineSpan) bool {
	if a.Category != b.Category || a.Validation != b.Validation || a.Disposition != b.Disposition || !equalVersion(a.DispositionVersion, b.DispositionVersion) {
		return false
	}
	shared := sharedLines(la, lb)
	union := lineCount(la) + lineCount(lb) - shared
	return shared > 0 && FoldOverlapDenominator*shared >= FoldOverlapNumerator*union
}

func equalVersion(a, b *int64) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// foldDuplicateFindings folds every foldable finding into the first earlier
// finding of another scope it matches (sameDefect), in the order of severity
// (highest first) and then finding ID, so the order the calls ran in never
// changes which finding stays or its ID. A finding that stays takes at most
// one finding of each other scope: two candidates of one call were told
// apart by the model and checked apart by the verifier. Folded findings
// leave the list and are recorded on the one that stays with their
// evidence; the stays' own fields (title, verdict, severity, fingerprint)
// are unchanged. Findings that already carry folded ones are matched the
// same way, so folding a built report again changes nothing.
func foldDuplicateFindings(findings []Finding) []Finding {
	type entry struct {
		index  int
		scope  string
		lines  map[string][]lineSpan
		scopes map[string]bool
	}
	var order []*entry
	for i, f := range findings {
		scope, ok := foldScope(f)
		if !ok {
			continue
		}
		e := &entry{index: i, scope: scope, lines: citedLines(f), scopes: map[string]bool{scope: true}}
		if len(e.lines) == 0 {
			continue
		}
		for _, m := range f.MergedFindings {
			e.scopes[strings.TrimPrefix(strings.TrimPrefix(m.TaskKey, "review.investigate"), ".")] = true
		}
		order = append(order, e)
	}
	slices.SortStableFunc(order, func(a, b *entry) int {
		fa, fb := findings[a.index], findings[b.index]
		return cmp.Or(cmp.Compare(severityRank[fa.Severity], severityRank[fb.Severity]), strings.Compare(fa.ID, fb.ID))
	})
	out := slices.Clone(findings)
	folded := map[int]bool{}
	var stays []*entry
	for _, e := range order {
		f := out[e.index]
		var into *entry
		for _, s := range stays {
			if !overlapScopes(s.scopes, e.scopes) && sameDefect(out[s.index], f, s.lines, e.lines) {
				into = s
				break
			}
		}
		if into == nil {
			stays = append(stays, e)
			continue
		}
		for k := range e.scopes {
			into.scopes[k] = true
		}
		out[into.index] = absorb(out[into.index], f)
		folded[e.index] = true
	}
	if len(folded) == 0 {
		return out
	}
	kept := make([]Finding, 0, len(out)-len(folded))
	for i, f := range out {
		if !folded[i] {
			kept = append(kept, f)
		}
	}
	return kept
}

func overlapScopes(a, b map[string]bool) bool {
	for k := range b {
		if a[k] {
			return true
		}
	}
	return false
}

// absorb records f on s: its evidence and locations join s's (each once)
// and f, with whatever was folded into it, becomes a merged finding.
func absorb(s, f Finding) Finding {
	s.Evidence = slices.Clone(s.Evidence)
	s.Locations = slices.Clone(s.Locations)
	have := map[string]bool{}
	for _, e := range s.Evidence {
		have[e.ID] = true
	}
	ids := make([]string, 0, len(f.Evidence))
	for _, e := range f.Evidence {
		ids = append(ids, e.ID)
		if have[e.ID] {
			continue
		}
		have[e.ID] = true
		s.Evidence = append(s.Evidence, e)
		if e.Location != nil && !slices.Contains(s.Locations, *e.Location) {
			s.Locations = append(s.Locations, *e.Location)
		}
	}
	scope, _ := foldScope(f)
	m := MergedFinding{ID: f.ID, TaskKey: investigateTaskOf(scope), Severity: f.Severity, EvidenceIDs: ids,
		CounterevidenceIDs: append([]string{}, f.CounterevidenceIDs...), Fingerprint: f.Fingerprint}
	if f.FingerprintBasis != nil {
		b := *f.FingerprintBasis
		m.FingerprintBasis = &b
	}
	// Evidence the folded verdict cited against its candidate stays
	// counterevidence on the finding that shows it.
	for _, id := range f.CounterevidenceIDs {
		if !slices.Contains(s.CounterevidenceIDs, id) {
			s.CounterevidenceIDs = append(slices.Clone(s.CounterevidenceIDs), id)
		}
	}
	// What was folded into f already is in f.Evidence, added above.
	s.MergedFindings = append(append(slices.Clone(s.MergedFindings), m), f.MergedFindings...)
	slices.SortFunc(s.MergedFindings, func(a, b MergedFinding) int { return strings.Compare(a.ID, b.ID) })
	return s
}

// validateMergedFindings checks the folded findings a finding records. On
// read the check is structural: a builder that folds, an investigation
// finding of another scope of a planned task, its evidence in the finding,
// each finding ID once in the report, an identity exactly when the export
// carries code. At build time the fold must also be complete under this
// release's rule: folding the built findings again changes nothing.
func validateMergedFindings(r Report, x *rules) error {
	ids := map[string]bool{}
	for _, f := range r.Findings {
		ids[f.ID] = true
	}
	tasks := map[string]bool{}
	for _, t := range r.Tasks {
		tasks[t.Key] = true
	}
	for _, f := range r.Findings {
		if f.MergedFindings == nil {
			continue
		}
		own := investigateFindingID.FindStringSubmatch(f.ID)
		if !builderAtLeast(r.Builder.Version, MergedSince) || own == nil || len(f.MergedFindings) == 0 ||
			(f.Validation != ValidationSupported && f.Validation != ValidationInconclusive) {
			return invalidf("finding %s: merged findings are invalid", f.ID)
		}
		evidence := map[string]bool{}
		for _, e := range f.Evidence {
			evidence[e.ID] = true
		}
		scopes := map[string]bool{own[1]: true}
		for i, m := range f.MergedFindings {
			mid := investigateFindingID.FindStringSubmatch(m.ID)
			if mid == nil || ids[m.ID] || (i > 0 && f.MergedFindings[i-1].ID >= m.ID) || scopes[mid[1]] ||
				m.TaskKey != investigateTaskOf(strings.TrimSuffix(mid[1], "_")) || !tasks[m.TaskKey] || !severities[m.Severity] ||
				len(m.EvidenceIDs) == 0 || m.CounterevidenceIDs == nil {
				return invalidf("finding %s: merged finding %s is invalid", f.ID, m.ID)
			}
			ids[m.ID], scopes[mid[1]] = true, true
			seen := map[string]bool{}
			for _, id := range m.EvidenceIDs {
				if seen[id] || !evidence[id] {
					return invalidf("finding %s: merged finding %s cites evidence the finding lacks", f.ID, m.ID)
				}
				seen[id] = true
			}
			counter := map[string]bool{}
			for _, id := range m.CounterevidenceIDs {
				if counter[id] || !seen[id] {
					return invalidf("finding %s: merged finding %s counterevidence is invalid", f.ID, m.ID)
				}
				counter[id] = true
			}
			identified := m.FingerprintBasis != nil && m.FingerprintBasis.Producer == ProducerModel && validBasis(Finding{Fingerprint: m.Fingerprint, FingerprintBasis: m.FingerprintBasis, Disposition: "open"})
			if r.Export.IncludeCode != identified || (!identified && m.Fingerprint != "") {
				return invalidf("finding %s: merged finding %s identity is invalid", f.ID, m.ID)
			}
		}
	}
	if x.built() && builderAtLeast(r.Builder.Version, MergedSince) && len(x.fold(r.Findings)) != len(r.Findings) {
		return invalidf("findings that state one defect are not folded")
	}
	return nil
}

// FingerprintOccurrences counts, per fingerprint, the findings of a report
// that carry it, each folded finding included: comparison, dispositions and
// pull request comments count occurrences of a fingerprint this way, so a
// fold does not make an ambiguous identity look unique.
func FingerprintOccurrences(findings []Finding) map[string]int {
	out := map[string]int{}
	for _, f := range findings {
		out[f.Fingerprint]++
		for _, m := range f.MergedFindings {
			if m.Fingerprint != "" {
				out[m.Fingerprint]++
			}
		}
	}
	return out
}

// mergedText says how many findings of which review tasks were folded into
// f, for the renderers.
func mergedText(l Locale, f Finding) string {
	tasks := make([]string, 0, len(f.MergedFindings))
	for _, m := range f.MergedFindings {
		if !slices.Contains(tasks, m.TaskKey) {
			tasks = append(tasks, m.TaskKey)
		}
	}
	return tf(l, "finding.merged_count", len(f.MergedFindings)) + " · " + strings.Join(tasks, ", ")
}

// mergedIDs lists the IDs of the findings folded into f.
func mergedIDs(f Finding) string {
	ids := make([]string, 0, len(f.MergedFindings))
	for _, m := range f.MergedFindings {
		ids = append(ids, m.ID)
	}
	return strings.Join(ids, ",")
}
