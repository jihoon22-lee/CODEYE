package report

import (
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

type DocComparison struct {
	Statement             string                     `json:"statement"`
	AppliesTo             string                     `json:"applies_to"`
	Status                string                     `json:"status"`
	Reason                string                     `json:"reason"`
	DocumentEvidenceIDs   []string                   `json:"document_evidence_ids"`
	CodeEvidenceIDs       []string                   `json:"code_evidence_ids"`
	Followup              bool                       `json:"followup,omitempty"`
	AdditionalObservation *AdditionalCodeObservation `json:"additional_observation,omitempty"`
	RelatedWorkflow       *RelatedWorkflow           `json:"related_workflow,omitempty"`
}

type AdditionalCodeObservation struct {
	Reason          string   `json:"reason"`
	CodeEvidenceIDs []string `json:"code_evidence_ids"`
}

// RelatedWorkflow is context retained from the investigation request. Its
// citations do not count as a document verdict or a test execution.
type RelatedWorkflow struct {
	ReadEvidenceID   string `json:"read_evidence_id"`
	ChangeEvidenceID string `json:"change_evidence_id"`
	TestEvidenceID   string `json:"test_evidence_id"`
}

func (w RelatedWorkflow) evidenceIDs() [3]string {
	return [3]string{w.ReadEvidenceID, w.ChangeEvidenceID, w.TestEvidenceID}
}

func validAdditionalObservation(x record.ContractComparison, catalog map[string]record.Excerpt, overview []record.Excerpt) bool {
	// Use the definitive comparison's scope, citation and implementation
	// checks. The stored decision keeps its unknown status.
	check := x
	check.Status = "partial"
	if !check.ValidWithin(catalog, record.LegacyProseText) {
		return false
	}
	hasNewImplementation := false
	for _, id := range x.CodeEvidenceIDs {
		e := catalog[id]
		if e.Start < 1 || e.End < e.Start || e.End-e.Start >= 80 || record.SourceKind(e.Path) != e.Kind {
			return false
		}
		if !hasNewImplementation && e.Kind == "code" && freshObservationRange(e, overview) {
			check.CodeEvidenceIDs = []string{id}
			hasNewImplementation = check.ValidWithin(catalog, record.LegacyProseText)
		}
	}
	return hasNewImplementation
}

func freshObservationRange(e record.Excerpt, overview []record.Excerpt) bool {
	if slices.ContainsFunc([]string{".d.ts", ".d.mts", ".d.cts", ".pyi"}, func(ext string) bool {
		return strings.HasSuffix(strings.ToLower(e.Path), ext)
	}) {
		return false
	}
	for offset := 0; offset <= e.End-e.Start; offset++ {
		line := e.Start + offset
		if !slices.ContainsFunc(overview, func(old record.Excerpt) bool {
			return (old.Kind == "code" || old.Kind == "test") && old.Path == e.Path && old.SHA256 == e.SHA256 && old.Start <= line && line <= old.End
		}) {
			return true
		}
	}
	return false
}

const MaxReportedStrengths = 12

// omitted are the finding citations the excerpt bundle lists without a
// window, with the worker's reason (sourceexcerpt.OmittedVersion).
func attachExcerpts(r *Report, snippets, documents map[sourceexcerpt.Key][]sourceexcerpt.Excerpt, omitted map[sourceexcerpt.Key]string, legacy bool) {
	budget := 256 << 10
	overBudget := false
	get := func(path, sha string, start, end int, model, document bool) *sourceexcerpt.Excerpt {
		key := sourceexcerpt.Key{Path: path, SHA256: sha, Line: start}
		choice := preferredExcerpt(snippets[key], start, end, model, legacy)
		if model && document {
			for _, window := range documents[key] {
				x, ok := window.AtDocumentCitation(start, end)
				if ok && record.JSONLen(x.Text) > budget {
					// A stored window the budget cannot take: if nothing
					// else serves the citation, the budget is the cause.
					overBudget = true
				}
				if ok && record.JSONLen(x.Text) <= budget &&
					(choice == nil || choice.StartLine != start || x.EndLine > choice.EndLine) {
					choice = &x
				}
			}
		}
		if choice == nil {
			return nil
		}
		cost := record.JSONLen(choice.Text)
		if cost > budget {
			overBudget = true
			return nil
		}
		budget -= cost
		return choice
	}
	withheld := map[string]bool{}
	for _, d := range r.Secrets.Detections {
		if d.Path != nil {
			withheld[*d.Path] = true
		}
	}
	// The model findings take the excerpt budget first: their evidence is the
	// only place a reader sees the code a verdict rests on.
	order := make([]int, 0, len(r.Findings))
	for _, model := range []bool{true, false} {
		for i := range r.Findings {
			if usesModelExcerpts(r, r.Findings[i].ID) == model {
				order = append(order, i)
			}
		}
	}
	missing := false
	for _, i := range order {
		f := &r.Findings[i]
		model := usesModelExcerpts(r, f.ID)
		for j := range f.Evidence {
			e := &f.Evidence[j]
			if e.Location == nil {
				continue
			}
			overBudget = false
			if !withheld[e.Location.Path] {
				e.Excerpt = get(e.Location.Path, e.BlobSHA256, e.Location.StartLine, e.Location.EndLine, model, e.Kind == "document")
			}
			if e.Excerpt != nil || (e.Kind != "code" && e.Kind != "document") {
				continue
			}
			why := omitted[sourceexcerpt.Key{Path: e.Location.Path, SHA256: e.BlobSHA256, Line: e.Location.StartLine}]
			switch {
			case withheld[e.Location.Path]:
				e.ExcerptOmitted = ReasonExcerptSecretWithheld
			case overBudget:
				e.ExcerptOmitted = ReasonExcerptReportBudget
			case !sourceexcerpt.SafePath(e.Location.Path) || why == sourceexcerpt.OmitCredentialScreen:
				// The worker never reads a credential path.
				e.ExcerptOmitted = ReasonExcerptCredentialScreen
			case why == sourceexcerpt.OmitBundleLimit:
				e.ExcerptOmitted = ReasonExcerptBundleLimit
			default:
				e.ExcerptOmitted = ReasonExcerptNotStored
			}
			missing = missing || model
		}
	}
	if missing {
		r.Limitations = append(r.Limitations, LimReviewExcerptsMissing)
		slices.Sort(r.Limitations)
	}
	for _, ev := range [][]SectionEvidence{r.Documents.Evidence, r.Environment.Evidence, r.CodeReview.Evidence} {
		for i := range ev {
			e := &ev[i]
			if !withheld[e.Path] {
				e.Excerpt = get(e.Path, e.BlobSHA256, e.StartLine, e.EndLine, true, e.Kind == "document")
			}
		}
	}
	// Only excerpt windows already present in the validated evidence artifact
	// can appear here. Copies sharing an exact location reuse the first sample.
	used := map[sourceexcerpt.Key]bool{}
	metricWindow := func(l *ObservationLocation) *sourceexcerpt.Excerpt {
		if l == nil || withheld[l.Path] {
			return nil
		}
		key := sourceexcerpt.Key{Path: l.Path, SHA256: l.BlobSHA256, Line: l.StartLine}
		if used[key] {
			return nil
		}
		used[key] = true
		return get(l.Path, l.BlobSHA256, l.StartLine, l.EndLine, false, false)
	}
	for _, o := range r.Observations {
		for i := range o.Related {
			related := &o.Related[i]
			if l := related.Location; l != nil {
				if withheld[l.Path] {
					related.RawMessage = nil
					continue
				}
				related.Excerpt = get(l.Path, l.BlobSHA256, l.StartLine, l.EndLine, false, false)
			}
		}
		if o.Metric == nil || o.EvidenceState != EvidenceVerified {
			continue
		}
		o.Metric.Excerpt = metricWindow(o.Location)
		o.Metric.CounterpartExcerpt = metricWindow(o.Metric.Counterpart)
	}
}

func validReportCitation(e sourceexcerpt.Excerpt, start, end int, kind, builder string) bool {
	return e.ValidCitation(start, end) || kind == "document" && builderAtLeast(builder, DocumentExcerptSince) && e.ValidDocumentCitation(start, end)
}

func usesModelExcerpts(r *Report, id string) bool {
	return r.CodeReview != nil && slices.Contains(r.CodeReview.FindingIDs, id)
}

func preferredExcerpt(windows []sourceexcerpt.Excerpt, start, end int, model, legacy bool) *sourceexcerpt.Excerpt {
	if len(windows) == 0 {
		return nil
	}
	if legacy {
		return &windows[0]
	}
	var forward, context *sourceexcerpt.Excerpt
	for _, window := range windows {
		if model {
			if x, ok := window.AtCitation(start, end); ok && (forward == nil || x.EndLine > forward.EndLine) {
				forward = &x
			}
		}
		if window.ValidDiagnostic(start) && window.StartLine >= start-3 && window.EndLine-start <= 5 &&
			(context == nil || window.EndLine-window.StartLine > context.EndLine-context.StartLine ||
				window.EndLine-window.StartLine == context.EndLine-context.StartLine && window.StartLine < context.StartLine) {
			context = &window
		}
	}
	if forward != nil {
		return forward
	}
	return context
}
