package report

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// Review slices (docs/REPORT.md#모듈별-검토-장부): the slice records (review
// record 0.3), the review scope artifact of review.scope and the per-module
// ledger the code review section carries from builder 6.

// LedgerSince is the first builder version that reads review slices: their
// records, findings and calls, the scope artifact and the ledger.
// PrioritySince is the first that reads a schema 0.2 scope artifact (slots
// filled by review priority) and gives the ledger rows a class.
const (
	LedgerSince   = 6
	PrioritySince = 8
)

// Ledger statuses.
const (
	// LedgerComplete: every known line of all eligible files was in an
	// accepted investigation. File-only ledgers used the verify task state.
	LedgerComplete = "complete"
	// LedgerOverviewOnly: no slice investigate task succeeded; only the
	// whole-run review sent files.
	LedgerOverviewOnly = "overview_only"
	// LedgerPartial: anything in between.
	LedgerPartial = "partial"
)

// isSliceTask reports a review slice task key (review.investigate.sNNN,
// review.verify.sNNN).
func isSliceTask(key string) bool {
	_, _, ok := record.SliceTask(key)
	return ok
}

// ledgerStatus derives the ledger status from its rows and the task rows.
func ledgerStatus(l ReviewLedger, tasks []Task) string {
	complete := len(l.Modules) > 0
	if l.Files == nil {
		for _, m := range l.Modules {
			complete = complete && m.FilesWithCompletedReview == m.FilesEligible
		}
	} else {
		for _, f := range l.Files {
			complete = complete && f.ReviewedLines > 0 && f.ReviewedLines == f.TotalLines
		}
	}
	if complete {
		return LedgerComplete
	}
	for _, t := range tasks {
		if stage, _, ok := record.SliceTask(t.Key); ok && stage == record.StageInvestigate && t.Status == string(domain.TaskSucceeded) {
			return LedgerPartial
		}
	}
	return LedgerOverviewOnly
}

// ledgerTotals sums the module rows: files sent to the model and files of
// the scope that were not.
func ledgerTotals(l *ReviewLedger) (sent, notSent int) {
	for _, m := range l.Modules {
		sent += m.FilesSentToModel
		notSent += m.FilesEligible - m.FilesSentToModel
	}
	return sent, notSent
}

// ledgerClasses reports a ledger whose rows carry a class (builder 8 from a
// schema 0.2 scope artifact).
func ledgerClasses(l *ReviewLedger) bool {
	return len(l.Modules) > 0 && l.Modules[0].Class != ""
}

// classTotals sums the rows by file class: the primary modules, the primary
// files and those sent, the secondary files and those the review did not
// reach within the ceiling.
type classTotals struct {
	PrimaryModules, PrimaryFiles, PrimarySent, SecondaryFiles, SecondaryNotReached int
}

func ledgerClassTotals(l *ReviewLedger) classTotals {
	var t classTotals
	for _, m := range l.Modules {
		if m.Class == record.ClassPrimary {
			t.PrimaryModules++
		}
		t.PrimaryFiles += m.FilesEligible - m.FilesSecondary
		t.PrimarySent += m.FilesSentToModel - m.FilesSecondarySent
		t.SecondaryFiles += m.FilesSecondary
		t.SecondaryNotReached += m.FilesSecondaryNotReached
	}
	return t
}

var (
	ledgerStatuses = []string{LedgerComplete, LedgerPartial, LedgerOverviewOnly}
	sliceFindingID = regexp.MustCompile(`^review_(s[0-9]{3})_`)
)

