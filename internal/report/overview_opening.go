package report

import (
	"cmp"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
)

// The opening of the overview (docs/REPORT.md#조치-항목-우선-배치) as data:
// what to act on first and in which order, what the empty list means, what
// was not analysed, and what else to look at. openingOf is the one function
// that decides it. From builder OpeningSince the builder stores its result in
// overview.opening; the Markdown, HTML and web renderers read that stored
// model, so the three outputs show the same items in the same order with the
// same counts and wording codes. For a revision of an earlier builder the Go
// renderers call earlierOpening on the stored data (the same choices they
// made before the model was stored) and the web keeps its earlier derivation.
//
// The model holds finding IDs, comparison indexes, codes and counts only. No
// sentence is stored: every renderer words a code from its own message table.

// Lead codes: what the action list means.
const (
	// OpeningLeadActions: there are action cards (supported or reproduced
	// findings on primary paths).
	OpeningLeadActions = "actions"
	// OpeningLeadNoneFound: an accepted review found nothing to act on.
	OpeningLeadNoneFound = "none_found"
	// OpeningLeadNoReviewEvidence: the review was assessed but no accepted
	// code review result exists.
	OpeningLeadNoReviewEvidence = "no_review_evidence"
	// OpeningLeadNotAssessed: no AI review result could decide the list, or
	// the run failed or was cancelled.
	OpeningLeadNotAssessed = "not_assessed"
)

// Note codes: the sentences under the lead, in this order of decision. The
// model_<status> codes of the AI review state also appear in the coverage
// line.
const (
	OpeningActionsPartial    = "actions_partial"
	OpeningModelNotRequested = "model_not_requested"
	OpeningModelNotPerformed = "model_not_performed"
	OpeningModelPartial      = "model_partial"
	// OpeningReviewReason carries the recorded reason code of the missing
	// review (Reason).
	OpeningReviewReason = "review_reason"
	// OpeningReviewScope carries how many primary and secondary files the
	// model was sent (Scope).
	OpeningReviewScope      = "review_scope"
	OpeningNonePartial      = "none_partial"
	OpeningNoneNotAProof    = "none_not_a_proof"
	OpeningNotAssessed      = "not_assessed"
	OpeningOthersCandidates = "others_candidates"
	OpeningOthersSecondary  = "others_secondary"
	OpeningOthersMismatch   = "others_mismatch"
	OpeningNoticesOnly      = "notices_only"
	// OpeningActionsInfo counts the supported or reproduced findings of
	// severity info the items to check first leave to the list below
	// (builder ResultGradeSince on).
	OpeningActionsInfo = "actions_info"
)

var openingLeads = map[string]bool{OpeningLeadActions: true, OpeningLeadNoneFound: true, OpeningLeadNoReviewEvidence: true, OpeningLeadNotAssessed: true}

var openingNotes = map[string]bool{
	OpeningActionsPartial: true, OpeningModelNotRequested: true, OpeningModelNotPerformed: true, OpeningModelPartial: true,
	OpeningReviewReason: true, OpeningReviewScope: true, OpeningNonePartial: true, OpeningNoneNotAProof: true, OpeningNotAssessed: true,
	OpeningOthersCandidates: true, OpeningOthersSecondary: true, OpeningOthersMismatch: true, OpeningNoticesOnly: true,
	OpeningActionsInfo: true,
}

// OpeningFirstMax is how many results the items to check first hold from
// builder ResultGradeSince: about one screen.
const OpeningFirstMax = 10

// modelCoverage are the coverage notes that only say the AI review did not
// run or ran in part; from builder ResultGradeSince the AI tile and section
// say it instead.
var modelCoverage = map[string]bool{OpeningModelNotRequested: true, OpeningModelNotPerformed: true, OpeningModelPartial: true, "model_review_not_performed": true}

