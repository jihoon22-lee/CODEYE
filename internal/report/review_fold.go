package report

import (
	"cmp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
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
// whose narrowed cited lines — the lines each candidate pointed at with a
// range of its own, not the platform's excerpt windows — overlap in at least
// FoldOverlapNumerator / FoldOverlapDenominator of their union. A candidate
// that cited only whole windows of more than one line never folds: a shared
// window says nothing about which of its lines a defect is on.
const (
	FoldOverlapNumerator   = 2
	FoldOverlapDenominator = 5
)

// MergedFinding is an AI review finding folded into another one. ID is the
// finding ID it would have had and TaskKey the investigation task whose
// candidate it was. Title, Condition and Impact are its own statement (model
// text, withheld in the code-free export); Evidence are the evidence items it
// carried (its candidate's citations and its verdict's) and
// CounterevidenceIDs those its verdict cited against it. None of it is part
// of the finding that shows it, whose fields stay what its own verify call
// established. The fingerprint and its basis identify it for comparison,
// dispositions, issues and pull request comments; the code-free export leaves
// them out like the finding's own.
type MergedFinding struct {
	ID                 string            `json:"id"`
	TaskKey            string            `json:"task_key"`
	Title              string            `json:"title"`
	Condition          string            `json:"condition"`
	Impact             string            `json:"impact"`
	Severity           string            `json:"severity"`
	Evidence           []MergedEvidence  `json:"evidence"`
	CounterevidenceIDs []string          `json:"counterevidence_ids"`
	Fingerprint        string            `json:"fingerprint,omitempty"`
	FingerprintBasis   *FingerprintBasis `json:"fingerprint_basis,omitempty"`
	// ChangeRelation is this folded finding's own relation to a pull
	// request's change, from its evidence places (builder ChangeScopeSince
	// on, pull-request reports only; Finding.ChangeRelation).
	ChangeRelation string `json:"change_relation,omitempty"`
}

// MergedEvidence is an evidence item of a folded finding: its ID, kind and
// snapshot location (no excerpt).
type MergedEvidence struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Location   *Location `json:"location,omitempty"`
	BlobSHA256 string    `json:"blob_sha256,omitempty"`
}