func hasAcceptedContractReview(r Report) bool {
	version, _ := strconv.Atoi(r.Builder.Version)
	acceptedRole := func(t AIReviewTask) bool {
		return t.Key == record.TaskContract && t.Result == "accepted" && deref(t.TaskStatus) == string(domain.TaskSucceeded)
	}
	return version >= ContractReviewSince && r.CodeReview != nil &&
		slices.ContainsFunc(r.Tasks, func(t Task) bool {
			return t.Key == record.TaskContract && t.Status == string(domain.TaskSucceeded) && !t.RequiredForVerdict
		}) &&
		slices.ContainsFunc(r.Coverage.AIReview.OptionalTasks, acceptedRole) && slices.ContainsFunc(r.CodeReview.Roles, acceptedRole) &&
		slices.ContainsFunc(r.Coverage.ReviewCalls, func(c ReviewCall) bool {
			return c.TaskKey == record.TaskContract && c.Role == record.StageContract && c.Outcome == record.OutcomeAccepted && c.RequestDigest != ""
		})
}

// validateLedger checks the ledger against the builder version and the
// report: present exactly when review.scope is a task of a builder-6 report;
// the scope item and every slice entry repeat their task rows; each module
// row's files add up to its eligible files; the status and the call count
// follow from the rows, the task rows and the review calls.
// ledgerCallsCover checks that the ledger's call count covers the sent
// calls the report lists. A listed call without a request
// (model_not_configured and the other outcomes of a call that was never
// sent) is not one the ledger counts, nor is a whole-run investigation's
// purpose exchange call, which the ceiling does not bound
// (record.IsPurposeTask); the documents' workflow selection call is.
func ledgerCallsCover(r Report) error {
	l := r.CodeReview.Ledger
	sent := 0
	for _, c := range r.Coverage.ReviewCalls {
		if c.RequestDigest != "" && !slices.Contains(record.InvestigationPurposes, c.Purpose) {
			sent++
		}
	}
	if l.CallsUsed != nil && *l.CallsUsed < sent {
		return invalidf("ledger counts fewer calls than the report lists")
	}
	return nil
}