// checkFirst are the items to check first of a graded revision: the results
// of the default list (tool findings, and AI items the review supported or
// reproduced) without severity info, most severe first and, within a
// severity, AI items the review confirmed before tool results; one tool
// result per analyzer and rule, so one noisy rule cannot fill the list (the
// analyzer and rule survive the code-free projection, the message does not);
// at most OpeningFirstMax. Structure and duplication measurements are not
// findings and stay in their section, and a problem folded in its item is not
// one to check first.
func checkFirst(r Report) []Finding {
	ai := aiFindings(r)
	folded := r.Analysis.folded()
	obs := make(map[string]Observation, len(r.Observations))
	for _, o := range r.Observations {
		obs[o.ID] = o
	}
	// A tool result behind a confirmed problem of the stages is that problem,
	// and one behind a folded problem is folded with it: but for a secrets
	// result, which no judgement of a model folds.
	problems := stageProblems(r)
	stands := func(f Finding) bool {
		return slices.ContainsFunc(f.ObservationIDs, func(id string) bool {
			o := obs[id]
			if o.Judgement == nil {
				return false
			}
			p := problems[o.Judgement.FindingID]
			if folded[p.ID] {
				return !obsdoc.IsSecretTask(o.TaskKey)
			}
			return !improvement(p) && slices.Contains([]string{ValidationSupported, ValidationReproduced}, p.Validation)
		})
	}
	// Only the analysis chooses the stage problems to read first. Tool
	// results are independent, including any the model may not set aside.
	shared := r.SharedPriorities()
	rank := map[string]int{}
	if shared {
		for i, id := range r.Summary.Priorities {
			rank[id] = i + 1
		}
	}
	var list []Finding
	for _, f := range r.Findings {
		if shared && f.Problem != nil {
			if rank[f.ID] != 0 {
				list = append(list, f)
			}
			continue
		}
		if stands(f) || folded[f.ID] {
			continue
		}
		if hiddenDisposition[f.Disposition] || f.Reference != "" || f.Severity == "info" || improvement(f) ||
			ai[f.ID] && f.Validation != ValidationSupported && f.Validation != ValidationReproduced {
			continue
		}
		list = append(list, f)
	}
	slices.SortStableFunc(list, func(a, b Finding) int {
		if shared && (rank[a.ID] != 0 || rank[b.ID] != 0) {
			return cmp.Compare(cmp.Or(rank[a.ID], OpeningFirstMax+1), cmp.Or(rank[b.ID], OpeningFirstMax+1))
		}
		return cmp.Or(cmp.Compare(sevRank(b.Severity), sevRank(a.Severity)), cmp.Compare(ValidationClass(a), ValidationClass(b)))
	})
	seen := map[string]bool{}
	out := []Finding{}
	for _, f := range list {
		if o, ok := obs[firstObservation(f)]; ok && !ai[f.ID] {
			k := o.Tool + "\x00" + o.RuleID
			if seen[k] {
				continue
			}
			seen[k] = true
		}
		if out = append(out, f); len(out) == OpeningFirstMax {
			break
		}
	}
	return out
}

func firstObservation(f Finding) string {
	if len(f.ObservationIDs) == 0 {
		return ""
	}
	return f.ObservationIDs[0]
}

// defaultListInfo counts the default-list results of severity info the
// items to check first leave to the list below.
func defaultListInfo(r Report) int {
	ai := aiFindings(r)
	n := 0
	for _, f := range r.Findings {
		if !hiddenDisposition[f.Disposition] && f.Reference == "" && f.Severity == "info" && !improvement(f) &&
			(!ai[f.ID] || f.Validation == ValidationSupported || f.Validation == ValidationReproduced) {
			n++
		}
	}
	return n
}

// modelNote is the note code of an AI review status that is not performed;
// "" for performed or an unknown status.
func modelNote(status string) string {
	switch status {
	case AIReviewNotRequested:
		return OpeningModelNotRequested
	case AIReviewNotPerformed:
		return OpeningModelNotPerformed
	case AIReviewPartial:
		return OpeningModelPartial
	}
	return ""
}