// foldScope returns the review scope of a finding that may take part in
// folding ("" for the whole-run investigation, "sNNN" for a slot) and
// whether it may: a verified (supported or inconclusive) investigation
// finding with a model identity, no linked tool observation and no lead
// refinement. Interpretations and triage findings are bound to diagnostics
// and their own tables; refuted and unreviewed findings carry no verdict
// that two scopes could share. A finding that cites lines a pull request
// removed does not take part (builder ChangeScopeSince): a merged entry's
// evidence needs a snapshot place, so its removed lines would be lost.
func foldScope(f Finding) (string, bool) {
	m := investigateFindingID.FindStringSubmatch(f.ID)
	if m == nil || len(f.ObservationIDs) != 0 || f.LeadRefinement != nil || f.FingerprintBasis == nil || f.FingerprintBasis.Producer != ProducerModel ||
		(f.Validation != ValidationSupported && f.Validation != ValidationInconclusive) || citesRemoved(f) {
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

// narrowedLines are the code lines a candidate pointed at with a line range
// of its own (record.OriginCited excerpts among its citations), per path, as
// sorted disjoint spans. Whole windows the platform sent (context, header,
// declaration, explored) are left out, except a window of one line, which
// names that line as a range would (record.Narrow keeps a range equal to the
// window as the window). The verdict's evidence is not part of the identity.
func narrowedLines(evidence []string, catalog map[string]record.Excerpt) map[string][]lineSpan {
	out := map[string][]lineSpan{}
	for _, id := range evidence {
		e, ok := catalog[id]
		if !ok || e.Kind != "code" || (e.Origin != record.OriginCited && e.End != e.Start) || e.Start < 1 || e.End < e.Start {
			continue
		}
		out[e.Path] = append(out[e.Path], lineSpan{e.Start, e.End})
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

// foldDuplicateFindings folds every foldable finding of r into the first
// earlier finding of another scope it matches (sameDefect over the narrowed
// lines Build recorded, r.narrowed), in the order of severity (highest
// first) and then finding ID, so the order the calls ran in never changes
// which finding stays or its ID. A finding that stays takes at most one
// finding of each other scope: two candidates of one call were told apart
// by the model and checked apart by the verifier. Folded findings leave the
// list and are recorded on the one that stays; its own fields are
// unchanged. Findings that already carry folded ones are matched the same
// way, so folding a built report again changes nothing. A report without
// the narrowed lines (a stored revision) folds nothing.
func foldDuplicateFindings(r Report) []Finding {
	findings := r.Findings
	type entry struct {
		index  int
		scope  string
		lines  map[string][]lineSpan
		scopes map[string]bool
	}
	var order []*entry
	for i, f := range findings {
		scope, ok := foldScope(f)
		lines := r.narrowed[f.ID]
		if !ok || len(lines) == 0 {
			continue
		}
		e := &entry{index: i, scope: scope, lines: lines, scopes: map[string]bool{scope: true}}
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

// absorb records f on s as a merged finding with its own statement,
// evidence and identity; s's own fields are not touched.
func absorb(s, f Finding) Finding {
	scope, _ := foldScope(f)
	m := MergedFinding{ID: f.ID, TaskKey: investigateTaskOf(scope), Title: f.Title, Impact: f.Impact, Severity: f.Severity,
		Evidence: make([]MergedEvidence, 0, len(f.Evidence)), CounterevidenceIDs: append([]string{}, f.CounterevidenceIDs...), Fingerprint: f.Fingerprint}
	if len(f.Conditions) > 0 {
		m.Condition = f.Conditions[0].Statement
	}
	for _, e := range f.Evidence {
		x := MergedEvidence{ID: e.ID, Kind: e.Kind, BlobSHA256: e.BlobSHA256}
		if e.Location != nil {
			l := *e.Location
			x.Location = &l
		}
		m.Evidence = append(m.Evidence, x)
	}
	if f.FingerprintBasis != nil {
		b := *f.FingerprintBasis
		m.FingerprintBasis = &b
	}
	s.MergedFindings = append(append(slices.Clone(s.MergedFindings), m), f.MergedFindings...)
	slices.SortFunc(s.MergedFindings, func(a, b MergedFinding) int { return strings.Compare(a.ID, b.ID) })
	return s
}

// MergedCount is the number of findings folded into others in a report.
func MergedCount(findings []Finding) int {
	n := 0
	for _, f := range findings {
		n += len(f.MergedFindings)
	}
	return n
}

// validateMergedFindings checks the folded findings a finding records. On
// read the check is structural: a builder that folds, a verified
// investigation finding, folded findings of other scopes of planned tasks in
// ID order and not listed as findings, their statement present (the omission
// text in a code-free export), their evidence located in the snapshot with
// counterevidence among it, an identity exactly when the export carries
// code. At build time the statement must also pass today's text policy and
// the fold must be complete under this release's rule: folding the built
// findings again changes nothing.
func validateMergedFindings(r Report, x *rules) error {
	ids := map[string]bool{}
	for _, f := range r.Findings {
		ids[f.ID] = true
	}
	tasks := map[string]bool{}
	for _, t := range r.Tasks {
		tasks[t.Key] = true
	}
	limit := proseLimit(r.Builder.Version)
	for _, f := range r.Findings {
		if f.MergedFindings == nil {
			continue
		}
		own := investigateFindingID.FindStringSubmatch(f.ID)
		if !builderAtLeast(r.Builder.Version, MergedSince) || own == nil || len(f.MergedFindings) == 0 ||
			(f.Validation != ValidationSupported && f.Validation != ValidationInconclusive) {
			return invalidf("finding %s: merged findings are invalid", f.ID)
		}
		scopes := map[string]bool{own[1]: true}
		for i, m := range f.MergedFindings {
			mid := investigateFindingID.FindStringSubmatch(m.ID)
			if mid == nil || ids[m.ID] || (i > 0 && f.MergedFindings[i-1].ID >= m.ID) || scopes[mid[1]] ||
				m.TaskKey != investigateTaskOf(strings.TrimSuffix(mid[1], "_")) || !tasks[m.TaskKey] || !severities[m.Severity] ||
				len(m.Evidence) == 0 || m.CounterevidenceIDs == nil {
				return invalidf("finding %s: merged finding %s is invalid", f.ID, m.ID)
			}
			for _, text := range []string{m.Title, m.Condition, m.Impact} {
				if (r.Export.IncludeCode && text == textOmitted) || (!r.Export.IncludeCode && !safeTemplates[text]) || !x.prose(text, limit) {
					return invalidf("finding %s: merged finding %s statement is invalid", f.ID, m.ID)
				}
			}
			ids[m.ID], scopes[mid[1]] = true, true
			seen := map[string]bool{}
			for _, e := range m.Evidence {
				if e.ID == "" || seen[e.ID] || (e.Kind != "code" && e.Kind != "document") || e.Location == nil || e.Location.SnapshotID != r.Inputs.SnapshotID ||
					e.Location.StartLine < 1 || e.Location.EndLine < e.Location.StartLine || domain.ValidateEvidencePath(e.Location.Path) != nil ||
					(e.Location.Symbol != "" && !r.Export.IncludeCode) || !hex64.MatchString(e.BlobSHA256) {
					return invalidf("finding %s: merged finding %s evidence is invalid", f.ID, m.ID)
				}
				seen[e.ID] = true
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
	if r.CodeReview != nil && (r.CodeReview.MergedFindings < 0 || (r.CodeReview.MergedFindings != 0 && !builderAtLeast(r.Builder.Version, MergedSince))) {
		return invalidf("code_review.merged_findings is invalid")
	}
	if x.built() && builderAtLeast(r.Builder.Version, MergedSince) && r.CodeReview != nil && r.CodeReview.MergedFindings != MergedCount(r.Findings) {
		return invalidf("code_review.merged_findings does not count the folded findings")
	}
	if x.built() && builderAtLeast(r.Builder.Version, MergedSince) && len(x.fold(r)) != len(r.Findings) {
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

// mergedText is the count shown after the label of a finding's folded
// findings.
func mergedText(l Locale, f Finding) string {
	return tf(l, "finding.merged_count", len(f.MergedFindings))
}

// mergedDetails are the lines of one folded finding in the disclosure under
// the finding that shows it: its statement, its evidence places and its
// investigation task. They are not the shown finding's evidence.
func mergedDetails(l Locale, m MergedFinding) []string {
	out := []string{l.Label("finding.merged_condition") + " · " + m.Condition, l.Label("finding.merged_impact") + " · " + m.Impact}
	var places []string
	for _, e := range m.Evidence {
		if e.Location == nil {
			continue
		}
		p := sourceRange(e.Location.Path, e.Location.StartLine, e.Location.EndLine)
		if slices.Contains(m.CounterevidenceIDs, e.ID) {
			p += " (" + l.Label("finding.merged_counter") + ")"
		}
		if !slices.Contains(places, p) {
			places = append(places, p)
		}
	}
	if len(places) > 0 {
		out = append(out, l.Label("finding.merged_locations")+" · "+strings.Join(places, ", "))
	}
	if m.ChangeRelation != "" {
		out = append(out, l.Label("finding.change_relation")+" · "+lab(l, "change_relation", m.ChangeRelation))
	}
	return append(out, l.Label("finding.merged_task")+" · "+m.TaskKey+" · "+lab(l, "severity", m.Severity))
}

// relationText is a finding's relation to the change, naming the folded
// finding whose place gave it when its own did not.
func relationText(l Locale, f Finding) string {
	out := lab(l, "change_relation", f.ChangeRelation)
	if f.ChangeRelationFrom != "" {
		out += " · " + tf(l, "finding.change_relation_from", f.ChangeRelationFrom)
	}
	return out
}

// mergedIDs lists the IDs of the findings folded into f.
func mergedIDs(f Finding) string {
	ids := make([]string, 0, len(f.MergedFindings))
	for _, m := range f.MergedFindings {
		ids = append(ids, m.ID)
	}
	return strings.Join(ids, ",")
}