func validateLedger(r Report, x *rules) error {
	tasks := map[string]Task{}
	for _, t := range r.Tasks {
		tasks[t.Key] = t
	}
	n, _ := strconv.Atoi(r.Builder.Version)
	_, planned := tasks[record.TaskScope]
	workflow := false
	for _, c := range r.Coverage.ReviewCalls {
		if c.Effort != "" && !domain.ValidModelEffort(c.Effort) {
			return invalidf("review call effort %q is not a known effort level", c.Effort)
		}
		if !record.ValidCallOutputCap(c.OutputCap, c.Outcome) {
			return invalidf("review call output cap %d is not one of a call stopped at its cap", c.OutputCap)
		}
		if !record.ValidCallProvider(record.Call{Outcome: c.Outcome, ProviderStatus: c.ProviderStatus, ProviderError: c.ProviderError, ProviderEarlier: c.ProviderEarlier,
			RequestDigest: c.RequestDigest, Version: c.Version}) || (c.ProviderEarlier && c.Turns != 0) {
			return invalidf("review call provider detail is not one of a call that ended for its provider")
		}
		if slices.Contains(record.InvestigationPurposes, c.Purpose) {
			// A purpose exchange of the whole-run investigation
			// (docs/REVIEW.md#조사-분리와-보충-후보).
			if c.Role != record.StageInvestigate || c.TaskKey != "review.investigate" {
				return invalidf("investigation purpose call outside the whole-run investigation")
			}
		} else if c.Purpose != "" {
			if workflow || n < WorkflowReviewSince || c.Purpose != record.WorkflowSelectionPurpose ||
				c.Role != record.StageDocuments || c.TaskKey != "review.documents" {
				return invalidf("HTTP route selection call lacks its document task or builder")
			}
			workflow = true
		}
		if c.Role == record.StageContract &&
			(n < ContractReviewSince || c.TaskKey != record.TaskContract || tasks[c.TaskKey].RequiredForVerdict) {
			return invalidf("contract review call lacks an optional task")
		}
		if c.TaskKey == "" {
			continue
		}
		stage, _, slice := record.SliceTask(c.TaskKey)
		if tStage, _, triage := record.TriageTask(c.TaskKey); triage {
			stage, slice = tStage, true
		}
		if _, leads := record.LeadsTask(c.TaskKey); leads {
			stage, slice = record.StageLeads, true
		}
		// A direct review session's or recheck's call (DirectReviewSince).
		if _, ok := record.SessionTask(c.TaskKey); ok {
			stage, slice = record.StageSession, true
		} else if _, ok := record.RecheckTask(c.TaskKey); ok {
			stage, slice = record.StageRecheck, true
		}
		if (stage == record.StageSession || stage == record.StageRecheck) && n < DirectReviewSince {
			return invalidf("direct review call in a builder %s revision", r.Builder.Version)
		}
		if staticRecheckSlot(c.TaskKey) && n < StaticRecheckSince {
			return invalidf("static recheck call in a builder %s revision", r.Builder.Version)
		}
		if leads := c.Role == record.StageLeads; leads && n < LeadsSince {
			return invalidf("lead follow-up call in a builder %s revision", r.Builder.Version)
		}
		if !slice {
			stage = strings.TrimPrefix(c.TaskKey, "review.")
		}
		if _, ok := tasks[c.TaskKey]; n < LedgerSince || !ok || stage != c.Role {
			return invalidf("review call names task %s it does not belong to", c.TaskKey)
		}
	}
	// A slice finding (review_sNNN_<candidate>) belongs to a planned slice of
	// a builder-6 report.
	for _, f := range r.Findings {
		if m := sliceFindingID.FindStringSubmatch(f.ID); m != nil {
			if _, ok := tasks["review.investigate."+m[1]]; n < LedgerSince || !ok {
				return invalidf("finding %s of a slice that was not planned", f.ID)
			}
		}
	}
	var l *ReviewLedger
	if r.CodeReview != nil {
		l = r.CodeReview.Ledger
	}
	switch {
	case l == nil && (!planned || n < LedgerSince || n >= AnalysisSince || r.CodeReview == nil):
		return nil
	case l == nil:
		return invalidf("builder %s report with review.scope but no ledger", r.Builder.Version)
	case n < LedgerSince || !planned:
		return invalidf("review ledger without review.scope or in a builder %s revision", r.Builder.Version)
	}
	sameTask := func(key, status string, reason *string) bool {
		t, ok := tasks[key]
		return ok && t.Status == status && deref(t.Reason) == deref(reason) && (t.Reason == nil) == (reason == nil)
	}
	if l.Scope.Key != record.TaskScope || l.Scope.TaskStatus == nil || !sameTask(record.TaskScope, *l.Scope.TaskStatus, l.Scope.Reason) ||
		!slices.Contains([]string{"accepted", "skipped", "not_succeeded", "result_rejected", "result_missing"}, l.Scope.Result) {
		return invalidf("ledger scope differs from the review.scope task")
	}
	if l.Files != nil && (n < LineCoverageSince || l.Scope.Result != "accepted") {
		return invalidf("line coverage ledger lacks a compatible builder or accepted scope")
	}
	if (l.ExtendedCoverage && (n < LineCoverageSince || l.Scope.Result != "accepted")) ||
		(l.MaxCalls != nil && *l.MaxCalls > record.LegacyMaxCalls && !l.ExtendedCoverage) {
		return invalidf("extended review ledger lacks a compatible bound scope")
	}
	if !slices.Contains(ledgerStatuses, l.Status) || l.Modules == nil {
		return invalidf("ledger status is invalid")
	}
	if (l.MaxCalls == nil) != (l.MaxRequestBytes == nil) || (l.MaxCalls != nil && (!record.ValidMaxCalls(*l.MaxCalls) || *l.MaxRequestBytes <= 0)) ||
		(l.MaxCalls == nil && len(l.Modules) > 0) || (l.Scope.Result == "accepted") != (l.MaxCalls != nil) {
		return invalidf("ledger budget is invalid")
	}
	if err := ledgerCallsCover(r); err != nil {
		return err
	}
	if l.CallsUsed != nil && l.MaxCalls != nil && *l.CallsUsed > *l.MaxCalls {
		return invalidf("ledger calls exceed the recorded attempt ceiling")
	}
	if l.RequestBytesSent != nil && (r.CodeReview.RequestBytes == nil || *l.RequestBytesSent != *r.CodeReview.RequestBytes) {
		return invalidf("ledger request bytes differ from the code review section")
	}
	prev := ""
	for _, m := range l.Modules {
		if !record.ValidModuleRef(m.ModuleID) || m.ModuleID <= prev || m.Slices == nil {
			return invalidf("ledger module %s is invalid or out of order", m.ModuleID)
		}
		prev = m.ModuleID
		counts := []int{m.FilesSentToModel, m.BytesSent, m.FilesTruncated, m.FilesWithheld, m.FilesUnreadable, m.FilesBudgetExhausted, m.FilesNotPlanned, m.FilesNotSent, m.FilesWithCompletedReview,
			m.FilesSecondary, m.FilesSecondarySent, m.FilesSecondaryNotReached}
		classed := m.Class != ""
		if classed != (n >= PrioritySince && ledgerClasses(l)) || (classed && m.Class != record.ClassPrimary && m.Class != record.ClassSecondary) ||
			(!classed && m.FilesSecondary+m.FilesSecondarySent+m.FilesSecondaryNotReached != 0) ||
			(classed && (m.FilesSecondary > m.FilesEligible || m.FilesSecondarySent > min(m.FilesSentToModel, m.FilesSecondary) ||
				m.FilesSecondaryNotReached > m.FilesSecondary-m.FilesSecondarySent || (m.Class == record.ClassSecondary && m.FilesSecondary != m.FilesEligible))) {
			return invalidf("ledger module %s class is invalid", m.ModuleID)
		}
		if slices.Min(counts) < 0 || m.FilesEligible < 1 ||
			m.FilesSentToModel+m.FilesWithheld+m.FilesUnreadable+m.FilesBudgetExhausted+m.FilesNotPlanned+m.FilesSecondaryNotReached+m.FilesNotSent != m.FilesEligible ||
			m.FilesTruncated > m.FilesSentToModel || m.FilesWithCompletedReview > m.FilesSentToModel || (m.FilesSentToModel == 0 && m.BytesSent != 0) {
			return invalidf("ledger module %s files do not add up", m.ModuleID)
		}
		exhausted := false
		for _, s := range m.Slices {
			if !isSliceTask(s.TaskKey) || !sameTask(s.TaskKey, s.Status, s.Reason) {
				return invalidf("ledger slice %s differs from its task", s.TaskKey)
			}
			exhausted = exhausted || s.Status == string(domain.TaskBudgetExhausted)
		}
		if m.FilesBudgetExhausted > 0 && !exhausted {
			return invalidf("ledger module %s counts budget-exhausted files without such a slice", m.ModuleID)
		}
	}
	// Refused primary slots: only with classes, at most the refused slot
	// investigations, and some when primary files were refused.
	refused, primaryRefused := 0, 0
	for _, t := range r.Tasks {
		if stage, _, ok := record.SliceTask(t.Key); ok && stage == record.StageInvestigate && t.Status == string(domain.TaskBudgetExhausted) {
			refused++
		}
	}
	for _, m := range l.Modules {
		primaryRefused += m.FilesBudgetExhausted
	}
	if l.PrimarySlotsBudgetExhausted < 0 || l.PrimarySlotsBudgetExhausted > refused || (l.PrimarySlotsBudgetExhausted > 0 && !ledgerClasses(l)) ||
		(ledgerClasses(l) && l.Files == nil && (primaryRefused > 0) != (l.PrimarySlotsBudgetExhausted > 0)) ||
		(primaryRefused > 0 && l.PrimarySlotsBudgetExhausted == 0) {
		return invalidf("ledger refused primary slots are invalid")
	}
	if x.built() && x.ledgerStatus(*l, r.Tasks) != l.Status {
		return invalidf("ledger status differs from its rows")
	}
	if err := validateLedgerLines(l, x); err != nil {
		return err
	}
	return nil
}
