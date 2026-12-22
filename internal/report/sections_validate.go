package report

import (
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/progress"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// requirementConstraintPattern is the declared requirement text the
// code-free export keeps: version-constraint characters only. Anything else
// is repository text and is withheld like a tool message.
var requirementConstraintPattern = regexp.MustCompile(`^[0-9A-Za-z.*^~<>=!, |+_-]{1,64}$`)

// keepConstraint reports a requirement constraint the code-free projection
// keeps: version-constraint text that the given secret patterns do not flag.
func keepConstraint(s string, sensitive func([]byte) bool) bool {
	return requirementConstraintPattern.MatchString(s) && !sensitive([]byte(s))
}

// sectionsExpected reports whether a revision of this builder version must
// carry the sections (and an earlier one must carry none).
func sectionsExpected(version string) bool {
	n, err := strconv.Atoi(version)
	return err == nil && n >= SectionsSince
}

func (r Report) hasSections() bool {
	return r.Overview != nil || r.Environment != nil || r.Documents != nil || r.StaticAnalysis != nil || r.Metrics != nil || r.Secrets != nil || r.CodeReview != nil || r.Gaps != nil
}

// goVersionText is a Go release as the go command prints it: 1.27, 1.27.5,
// 1.28rc1.
var goVersionText = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){1,2}(?:rc[0-9]+|beta[0-9]+)?$`)

var gapCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// validateSections enforces the section contract (docs/REPORT.md#분석-종류별-절): presence by
// builder version, the partition of observations (static analysis, metrics,
// secrets) and findings (static analysis, code review), counts that add up
// to the summary, resolvable evidence and the code-free rules for model text;
// at build time (x not nil) also an overview, an opening, metric groups and
// section counts equal to today's derivation.
func validateSections(r Report, x *rules) error {
	if err := validateDiagnosticTriage(r, x); err != nil {
		return err
	}
	if err := validateLedger(r, x); err != nil {
		return err
	}
	if err := validateLeadFollowups(r); err != nil {
		return err
	}
	if err := validateLeadRefinements(r, x); err != nil {
		return err
	}
	if err := validateExploration(r); err != nil {
		return err
	}
	if err := validateReviewOptions(r); err != nil {
		return err
	}
	if cr := r.CodeReview; cr != nil && cr.Subject != "" && (cr.Subject != record.SubjectNonShipped || !builderAtLeast(r.Builder.Version, ShippedFocusSince)) {
		return invalidf("code_review.subject %q in a revision of builder %s", cr.Subject, r.Builder.Version)
	}
	if cr := r.CodeReview; cr != nil && (cr.CandidatesNotShipped < 0 || (cr.CandidatesNotShipped > 0 && !builderAtLeast(r.Builder.Version, ShippedFocusSince))) {
		return invalidf("candidates_not_shipped in a revision of builder %s", r.Builder.Version)
	}
	if err := validateNotShipped(r, x); err != nil {
		return err
	}
	if cr := r.CodeReview; cr != nil && (cr.HypothesesNotShipped < 0 || (cr.HypothesesNotShipped > 0 && !builderAtLeast(r.Builder.Version, HypothesisNotShippedSince))) {
		return invalidf("hypotheses_not_shipped in a revision of builder %s", r.Builder.Version)
	}
	if err := validateHypothesisNotShipped(r, x); err != nil {
		return err
	}
	if cr := r.CodeReview; cr != nil && builderAtLeast(r.Builder.Version, HypothesisNotShippedSince) {
		if n := countHypothesesNotShipped(r.Findings, cr.FindingIDs); n != cr.HypothesesNotShipped {
			return invalidf("hypotheses_not_shipped %d does not match the %d hypotheses about diagnostics outside shipped code", cr.HypothesesNotShipped, n)
		}
	}
	if cr := r.CodeReview; cr != nil && builderAtLeast(r.Builder.Version, ShippedFocusSince) {
		n := 0
		for _, f := range r.Findings {
			if FindingNotShipped(f) && slices.Contains(cr.FindingIDs, f.ID) {
				n++
			}
		}
		if n != cr.CandidatesNotShipped {
			return invalidf("candidates_not_shipped %d does not match the %d findings that were not sent to verification", cr.CandidatesNotShipped, n)
		}
	}
	if !sectionsExpected(r.Builder.Version) {
		if r.hasSections() {
			return invalidf("sections in a revision of builder %s", r.Builder.Version)
		}
		return nil
	}
	if r.Overview == nil || r.Environment == nil || r.Documents == nil || r.StaticAnalysis == nil || r.Metrics == nil || r.Secrets == nil || r.CodeReview == nil {
		return invalidf("builder %s report without its sections", r.Builder.Version)
	}
	obs := map[string]Observation{}
	for _, o := range r.Observations {
		obs[o.ID] = o
	}
	findings := map[string]Finding{}
	for _, f := range r.Findings {
		findings[f.ID] = f
	}
	for _, st := range []SectionStage{r.Environment.Stage, r.Documents.Stage, r.StaticAnalysis.Stage, r.Metrics.Stage, r.Secrets.Stage, r.CodeReview.Stage} {
		if err := validStage(st); err != nil {
			return err
		}
	}

	if err := validateDocumentationGaps(r.Documents, r.Export.IncludeCode, x); err != nil {
		return err
	}

	// Observation partition.
	placed := map[string]string{}
	place := func(id, section string) error {
		if _, ok := obs[id]; !ok {
			return invalidf("%s references an unknown observation", section)
		}
		if prev, dup := placed[id]; dup {
			return invalidf("observation %s is in both %s and %s", id, prev, section)
		}
		placed[id] = section
		return nil
	}
	staticFindings := map[string]bool{}
	tasks := map[string]bool{}
	for _, t := range r.Tasks {
		tasks[t.Key] = true
	}
	for _, l := range r.StaticAnalysis.Languages {
		for _, t := range l.Tools {
			if !tasks[t.TaskKey] {
				return invalidf("static analysis tool row of an unknown task")
			}
			unresolved, suppressed, tallied := 0, 0, 0
			for _, id := range t.ObservationIDs {
				if err := place(id, SectionStaticAnalysis); err != nil {
					return err
				}
				o := obs[id]
				if o.TaskKey != t.TaskKey || o.Metric != nil {
					return invalidf("static analysis row %s lists an observation of another task or a metric", t.TaskKey)
				}
				if o.EvidenceState != EvidenceVerified {
					unresolved++
				}
				if o.Suppressed {
					suppressed++
				}
			}
			for _, x := range t.Rules {
				tallied += x.Count
			}
			metric, secret := 0, 0
			for _, o := range r.Observations {
				if o.TaskKey == t.TaskKey && o.Metric != nil {
					metric++
				}
			}
			for _, o := range r.Observations {
				if o.TaskKey == t.TaskKey && o.Metric == nil && !slices.Contains(t.ObservationIDs, o.ID) {
					secret++
				}
			}
			if unresolved != t.Unresolved || suppressed != t.Suppressed || tallied != len(t.ObservationIDs) || metric != t.MetricObservations || secret != t.SecretObservations {
				return invalidf("static analysis row %s counts differ from its observations", t.TaskKey)
			}
			for _, id := range t.FindingIDs {
				if _, ok := findings[id]; !ok || staticFindings[id] {
					return invalidf("static analysis row %s lists an unknown or repeated finding", t.TaskKey)
				}
				staticFindings[id] = true
			}
		}
	}
	metricTotal := 0
	for _, g := range r.Metrics.Metrics {
		// Every member is a metric observation of the group's name and
		// unit. At build time the group is also recomputed from them: the
		// sorted unique thresholds and the largest value.
		max, thresholds := 0, []int{}
		for _, id := range g.ObservationIDs {
			if err := place(id, SectionMetrics); err != nil {
				return err
			}
			m := obs[id].Metric
			if m == nil || m.Name != g.Name || m.Unit != g.Unit {
				return invalidf("metric group %s lists a different observation", g.Name)
			}
			if !slices.Contains(thresholds, m.Threshold) {
				thresholds = append(thresholds, m.Threshold)
			}
			if m.Value > max {
				max = m.Value
			}
			metricTotal++
		}
		slices.Sort(thresholds)
		if len(g.ObservationIDs) == 0 || x.built() && (max != g.MaxValue || !slices.Equal(thresholds, g.Thresholds)) {
			return invalidf("metric group %s does not follow its observations", g.Name)
		}
	}
	if metricTotal != r.Summary.MetricObservations {
		return invalidf("metrics section count differs from the summary")
	}
	for _, d := range r.Secrets.Detections {
		if err := place(d.ObservationID, SectionSecrets); err != nil {
			return err
		}
		o := obs[d.ObservationID]
		if o.Metric != nil || o.TaskKey != d.TaskKey || o.RuleID != d.RuleID || o.EvidenceState != d.EvidenceState || !slices.Contains(r.Secrets.TaskKeys, d.TaskKey) ||
			(o.Location == nil) != (d.Path == nil) || (o.Location != nil && (o.Location.Path != *d.Path || o.Location.StartLine != d.StartLine || o.Location.EndLine != d.EndLine)) {
			return invalidf("secret detection %s differs from its observation", d.ObservationID)
		}
		if d.FindingID != nil && (!staticFindings[*d.FindingID] || !slices.Contains(findings[*d.FindingID].ObservationIDs, d.ObservationID)) {
			return invalidf("secret detection %s names a finding that is not its tool finding", d.ObservationID)
		}
	}
	if len(placed) != len(r.Observations) {
		return invalidf("observations outside the static analysis, metrics and secrets sections")
	}

	// Finding partition.
	reviewFindings := map[string]bool{}
	for _, id := range r.CodeReview.FindingIDs {
		if _, ok := findings[id]; !ok || reviewFindings[id] || staticFindings[id] {
			return invalidf("code review lists an unknown finding or one of static analysis")
		}
		reviewFindings[id] = true
	}
	if len(staticFindings)+len(reviewFindings) != len(r.Findings) {
		return invalidf("findings outside the static analysis and code review sections")
	}
	if x.built() {
		a, b := x.summary(findingsOf(r, StaticFindingIDs(r)), r.Observations), x.summary(findingsOf(r, r.CodeReview.FindingIDs), r.Observations)
		s := r.Summary
		if a.TotalFindings+b.TotalFindings != s.TotalFindings || a.ActionableFindings+b.ActionableFindings != s.ActionableFindings || a.PendingCandidates+b.PendingCandidates != s.PendingCandidates ||
			a.RefutedFindings+b.RefutedFindings != s.RefutedFindings || a.HiddenFindings+b.HiddenFindings != s.HiddenFindings {
			return invalidf("section finding counts do not add up to the summary")
		}
	}
	for _, l := range r.CodeReview.Limits {
		for _, id := range l.ObservationIDs {
			if _, ok := obs[id]; !ok {
				return invalidf("interpretation limit cites an unknown observation")
			}
		}
	}

	if err := validateModelSections(r, x); err != nil {
		return err
	}
	for _, g := range r.Gaps {
		if _, ok := gapSectionOrder[g.Section]; !ok || !gapCode.MatchString(g.Code) || (g.Detail != nil && !codePattern.MatchString(*g.Detail)) {
			return invalidf("gap %s/%s is invalid", g.Section, g.Code)
		}
	}
	if err := validateGapToolchains(r); err != nil {
		return err
	}
	if x.built() {
		stored := *r.Overview
		stored.Opening = nil
		if want := x.overview(r); !reflect.DeepEqual(want, stored) {
			return invalidf("overview differs from the sections")
		}
		if builderAtLeast(r.Builder.Version, OpeningSince) && !reflect.DeepEqual(x.opening(r), r.Overview.Opening) {
			return invalidf("overview.opening differs from the opening rules")
		}
	}
	if err := validateOverviewShape(r, *r.Overview); err != nil {
		return err
	}
	return validateOpening(r)
}

// validateOverviewShape is what a stored overview must hold for the
// renderers, whatever rules derived it: section keys, count names and
// attention items as codes; one line per present section, in no other, with
// the state its stage stored; no negative count; and every count that only
// counts a stored list equal to that list's length (each has been a plain
// length since the sections began, builder 5). Attention points at a line of
// the overview with a positive count, once per code, and the attention items
// that count a list agree with it. Which counts and attention items a line
// carries, and every count that classifies findings, files or diagnostics,
// is the rule of the builder that wrote it (overviewOf, checked at build
// time): a missing count is not an error here.
func validateOverviewShape(r Report, o Overview) error {
	type line struct {
		stage *SectionStage
		lists map[string]int
	}
	present := map[string]line{SectionGaps: {lists: map[string]int{"gaps": len(r.Gaps)}}}
	if e := r.Environment; e != nil {
		present[SectionEnvironment] = line{&e.Stage, map[string]int{"requirements": len(e.Requirements), "notes": len(e.Notes), "dependencies": len(e.Dependencies)}}
	}
	if d := r.Documents; d != nil {
		read := 0
		for _, item := range d.Items {
			if item.Status == envdoc.DocSelected {
				read++
			}
		}
		present[SectionDocuments] = line{&d.Stage, map[string]int{"documents": len(d.Items), "read": read, "not_read": len(d.Items) - read,
			"contracts": len(d.Contracts), "conflicts": len(d.Conflicts), "questions": len(d.Questions), "instruction_notes": len(d.InstructionNotes)}}
	}
	if s := r.StaticAnalysis; s != nil {
		tools, observations := 0, 0
		for _, l := range s.Languages {
			for _, t := range l.Tools {
				tools++
				observations += len(t.ObservationIDs)
			}
		}
		present[SectionStaticAnalysis] = line{&s.Stage, map[string]int{"tools": tools, "observations": observations}}
	}
	if m := r.Metrics; m != nil {
		observations := 0
		for _, g := range m.Metrics {
			observations += len(g.ObservationIDs)
		}
		present[SectionMetrics] = line{&m.Stage, map[string]int{"tools": len(m.TaskKeys), "metrics": len(m.Metrics), "observations": observations}}
	}
	if s := r.Secrets; s != nil {
		detections, files := secretCounts(s)
		present[SectionSecrets] = line{&s.Stage, map[string]int{"tools": len(s.TaskKeys), "detections": detections, "files": files}}
	}
	if cr := r.CodeReview; cr != nil {
		present[SectionCodeReview] = line{&cr.Stage, map[string]int{"calls": cr.Calls}}
	}
	if s := r.RepositorySettings; settingsLine(s) {
		present[SectionRepositorySettings] = line{lists: map[string]int{"patterns": len(s.Exclude), "rules": len(s.DisableRules), "rejected": len(s.Rejected),
			"excluded_files": s.ExcludedFiles, "suppressed_observations": s.SuppressedObservations}}
	}
	seen := map[string]bool{}
	for _, s := range o.Sections {
		want, ok := present[s.Key]
		if !codePattern.MatchString(s.Key) || seen[s.Key] || !ok {
			return invalidf("overview section %q is not a section of the report or is listed twice", s.Key)
		}
		seen[s.Key] = true
		if (s.State == nil) != (want.stage == nil) || s.State != nil && *s.State != want.stage.State {
			return invalidf("overview section %s state differs from its stage", s.Key)
		}
		for k, n := range s.Counts {
			if !codePattern.MatchString(k) || n < 0 {
				return invalidf("overview section %s count is invalid", s.Key)
			}
			if length, ok := want.lists[k]; ok && n != length {
				return invalidf("overview section %s count %s does not count its list", s.Key, k)
			}
		}
	}
	listed := map[string]int{"secrets_detected": secretsToCheck(r), "analysis_gaps": len(r.Gaps),
		"document_conflicts": present[SectionDocuments].lists["conflicts"]}
	codes := map[[2]string]bool{}
	for _, a := range o.Attention {
		key := [2]string{a.Section, a.Code}
		if !codePattern.MatchString(a.Section) || !codePattern.MatchString(a.Code) || !seen[a.Section] || a.Count <= 0 || codes[key] {
			return invalidf("overview attention is invalid")
		}
		codes[key] = true
		if n, ok := listed[a.Code]; ok && a.Count != n {
			return invalidf("overview attention %s does not count its list", a.Code)
		}
	}
	return nil
}

func validStage(st SectionStage) error {
	if !domain.Stage(st.Stage).Valid() || st.Counts == nil || st.Reasons == nil || st.Succeeded > st.Tasks {
		return invalidf("section stage is invalid")
	}
	if st.State == StateNotRecorded {
		return nil
	}
	if !slices.Contains(progress.States, progress.State(st.State)) {
		return invalidf("section stage state %q is not a stage state", st.State)
	}
	return nil
}

// validateModelSections checks the model interpretation of the environment,
// documents and code review sections: a role that was not performed has no
// output, every cited excerpt resolves in the section and the code-free
// export holds no model text or repository requirement text.
func validateModelSections(r Report, x *rules) error {
	free := !r.Export.IncludeCode
	// Model statements come from accepted records, whose text already passed
	// record.ModelText; at build time a secret-like value is rejected here as
	// well.
	text := func(s string) bool { return s != "" && (!free || s == textOmitted) && !x.secret(s) }
	model := func(m ModelInterpretation, outputs int) error {
		if (m.State != ModelPerformed && m.State != ModelNotPerformed) || (m.Reason == nil) != (m.State == ModelPerformed) || (m.State != ModelPerformed && outputs != 0) {
			return invalidf("model interpretation of %s is inconsistent", m.TaskKey)
		}
		return nil
	}
	catalog := func(ev []SectionEvidence) (map[string]bool, error) {
		ids := map[string]bool{}
		for _, e := range ev {
			provenance := record.Excerpt{Path: e.Path, Kind: e.Kind, DirectivePath: e.DirectivePath, PackageReference: e.PackageReference}
			if ids[e.ID] || domain.ValidateEvidencePath(e.Path) != nil || !hex64.MatchString(e.BlobSHA256) || e.StartLine < 1 || e.EndLine < e.StartLine ||
				!slices.Contains([]string{"code", "test", "document", "manifest"}, e.Kind) {
				return nil, invalidf("section evidence %s is invalid", e.ID)
			}
			// Which files a directive or a package reference may name is a
			// rule of the builder (source kinds, package guide paths).
			if x.built() && (!x.directivePath(provenance) || !x.packageReference(provenance, free)) {
				return nil, invalidf("section evidence %s is invalid", e.ID)
			}
			if !e.PackageReference.IsZero() && e.ID != record.ExcerptID(r.Inputs.ManifestSHA256, e.Path, e.BlobSHA256, e.StartLine, e.EndLine) {
				return nil, invalidf("section package evidence is not bound to the document citation")
			}
			if e.Excerpt != nil && (free || !x.excerptPath(e.Path) || !x.citation(*e.Excerpt, e.StartLine, e.EndLine, e.Kind, r.Builder.Version) ||
				e.ID != record.ExcerptID(r.Inputs.ManifestSHA256, e.Path, e.BlobSHA256, e.StartLine, e.EndLine)) {
				return nil, invalidf("section excerpt is invalid")
			}
			ids[e.ID] = true
		}
		return ids, nil
	}
	cites := func(ids map[string]bool, lists ...[]string) error {
		for _, l := range lists {
			for _, id := range l {
				if !ids[id] {
					return invalidf("section statement cites evidence %s the section does not carry", id)
				}
			}
		}
		return nil
	}
	e := r.Environment
	if err := model(e.Model, len(e.Notes)); err != nil {
		return err
	}
	ids, err := catalog(e.Evidence)
	if err != nil {
		return err
	}
	for _, n := range e.Notes {
		if !text(n.AffectedChecks) || !text(n.StillCheckable) || !text(n.NeededObservation) {
			return invalidf("environment note text does not follow the export mode")
		}
		if err := cites(ids, n.EvidenceIDs); err != nil {
			return err
		}
	}
	for _, q := range e.Requirements {
		if (q.Constraint == nil && !free) || (q.Constraint != nil && free && (!requirementConstraintPattern.MatchString(*q.Constraint) || x.secret(*q.Constraint))) {
			return invalidf("requirement %s constraint does not follow the export mode", q.ID)
		}
	}
	d := r.Documents
	if err := model(d.Model, len(d.Contracts)+len(d.Conflicts)+len(d.Questions)+len(d.InstructionNotes)+len(d.Quality)+len(d.Comparisons)); err != nil {
		return err
	}
	if ids, err = catalog(d.Evidence); err != nil {
		return err
	}
	for _, x := range d.Contracts {
		if !text(x.Statement) {
			return invalidf("contract text does not follow the export mode")
		}
		if err := cites(ids, x.EvidenceIDs); err != nil {
			return err
		}
	}
	for _, x := range d.Conflicts {
		if !text(x.Summary) || !text(x.Impact) {
			return invalidf("conflict text does not follow the export mode")
		}
		if err := cites(ids, x.FirstEvidence, x.SecondEvidence); err != nil {
			return err
		}
	}
	for _, x := range d.Questions {
		if !text(x.Question) {
			return invalidf("question text does not follow the export mode")
		}
		if err := cites(ids, x.EvidenceIDs); err != nil {
			return err
		}
	}
	for _, x := range d.InstructionNotes {
		if !text(x.Note) {
			return invalidf("instruction note text does not follow the export mode")
		}
		if err := cites(ids, x.EvidenceIDs); err != nil {
			return err
		}
	}
	if _, err := catalog(r.CodeReview.Evidence); err != nil {
		return err
	}
	if err := validateInsights(r, x); err != nil {
		return err
	}
	for _, l := range r.CodeReview.Limits {
		if !text(l.Statement) {
			return invalidf("interpretation limit text does not follow the export mode")
		}
	}
	return nil
}

func validateDocumentationGaps(d *DocumentsSection, includeCode bool, x *rules) error {
	if len(d.DocumentationGaps) == 0 {
		return nil
	}
	if d.Discovery != DiscoveryAccepted || len(d.DocumentationGaps) > envdoc.MaxDocumentationGaps {
		return invalidf("documentation gaps without accepted discovery")
	}
	items := map[string]DocItem{}
	for _, item := range d.Items {
		items[item.Path] = item
	}
	for _, g := range d.DocumentationGaps {
		if g.Kind != envdoc.DocGapOption && g.Kind != envdoc.DocGapEnvironment ||
			includeCode && (!envdoc.ValidDocumentationSymbol(g.Kind, g.Symbol) || !envdoc.DocumentationDefaultShape(g.Default) || x.secret(g.Default)) ||
			!includeCode && (g.Symbol != "" || g.Default != "") || !envdoc.ValidPath(g.Scope) ||
			domain.ValidateEvidencePath(g.Source.Path) != nil || !envdoc.Under(g.Source.Path, g.Scope) ||
			g.Source.StartLine < 1 || g.Source.EndLine < g.Source.StartLine || g.Source.EndLine-g.Source.StartLine >= 25 ||
			len(g.Searched) == 0 || len(g.Searched) > envdoc.MaxGapDocuments {
			return invalidf("documentation gap provenance")
		}
		// Which documents are a user guide for the scope is a rule of the
		// builder; the search list naming read documents is the stored data.
		if x.built() {
			guideCount := 0
			for _, item := range d.Items {
				if !x.userGuide(envdoc.Doc{AppliesTo: item.AppliesTo, Class: item.Class}, g.Scope) {
					continue
				}
				if item.Status != envdoc.DocSelected || item.LineCount == nil {
					return invalidf("documentation gap has unread guidance")
				}
				guideCount++
			}
			if guideCount != len(g.Searched) {
				return invalidf("documentation gap has incomplete search")
			}
		}
		for i, s := range g.Searched {
			item := items[s.Path]
			if (i > 0 && g.Searched[i-1].Path >= s.Path) || item.Status != envdoc.DocSelected ||
				item.LineCount == nil || s.LineCount != *item.LineCount ||
				x.built() && !x.userGuide(envdoc.Doc{AppliesTo: item.AppliesTo, Class: item.Class}, g.Scope) {
				return invalidf("documentation gap search provenance")
			}
		}
	}
	return nil
}

// projectSections is the code-free projection of the sections: every model
// statement becomes the omission label (as finding prose does) and a
// requirement constraint that is not version-constraint text is withheld.
// Paths, lines, codes, counts and blob hashes stay, as in findings.
func projectSections(out *Report, r Report, sensitive func([]byte) bool) {
	if e := r.Environment; e != nil {
		c := *e
		c.Evidence = projectSectionEvidence(e.Evidence)
		c.Requirements = make([]EnvRequirement, len(e.Requirements))
		for i, q := range e.Requirements {
			if q.Constraint != nil && !keepConstraint(*q.Constraint, sensitive) {
				q.Constraint = nil
			}
			c.Requirements[i] = q
		}
		c.Notes = make([]EnvNote, len(e.Notes))
		for i, n := range e.Notes {
			n.RequirementIDs, n.EvidenceIDs = slices.Clone(n.RequirementIDs), slices.Clone(n.EvidenceIDs)
			n.AffectedChecks, n.StillCheckable, n.NeededObservation = textOmitted, textOmitted, textOmitted
			c.Notes[i] = n
		}
		out.Environment = &c
	}
	if d := r.Documents; d != nil {
		c := *d
		c.Evidence = projectSectionEvidence(d.Evidence)
		c.Quality = slices.Clone(d.Quality)
		for i := range c.Quality {
			c.Quality[i].Statement = textOmitted
		}
		c.Comparisons = slices.Clone(d.Comparisons)
		for i := range c.Comparisons {
			c.Comparisons[i].Statement = textOmitted
			c.Comparisons[i].Reason = textOmitted
			if original := d.Comparisons[i].AdditionalObservation; original != nil {
				c.Comparisons[i].AdditionalObservation = &AdditionalCodeObservation{Reason: textOmitted, CodeEvidenceIDs: slices.Clone(original.CodeEvidenceIDs)}
			}
			if original := d.Comparisons[i].RelatedWorkflow; original != nil {
				location := *original
				c.Comparisons[i].RelatedWorkflow = &location
			}
		}
		c.Contracts = make([]DocContract, len(d.Contracts))
		for i, x := range d.Contracts {
			x.Statement, x.EvidenceIDs = textOmitted, slices.Clone(x.EvidenceIDs)
			c.Contracts[i] = x
		}
		c.Conflicts = make([]DocConflict, len(d.Conflicts))
		for i, x := range d.Conflicts {
			x.Summary, x.Impact = textOmitted, textOmitted
			x.FirstEvidence, x.SecondEvidence = slices.Clone(x.FirstEvidence), slices.Clone(x.SecondEvidence)
			c.Conflicts[i] = x
		}
		c.Questions = make([]DocQuestion, len(d.Questions))
		for i, x := range d.Questions {
			x.Question, x.EvidenceIDs = textOmitted, slices.Clone(x.EvidenceIDs)
			c.Questions[i] = x
		}
		c.InstructionNotes = make([]DocInstructionNote, len(d.InstructionNotes))
		for i, x := range d.InstructionNotes {
			x.Note, x.EvidenceIDs = textOmitted, slices.Clone(x.EvidenceIDs)
			c.InstructionNotes[i] = x
		}
		c.DocumentationGaps = slices.Clone(c.DocumentationGaps)
		for i := range c.DocumentationGaps {
			c.DocumentationGaps[i].Symbol = ""
			c.DocumentationGaps[i].Default = ""
		}
		out.Documents = &c
	}
	if cr := r.CodeReview; cr != nil {
		c := *cr
		c.Evidence = projectSectionEvidence(cr.Evidence)
		c.Strengths = slices.Clone(cr.Strengths)
		for i := range c.Strengths {
			c.Strengths[i].Title = textOmitted
			c.Strengths[i].Benefit = textOmitted
		}
		c.Limits = make([]InterpretationLimit, len(cr.Limits))
		for i, l := range cr.Limits {
			l.Statement, l.ObservationIDs = textOmitted, slices.Clone(l.ObservationIDs)
			c.Limits[i] = l
		}
		if cr.Ledger != nil {
			// Module IDs, task keys, codes and counts: no repository text.
			l := *cr.Ledger
			l.Modules = make([]LedgerModule, len(cr.Ledger.Modules))
			for i, m := range cr.Ledger.Modules {
				m.Slices = slices.Clone(m.Slices)
				l.Modules[i] = m
			}
			c.Ledger = &l
		}
		c.DiagnosticTriage = projectTriage(cr.DiagnosticTriage)
		out.CodeReview = &c
	}
}

func projectSectionEvidence(src []SectionEvidence) []SectionEvidence {
	out := slices.Clone(src)
	for i := range out {
		out[i].Excerpt = nil
		p := &out[i].PackageReference
		p.Name, p.Callable, p.Export = "", "", ""
	}
	return out
}

// validateInsights checks the document quality, contract comparisons and
// strengths. On a stored revision: the comparisons pair with the contracts,
// at most one follow-up and one related workflow, every cited evidence
// resolves in its section and the text follows the export mode. At build
// time also the acceptance rules of the records (counts, scopes, citation
// kinds, prose policy).
func validateInsights(r Report, x *rules) error {
	docs := r.Documents
	code := r.CodeReview
	catalog := func(entries []SectionEvidence) map[string]record.Excerpt {
		out := make(map[string]record.Excerpt, len(entries))
		for _, e := range entries {
			out[e.ID] = record.Excerpt{ID: e.ID, Path: e.Path, Kind: e.Kind, DirectivePath: e.DirectivePath, PackageReference: e.PackageReference,
				Start: e.StartLine, End: e.EndLine, SHA256: e.BlobSHA256}
		}
		return out
	}
	limit := proseLimit(r.Builder.Version)
	text := func(s string) bool { return x.prose(s, limit) && (r.Export.IncludeCode || s == textOmitted) }
	if len(docs.Comparisons) > 0 && len(docs.Contracts) != len(docs.Comparisons) {
		return invalidf("review insight counts are invalid")
	}
	if x.built() && (len(docs.Quality) > record.MaxDocumentQuality || len(docs.Comparisons) > record.MaxContractComparisons ||
		len(code.Strengths) > MaxReportedStrengths) {
		return invalidf("review insight counts are invalid")
	}
	byDoc := catalog(docs.Evidence)
	byCode := catalog(code.Evidence)
	resolve := func(cat map[string]record.Excerpt, lists ...[]string) bool {
		for _, l := range lists {
			for _, id := range l {
				if _, ok := cat[id]; !ok {
					return false
				}
			}
		}
		return true
	}
	claimScope := func(ids []string, scope, statement string) bool {
		if !x.built() {
			return true
		}
		if !r.Export.IncludeCode {
			statement = ""
		}
		return x.claimCovers(ids, byDoc, scope, statement)
	}
	for _, d := range docs.Contracts {
		if !claimScope(d.EvidenceIDs, d.AppliesTo, d.Statement) {
			return invalidf("document evidence does not support contract scope")
		}
	}
	for _, q := range docs.Questions {
		if !claimScope(q.EvidenceIDs, q.AppliesTo, q.Question) {
			return invalidf("document evidence does not support question scope")
		}
	}
	for _, q := range docs.Quality {
		if !resolve(byDoc, q.EvidenceIDs) || x.built() && !x.qualityWithin(q, byDoc, limit) || !text(q.Statement) {
			return invalidf("document quality is invalid")
		}
	}
	followups, workflows := 0, 0
	for i, c := range docs.Comparisons {
		d := docs.Contracts[i]
		comparison := record.ContractComparison{ContractIndex: i + 1, AppliesTo: c.AppliesTo,
			Status: c.Status, Reason: c.Reason, DocumentEvidenceIDs: c.DocumentEvidenceIDs, CodeEvidenceIDs: c.CodeEvidenceIDs}
		if !resolve(byDoc, c.DocumentEvidenceIDs, c.CodeEvidenceIDs) || x.built() && !x.comparisonWithin(comparison, byDoc, limit) || !record.ScopeUnder(c.AppliesTo, d.AppliesTo) ||
			!slices.Equal(c.DocumentEvidenceIDs, d.EvidenceIDs) || c.Statement != d.Statement || !text(c.Reason) {
			return invalidf("document comparison is invalid")
		}
		if c.Followup || c.AdditionalObservation != nil {
			followups++
			if followups > 1 || !hasAcceptedContractReview(r) ||
				(c.Followup && (c.Status == "unknown" || c.AdditionalObservation != nil)) ||
				(c.AdditionalObservation != nil && c.Status != "unknown") {
				return invalidf("document comparison followup is invalid")
			}
		}
		if extra := c.AdditionalObservation; extra != nil {
			var original []record.Excerpt
			for _, id := range c.CodeEvidenceIDs {
				original = append(original, byDoc[id])
			}
			comparison.Reason, comparison.CodeEvidenceIDs = extra.Reason, extra.CodeEvidenceIDs
			if !text(extra.Reason) || !resolve(byDoc, extra.CodeEvidenceIDs) || x.built() && !x.additionalWithin(comparison, byDoc, original) {
				return invalidf("additional document observation is invalid")
			}
		}
		if workflow := c.RelatedWorkflow; workflow != nil {
			workflows++
			if workflows > 1 || !hasAcceptedWorkflowReading(r) || !validWorkflowCitations(*workflow, d.AppliesTo, byDoc, x) {
				return invalidf("related workflow evidence is invalid")
			}
		}
	}
	for _, s := range code.Strengths {
		if !resolve(byCode, s.EvidenceIDs) || x.built() && !x.strengthWithin(s, byCode, limit) || !text(s.Title) || !text(s.Benefit) {
			return invalidf("strength is invalid")
		}
	}
	return nil
}

// validWorkflowCitations checks the three citations of a related workflow:
// distinct and in the catalog; at build time also two code places and a test
// of Go source under the contract's scope.
func validWorkflowCitations(workflow RelatedWorkflow, scope string, catalog map[string]record.Excerpt, x *rules) bool {
	ids := workflow.evidenceIDs()
	if ids[0] == ids[1] || ids[0] == ids[2] || ids[1] == ids[2] {
		return false
	}
	for i, kind := range []string{"code", "code", "test"} {
		e, ok := catalog[ids[i]]
		if ids[i] == "" || !ok {
			return false
		}
		if x.built() && (e.Kind != kind || x.sourceKind(e.Path) != kind || !strings.HasSuffix(e.Path, ".go") || !record.ScopeUnder(e.Path, scope)) {
			return false
		}
	}
	return true
}

func hasAcceptedWorkflowReading(r Report) bool {
	version, _ := strconv.Atoi(r.Builder.Version)
	const taskKey = "review.investigate"
	decoders := []string{reviewRecordKey(record.SchemaVersionWorkflowReading).String(), reviewRecordKey(record.SchemaVersionCitedLines).String(), reviewRecordKey(record.SchemaVersionLeads).String()}
	return version >= WorkflowReadingSince && r.CodeReview != nil &&
		slices.ContainsFunc(r.Tasks, func(t Task) bool {
			return t.Key == taskKey && t.Status == string(domain.TaskSucceeded)
		}) &&
		slices.ContainsFunc(r.CodeReview.Roles, func(t AIReviewTask) bool {
			return t.Key == taskKey && t.Result == "accepted" && deref(t.TaskStatus) == string(domain.TaskSucceeded)
		}) &&
		slices.ContainsFunc(r.Artifacts, func(a Artifact) bool {
			return deref(a.TaskKey) == taskKey && slices.Contains(decoders, deref(a.Decoder))
		})
}

var investigateFindingID = regexp.MustCompile(`^review_(s[0-9]{3}_)?investigate_[0-9]+$`)

// validateNotShipped checks the marker of a candidate that was not sent to
// verification against the finding's own evidence: an investigation candidate
// of an instruction pack that sets candidates aside carries
// candidate_not_shipped exactly when every code or test place it cites is on
// a path that is certainly not shipped code (record.PathClass). A forged
// marker would hide a finding of shipped code from the action items; a
// missing one would list a test-only candidate as an ordinary finding. A
// stored revision keeps the marker it was built with: on read only an
// investigation candidate may carry it; whether its places are shipped code
// (the pack and path rules) is checked at build time.
func validateNotShipped(r Report, x *rules) error {
	if !builderAtLeast(r.Builder.Version, ShippedFocusSince) {
		return nil
	}
	pack := map[string]string{}
	for _, c := range r.Coverage.ReviewCalls {
		if _, ok := pack[c.TaskKey]; !ok {
			pack[c.TaskKey] = c.PackVersion
		}
	}
	for _, f := range r.Findings {
		marked := FindingNotShipped(f)
		if !investigateFindingID.MatchString(f.ID) {
			if marked {
				return invalidf("finding %s is marked as not sent to verification but is not an investigation candidate", f.ID)
			}
			continue
		}
		if !x.built() {
			continue
		}
		task := "review.investigate"
		if strings.HasPrefix(f.ID, "review_s") {
			task += "." + f.ID[len("review_"):len("review_")+4]
		}
		version, known := pack[task]
		if known && !x.packSetsAside(version) {
			if marked {
				return invalidf("finding %s is marked as not sent to verification by an instruction pack that verifies every candidate", f.ID)
			}
			continue
		}
		cited, shipped := false, false
		for _, e := range f.Evidence {
			if e.Kind != "code" || e.Location == nil {
				continue
			}
			cited = true
			shipped = shipped || x.pathClass(e.Location.Path) == ""
		}
		// A scope without shipped code sets nothing aside.
		if want := cited && !shipped && !(r.CodeReview != nil && r.CodeReview.Subject == record.SubjectNonShipped); want != marked && (known || marked) {
			return invalidf("finding %s: the candidate_not_shipped marker does not match the places it cites", f.ID)
		}
	}
	return nil
}

var interpretFindingID = regexp.MustCompile(`^review_interpret_[0-9]+$`)

// countHypothesesNotShipped counts the listed model hypotheses about
// diagnostics outside shipped code that are still open questions of the
// lists: the refuted ones stay in the refuted list and are not counted.
func countHypothesesNotShipped(findings []Finding, ids []string) int {
	n := 0
	for _, f := range findings {
		if FindingHypothesisNotShipped(f) && f.Validation != ValidationRefuted && slices.Contains(ids, f.ID) {
			n++
		}
	}
	return n
}

// validateHypothesisNotShipped checks the marker of a hypothesis about
// diagnostics outside shipped code against the finding's own observations and
// evidence: an interpretation hypothesis carries hypothesis_not_shipped
// exactly when every diagnostic it relates to is located on a path that is
// certainly not shipped code and so is every code or test excerpt it cites
// (the first claim's evidence, which is the hypothesis's own; the excerpts a
// verification adds are not), unless the scope holds no shipped code. A forged
// marker would hide a hypothesis about shipped code from the action items; a
// missing one would rank a test-only hypothesis among them. On read only the
// marker's place (an interpretation hypothesis) is checked; the path rule at
// build time.
func validateHypothesisNotShipped(r Report, x *rules) error {
	if !builderAtLeast(r.Builder.Version, HypothesisNotShippedSince) {
		// Not a marker before builder 25 (ValidateBuilt has taken the string
		// out of such a revision as model text).
		return nil
	}
	paths := map[string]string{}
	for _, o := range r.Observations {
		if o.Location != nil {
			paths[o.ID] = o.Location.Path
		}
	}
	subjectNonShipped := r.CodeReview != nil && r.CodeReview.Subject == record.SubjectNonShipped
	for _, f := range r.Findings {
		marked := FindingHypothesisNotShipped(f)
		if !interpretFindingID.MatchString(f.ID) {
			if marked {
				return invalidf("finding %s is marked as a hypothesis about diagnostics outside shipped code but is not a hypothesis", f.ID)
			}
			continue
		}
		if !x.built() {
			continue
		}
		c := record.Candidate{Origin: record.StageInterpret, ObservationIDs: f.ObservationIDs}
		if len(f.Claims) > 0 {
			c.Evidence = f.Claims[0].EvidenceIDs
		}
		catalog := map[string]record.Excerpt{}
		for _, e := range f.Evidence {
			if e.Kind == "code" && e.Location != nil {
				catalog[e.ID] = record.Excerpt{ID: e.ID, Path: e.Location.Path, Kind: "code"}
			}
		}
		want := !subjectNonShipped && x.hypothesisNotShipped(c, func(id string) (string, bool) {
			p, ok := paths[id]
			return p, ok
		}, catalog)
		if want != marked {
			return invalidf("finding %s: the hypothesis_not_shipped marker does not match the diagnostics and places it cites", f.ID)
		}
	}
	return nil
}

// validateGapToolchains checks the Go versions a gap carries: only from the
// builder that stores them, only on a toolchain_unavailable gap, and only
// real versions (A166).
func validateGapToolchains(r Report) error {
	for _, g := range r.Gaps {
		if t := g.Toolchain; t != nil {
			if !builderAtLeast(r.Builder.Version, ToolchainVersionsSince) || deref(g.Detail) != govet.ReasonToolchain || !goVersionText.MatchString(t.Required) || !goVersionText.MatchString(t.Node) {
				return invalidf("gap %s/%s carries toolchain versions it may not", g.Section, g.Code)
			}
		}
	}
	return nil
}