// coverageAttention are the overview's attention codes that say something
// was not analysed. They go to the coverage line, not to the notices.
var coverageAttention = map[string]bool{
	"required_tools_not_succeeded": true, "analysis_gaps": true, "review_scope_not_sent": true,
	"review_primary_not_sent": true, "model_review_not_performed": true,
	// The repository settings file took files or diagnostics out, or a
	// pull request's base file could not be read (builder 34).
	"repository_settings_excluded_files": true, "repository_settings_suppressed_observations": true, "repository_settings_unavailable": true,
}

// noticeAttention are findings of other sections the opening points at.
var noticeAttention = map[string]bool{"secrets_detected": true, "environment_mismatch": true, "document_conflicts": true, "repository_settings_changed": true}

// actionableFindings splits the findings with a supported or reproduced
// validation and no hiding disposition into those on primary paths and those
// on secondary paths, most severe first. A model sibling of a tool finding
// counts once. The overview's code count is the length of the first list.
// From builder ResultGradeSince the secondary ones are those in test or
// example code (findingTestCode).
func actionableFindings(r Report, outside func(Finding) bool) (primary, secondary []Finding) {
	var actionable []Finding
	for _, finding := range r.Findings {
		if hiddenDisposition[finding.Disposition] || improvement(finding) || finding.Validation != ValidationSupported && finding.Validation != ValidationReproduced {
			continue
		}
		actionable = append(actionable, finding)
	}
	duplicates := duplicateReadingFindings(actionable, r.Observations)
	for _, finding := range actionable {
		switch {
		case duplicates[finding.ID]:
		case outside(finding):
			secondary = append(secondary, finding)
		default:
			primary = append(primary, finding)
		}
	}
	order := func(a, b Finding) int {
		if c := cmp.Compare(sevRank(b.Severity), sevRank(a.Severity)); c != 0 {
			return c
		}
		return cmp.Compare(reproducedRank(b), reproducedRank(a))
	}
	slices.SortStableFunc(primary, order)
	slices.SortStableFunc(secondary, order)
	return primary, secondary
}

func reproducedRank(f Finding) int {
	if f.Validation == ValidationReproduced {
		return 1
	}
	return 0
}

// pendingCandidates are the model candidates that still need checking, split
// into those on primary paths and those on secondary paths (examples and
// tests), each most severe first.
func pendingCandidates(r Report, outside func(Finding) bool) (primary, secondary []Finding) {
	if r.CodeReview == nil {
		return nil, nil
	}
	reviewed := aiFindings(r)
	var pending []Finding
	for _, f := range r.Findings {
		if !reviewed[f.ID] || hiddenDisposition[f.Disposition] || improvement(f) ||
			f.Validation != ValidationInconclusive && f.Validation != ValidationUnreviewed {
			continue
		}
		pending = append(pending, f)
	}
	duplicates := duplicateReadingFindings(pending, r.Observations)
	for _, f := range pending {
		switch {
		case duplicates[f.ID]:
		case outside(f):
			secondary = append(secondary, f)
		default:
			primary = append(primary, f)
		}
	}
	order := func(a, b Finding) int { return cmp.Compare(sevRank(b.Severity), sevRank(a.Severity)) }
	slices.SortStableFunc(primary, order)
	slices.SortStableFunc(secondary, order)
	return primary, secondary
}

// mismatchIndexes are the document comparisons that did not match, as
// indexes into documents.comparisons: mismatches first, then partial ones.
func mismatchIndexes(r Report) []int {
	out := []int{}
	if r.Documents == nil {
		return out
	}
	for _, status := range []string{"mismatch", "partial"} {
		for i, c := range r.Documents.Comparisons {
			if c.Status == status {
				out = append(out, i)
			}
		}
	}
	return out
}

