package report

import (
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Folded AI review findings (docs/REPORT.md#같은-결함의-검토-결과-합치기,
// docs/DECISIONS.md A108): a published report of an earlier release may show
// one finding for a defect that several review scopes reported, with the
// others recorded on it.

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

// investigateTaskOf names the investigation task of a scope.
func investigateTaskOf(scope string) string {
	if scope == "" {
		return "review.investigate"
	}
	return "review.investigate." + scope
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
// code. At build time the statement must also pass today's text policy.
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