// reviewScopeOf counts the code and test files of the primary and secondary
// paths the model was sent; nil when the ledger lists no module.
func reviewScopeOf(c *CodeReviewSection) *OpeningScope {
	if c == nil || c.Ledger == nil || len(c.Ledger.Modules) == 0 {
		return nil
	}
	var s OpeningScope
	for _, m := range c.Ledger.Modules {
		sec := m.FilesSecondary
		secSent := m.FilesSecondarySent
		if m.Class == "" && secondaryDir(moduleDir(m.ModuleID)) {
			sec, secSent = m.FilesEligible, m.FilesSentToModel
		}
		s.Primary += m.FilesEligible - sec
		s.PrimarySent += m.FilesSentToModel - secSent
		s.Secondary += sec
		s.SecondarySent += secSent
	}
	return &s
}

// storedReviewReason is the recorded reason of an AI review that decided
// nothing, chosen from the structured record only: the first required task
// reason, else the review's own reason; "" when neither is recorded. It does
// not ask which codes have a label, so the stored choice does not depend on
// the label catalog of the release that built the report; a renderer without
// a label for the code shows the code itself.
func storedReviewReason(review AIReview) string {
	for _, task := range review.RequiredTasks {
		if task.Reason != nil && *task.Reason != "" {
			return *task.Reason
		}
	}
	if review.Reason != nil {
		return *review.Reason
	}
	return ""
}

// wordedReviewReason is the choice the renderers made before the opening was
// stored: the first required task reason the code catalog words, else the
// review's own reason when it is worded. Only revisions of an earlier builder
// use it, so they render as they did.
func wordedReviewReason(review AIReview) string {
	known := func(c string) bool {
		_, ok := Korean.CodeLabel(c)
		return ok
	}
	for _, task := range review.RequiredTasks {
		if task.Reason != nil && known(*task.Reason) {
			return *task.Reason
		}
	}
	if review.Reason != nil && known(*review.Reason) {
		return *review.Reason
	}
	return ""
}

func ids(findings []Finding) []string {
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, f.ID)
	}
	return out
}

func countNote(code string, n int) OpeningNote { return OpeningNote{Code: code, Count: &n} }

// openingOf decides the opening the builder stores, from the report's data.
// It is pure and does not depend on the export projection's text or on the
// label catalog: it reads validations, dispositions, paths, evidence
// locations, the review state, the overview's attention and the summary's
// priorities. Only the builder (and tests) call it; reading a stored report
// checks the stored model's structure and never recomputes it, so a later
// release that changes these rules still opens every stored revision.
// The rule that sends a finding to the secondary list is test or example
// code by record.ResultPathClass from builder ResultGradeSince, the earlier
// path rule before it.
func openingOf(r Report) *OverviewOpening {
	outside := findingSecondary
	if builderAtLeast(r.Builder.Version, ResultGradeSince) {
		outside = findingTestCode
	}
	return decideOpening(r, storedReviewReason, outside)
}

// earlierOpening is the opening of a revision of an earlier builder, decided
// at render time the way the renderers decided it before it was stored.
func earlierOpening(r Report) *OverviewOpening {
	return decideOpening(r, wordedReviewReason, findingSecondary)
}

func decideOpening(r Report, reviewReason func(AIReview) string, outside func(Finding) bool) *OverviewOpening {
	o := &OverviewOpening{Notes: []OpeningNote{}, Actions: []string{}, Notices: []Attention{}, Mismatches: mismatchIndexes(r),
		Candidates: []string{}, Secondary: []string{}, Coverage: []OpeningNote{}, RemainingAttention: []Attention{}, RemainingPriorities: []string{}}
	ai := r.Coverage.AIReview
	assessed := (ai.Status == AIReviewPerformed || ai.Status == AIReviewPartial) && r.Status != StatusFailed && r.Status != StatusCancelled

	primary, secondaryActions := actionableFindings(r, outside)
	// From builder ResultGradeSince a finding of severity info is no item to
	// check first: it stays in the list below and a note counts it.
	infoActions := 0
	if builderAtLeast(r.Builder.Version, ResultGradeSince) {
		primary = slices.DeleteFunc(primary, func(f Finding) bool {
			if f.Severity == "info" {
				infoActions++
				return true
			}
			return false
		})
	}
	pending, secondaryPending := pendingCandidates(r, outside)
	secondary := append(slices.Clone(secondaryActions), secondaryPending...)
	// Confirmed findings before unconfirmed ones, most severe first within.
	slices.SortStableFunc(secondary, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(ValidationClass(a), ValidationClass(b)), cmp.Compare(sevRank(b.Severity), sevRank(a.Severity)))
	})
	o.Actions, o.Candidates, o.Secondary = ids(primary), ids(pending), ids(secondary)

	switch {
	case len(primary) > 0:
		o.Lead = OpeningLeadActions
		if ai.Status == AIReviewPartial {
			o.Notes = append(o.Notes, OpeningNote{Code: OpeningActionsPartial})
		}
		if infoActions > 0 {
			o.Notes = append(o.Notes, countNote(OpeningActionsInfo, infoActions))
		}
	case !assessed:
		o.Lead = OpeningLeadNotAssessed
		if note := modelNote(ai.Status); note != "" {
			o.Notes = append(o.Notes, OpeningNote{Code: note})
		}
		if reason := reviewReason(ai); reason != "" && ai.Status != AIReviewNotRequested {
			o.Notes = append(o.Notes, OpeningNote{Code: OpeningReviewReason, Reason: reason})
		}
	case r.CodeReview != nil && hasCodeReviewEvidence(r.CodeReview):
		// A review that accepted results and found nothing to act on, with
		// what was reviewed.
		o.Lead = OpeningLeadNoneFound
		if scope := reviewScopeOf(r.CodeReview); scope != nil {
			o.Notes = append(o.Notes, OpeningNote{Code: OpeningReviewScope, Scope: scope})
		}
		if ai.Status == AIReviewPartial {
			o.Notes = append(o.Notes, OpeningNote{Code: OpeningNonePartial})
		}
		o.Notes = append(o.Notes, OpeningNote{Code: OpeningNoneNotAProof})
	default:
		o.Lead = OpeningLeadNoReviewEvidence
		o.Notes = append(o.Notes, OpeningNote{Code: OpeningNotAssessed})
	}
	if len(primary) == 0 {
		if infoActions > 0 {
			o.Notes = append(o.Notes, countNote(OpeningActionsInfo, infoActions))
		}
		if n := len(pending); n > 0 {
			o.Notes = append(o.Notes, countNote(OpeningOthersCandidates, n))
		}
		if n := len(secondary); n > 0 {
			o.Notes = append(o.Notes, countNote(OpeningOthersSecondary, n))
		}
		if n := len(o.Mismatches); n > 0 {
			o.Notes = append(o.Notes, countNote(OpeningOthersMismatch, n))
		}
	}

	if r.Overview != nil {
		for _, x := range r.Overview.Attention {
			switch {
			case coverageAttention[x.Code]:
				o.Coverage = append(o.Coverage, countNote(x.Code, x.Count))
			case noticeAttention[x.Code]:
				o.Notices = append(o.Notices, x)
			}
		}
		if note := modelNote(ai.Status); note != "" && !slices.ContainsFunc(r.Overview.Attention, func(x Attention) bool {
			return x.Code == "model_review_not_performed"
		}) {
			o.Coverage = append(o.Coverage, OpeningNote{Code: note})
		}
	}
	if len(o.Notices) > 0 && len(primary) == 0 {
		o.Notes = append(o.Notes, OpeningNote{Code: OpeningNoticesOnly})
	}
	if builderAtLeast(r.Builder.Version, ResultGradeSince) {
		// From builder ResultGradeSince the items to check first are the
		// most severe results of the default list from every area, and the
		// opening says nothing of the AI review: its tile and section do.
		primary = checkFirst(r)
		o.Actions, o.Lead = ids(primary), OpeningLeadActions
		if len(primary) == 0 {
			o.Lead = OpeningLeadNoneFound
		}
		o.Notes = []OpeningNote{}
		if n := defaultListInfo(r); n > 0 {
			o.Notes = append(o.Notes, countNote(OpeningActionsInfo, n))
		}
		if n := len(o.Mismatches); n > 0 {
			o.Notes = append(o.Notes, countNote(OpeningOthersMismatch, n))
		}
		if len(o.Notices) > 0 && len(primary) == 0 {
			o.Notes = append(o.Notes, OpeningNote{Code: OpeningNoticesOnly})
		}
		o.Coverage = slices.DeleteFunc(o.Coverage, func(n OpeningNote) bool { return modelCoverage[n.Code] })
	}

	// What the overview's further-records list still has to show: attention
	// the opening does not already say and priorities it does not list.
	cardsIn := map[string]int{}
	cards := map[string]bool{}
	for _, f := range primary {
		cards[f.ID] = true
	}
	// The final priorities can promote a stage problem whose only code
	// evidence is a test. Keep that problem in the actions, never in both
	// lists. Leave the order of the other secondary entries intact.
	o.Secondary = slices.DeleteFunc(o.Secondary, func(id string) bool { return cards[id] })
	sectionIDs := map[string][]string{SectionStaticAnalysis: StaticFindingIDs(r)}
	if r.CodeReview != nil {
		sectionIDs[SectionCodeReview] = r.CodeReview.FindingIDs
	}
	for section, list := range sectionIDs {
		for _, f := range findingsOf(r, list) {
			if cards[f.ID] {
				cardsIn[section]++
			}
		}
	}
	if r.Overview != nil {
		for _, a := range r.Overview.Attention {
			if coverageAttention[a.Code] || noticeAttention[a.Code] || (a.Code == "actionable_findings" && a.Count == cardsIn[a.Section]) || (a.Code == "contract_differences" && a.Count == contractDifferences(r.Documents)) {
				continue
			}
			o.RemainingAttention = append(o.RemainingAttention, a)
		}
	}
	shown := map[string]bool{}
	for _, group := range [][]Finding{primary, secondaryActions, pending, secondaryPending} {
		for _, f := range group {
			shown[f.ID] = true
		}
	}
	byID := make(map[string]Finding, len(r.Findings))
	for _, f := range r.Findings {
		byID[f.ID] = f
	}
	for _, id := range r.Summary.Priorities {
		if f, ok := byID[id]; ok && !shown[id] && !hiddenDisposition[f.Disposition] {
			o.RemainingPriorities = append(o.RemainingPriorities, id)
		}
	}
	return o
}

// opening is the model the renderers read: the stored one, or for a revision
// of an earlier builder the one decided at render time as before.
func (r Report) opening() *OverviewOpening {
	if r.Overview != nil && r.Overview.Opening != nil {
		return r.Overview.Opening
	}
	return earlierOpening(r)
}

// validateOpening checks the structure of the stored opening: none before
// OpeningSince, one from it; codes from the closed lists; existing and
// distinct finding IDs whose stored validation fits their list; comparison
// indexes in range and not matched; notices and further attention taken from
// the overview; counts that agree with the lists they count. It does not
// recompute the model: a stored revision stays readable whatever later
// releases change in the rules or the label catalog.
func validateOpening(r Report) error {
	if r.Overview == nil {
		return nil
	}
	o := r.Overview.Opening
	if !builderAtLeast(r.Builder.Version, OpeningSince) {
		if o != nil {
			return invalidf("overview.opening in a revision of builder %s", r.Builder.Version)
		}
		return nil
	}
	if o == nil {
		return invalidf("overview.opening is required from builder %d", OpeningSince)
	}
	if !openingLeads[o.Lead] {
		return invalidf("overview.opening lead %q is unknown", o.Lead)
	}
	if (o.Lead == OpeningLeadActions) != (len(o.Actions) > 0) {
		return invalidf("overview.opening lead does not match its actions")
	}
	for _, n := range append(slices.Clone(o.Notes), o.Coverage...) {
		if n.Count != nil && *n.Count < 1 {
			return invalidf("overview.opening note %q has no count", n.Code)
		}
	}
	for _, n := range o.Notes {
		if !openingNotes[n.Code] || (n.Code == OpeningReviewReason) != (n.Reason != "") || (n.Code == OpeningReviewScope) != (n.Scope != nil) ||
			n.Code == OpeningActionsInfo && (n.count() < 1 || !builderAtLeast(r.Builder.Version, ResultGradeSince)) {
			return invalidf("overview.opening note %q is invalid", n.Code)
		}
	}
	for _, n := range o.Coverage {
		if !coverageAttention[n.Code] && modelNote(statusOfModelNote(n.Code)) != n.Code {
			return invalidf("overview.opening coverage %q is invalid", n.Code)
		}
	}
	findings := map[string]Finding{}
	for _, f := range r.Findings {
		findings[f.ID] = f
	}
	confirmed := func(f Finding) bool {
		return f.Validation == ValidationSupported || f.Validation == ValidationReproduced
	}
	pending := func(f Finding) bool {
		return f.Validation == ValidationInconclusive || f.Validation == ValidationUnreviewed
	}
	first := confirmed
	if builderAtLeast(r.Builder.Version, ResultGradeSince) {
		// The default list's results: tool findings, and the AI items the
		// review confirmed.
		ai := aiFindings(r)
		first = func(f Finding) bool {
			return f.Reference == "" && !hiddenDisposition[f.Disposition] && (!ai[f.ID] || confirmed(f))
		}
	}
	seen := map[string]bool{}
	for _, list := range []struct {
		ids  []string
		fits func(Finding) bool
	}{
		{o.Actions, first}, {o.Candidates, pending},
		{o.Secondary, func(f Finding) bool { return confirmed(f) || pending(f) }}, {o.RemainingPriorities, nil},
	} {
		for _, id := range list.ids {
			f, ok := findings[id]
			if !ok || seen[id] {
				return invalidf("overview.opening lists finding %q that is unknown or listed twice", id)
			}
			if list.fits != nil && !list.fits(f) {
				return invalidf("overview.opening lists finding %q whose validation does not fit its list", id)
			}
			seen[id] = true
		}
	}
	var comparisons []DocComparison
	if r.Documents != nil {
		comparisons = r.Documents.Comparisons
	}
	shownComparison := map[int]bool{}
	for _, i := range o.Mismatches {
		if i < 0 || i >= len(comparisons) || shownComparison[i] || comparisons[i].Status != "mismatch" && comparisons[i].Status != "partial" {
			return invalidf("overview.opening mismatch %d is out of range or matched", i)
		}
		shownComparison[i] = true
	}
	for _, list := range [][]Attention{o.Notices, o.RemainingAttention} {
		for _, a := range list {
			if !slices.Contains(r.Overview.Attention, a) {
				return invalidf("overview.opening repeats attention %s/%s that the overview does not have", a.Section, a.Code)
			}
		}
	}
	// A count note counts a stored list.
	for _, n := range o.Notes {
		if want, ok := map[string]int{OpeningOthersCandidates: len(o.Candidates), OpeningOthersSecondary: len(o.Secondary),
			OpeningOthersMismatch: len(o.Mismatches)}[n.Code]; ok && n.count() != want {
			return invalidf("overview.opening note %q does not count its list", n.Code)
		}
	}
	return nil
}

func statusOfModelNote(code string) string {
	switch code {
	case OpeningModelNotRequested:
		return AIReviewNotRequested
	case OpeningModelNotPerformed:
		return AIReviewNotPerformed
	case OpeningModelPartial:
		return AIReviewPartial
	}
	return ""
}

// openingSecondaryActions counts the supported or reproduced findings among
// the opening's secondary-path items (the rest are candidates still to check).
func openingSecondaryActions(r Report, o *OverviewOpening) int {
	confirmed := map[string]bool{}
	for _, f := range r.Findings {
		confirmed[f.ID] = f.Validation == ValidationSupported || f.Validation == ValidationReproduced
	}
	n := 0
	for _, id := range o.Secondary {
		if confirmed[id] {
			n++
		}
	}
	return n
}

// count is the count of a note (0 when it has none).
func (n OpeningNote) count() int {
	if n.Count == nil {
		return 0
	}
	return *n.Count
}
