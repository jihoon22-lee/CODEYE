package report

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// requiredReviewKeys derives the review tasks the verdict needs from the
// planned tasks: the review.* tasks with required_for_verdict are required,
// the others optional, in stage order. A plan without a review task requires
// none.
func requiredReviewKeys(states map[string]*taskState) (required, optional []string) {
	var keys []string
	for k := range states {
		if strings.HasPrefix(k, "review.") {
			keys = append(keys, k)
		}
	}
	order := map[string]int{}
	for i, stage := range record.Stages {
		order["review."+stage] = i
	}
	sort.Slice(keys, func(a, b int) bool {
		x, okx := order[keys[a]]
		y, oky := order[keys[b]]
		if okx != oky {
			return okx
		}
		if x != y {
			return x < y
		}
		return keys[a] < keys[b]
	})
	for _, k := range keys {
		if states[k].facts.Required {
			required = append(required, k)
		} else {
			optional = append(optional, k)
		}
	}
	return required, optional
}

// ResultAcceptedIncomplete is the result of a verify task that failed only
// because some candidates stayed unreviewed (record.ReasonOutputIncomplete,
// record.ReasonInputIncomplete) while its accepted record, whose lineage
// the report checked, carries the verdicts of the others. The report
// publishes those verdicts and counts the task toward a performed AI
// review; the task stays failed, so the report is partial
// (docs/DECISIONS.md A59). Builders before VerifyIncompleteSince never set it.
const (
	ResultAcceptedIncomplete = "accepted_incomplete"
	VerifyIncompleteSince    = 21
)

// LimReviewVerificationIncomplete marks a report whose model findings
// carry the verdicts of an incomplete verify task: the candidates it did
// not verify are unreviewed with their reason.
const LimReviewVerificationIncomplete = "review_verification_incomplete"

// verifyIncomplete reports a whole-run or slice verify task whose accepted
// record the report uses although the task failed (ResultAcceptedIncomplete).
func verifyIncomplete(k string, st *taskState) bool {
	verify := "review." + record.StageVerify
	if st == nil || (k != verify && !strings.HasPrefix(k, verify+".")) || st.rejected || st.facts.Status != string(domain.TaskFailed) ||
		st.facts.Reason == nil || (*st.facts.Reason != record.ReasonOutputIncomplete && *st.facts.Reason != record.ReasonInputIncomplete) {
		return false
	}
	return st.reviewResult != nil && st.reviewResult.Record != nil && st.reviewResult.Record.Accepted() && st.reviewResult.Record.Stage == record.StageVerify
}

// validIncompleteVerify checks every accepted_incomplete review task: a
// builder that sets it, a verify task (whole run or slice) that failed for
// unreviewed candidates, and the report limitation that says so.
func validIncompleteVerify(r Report) error {
	version, _ := strconv.Atoi(r.Builder.Version)
	verify := "review." + record.StageVerify
	seen := false
	for _, t := range append(slices.Clone(r.Coverage.AIReview.RequiredTasks), r.Coverage.AIReview.OptionalTasks...) {
		if t.Result != ResultAcceptedIncomplete {
			continue
		}
		seen = true
		reason := deref(t.Reason)
		if version < VerifyIncompleteSince || (t.Key != verify && !strings.HasPrefix(t.Key, verify+".")) || deref(t.TaskStatus) != string(domain.TaskFailed) ||
			(reason != record.ReasonOutputIncomplete && reason != record.ReasonInputIncomplete) {
			return invalidf("review task %s is accepted_incomplete without an incomplete verify task or its builder", t.Key)
		}
	}
	if seen != slices.Contains(r.Limitations, LimReviewVerificationIncomplete) {
		return invalidf("%s does not match the incomplete verify tasks", LimReviewVerificationIncomplete)
	}
	return nil
}

// verdictsUsable reports a verify task whose verdicts the findings carry: a
// succeeded task with an accepted record, or an incomplete one.
func verdictsUsable(k string, st *taskState) bool {
	return reviewAccepted(st) || verifyIncomplete(k, st)
}

func reviewItem(k string, st *taskState) (AIReviewTask, bool) {
	item := AIReviewTask{Key: k}
	if st == nil {
		item.Result = "not_planned"
		return item, false
	}
	s := st.facts.Status
	item.TaskStatus = &s
	if st.facts.Reason != nil {
		reason := *st.facts.Reason
		item.Reason = &reason
	}
	switch {
	case st.facts.Status == string(domain.TaskSkippedPolicy):
		item.Result = "skipped"
	case verifyIncomplete(k, st):
		item.Result = ResultAcceptedIncomplete
		return item, true
	case st.facts.Status != string(domain.TaskSucceeded):
		item.Result = "not_succeeded"
	case st.rejected:
		item.Result = "result_rejected"
	case k == record.TaskScope && scopeAccepted(st):
		item.Result = "accepted"
		return item, true
	case !st.review:
		item.Result = "result_missing"
	default:
		item.Result = "accepted"
		return item, true
	}
	return item, false
}

// AIReviewOptionalSince is the first builder that tells an AI review that
// was not requested from one that was requested and did not happen
// (docs/DECISIONS.md A181). A run whose review tasks all ended because the
// attempt had no model (model_not_configured) or its source was not approved
// for the model (model_source_not_approved), with nothing sent, has the
// status not_requested: its review tasks are not required work, it can be
// completed and its verdict follows the other results. Earlier builders
// never set not_requested.
const AIReviewOptionalSince = 39

// Why a review task ended without a model when the run did not ask for an
// AI review: the attempt had no model, or the source was not approved for
// it (the project's choice or the node's grant; the report cannot tell the
// two apart). A model that is set but unusable
// (model_configuration_unusable) and the administrator withholding the
// review (model_review_not_offered) are a requested review that failed.
var (
	reviewNotRequestedUnsupported = map[string]bool{"model_not_configured": true}
	reviewNotRequestedSkipped     = map[string]bool{
		domain.ReasonModelSourceNotApproved: true,
		// Skips that follow from the review tasks before them or from the
		// source, never from a model call.
		"dependency_failed": true, "no_review_scope": true, "no_documents": true, "documents_not_selected": true,
		"no_environment_gap": true, "no_tool_observations": true, "leads_not_offered": true, "no_leads": true,
		"no_leads_resolved": true, "leads_replaced_by_exploration": true,
	}
)

// reviewNotRequested reports a run whose AI review was not requested: no
// review call was sent (sent: a call with a request digest), one review task
// at least ended for want of a model or of the source approval, and every
// review task but review.scope (which reads no model) ended unsupported for
// want of a model or was skipped for one of those reasons or as their
// consequence. tasks are the run's task rows: key, status, reason.
func reviewNotRequested(tasks []Task, sent bool) bool {
	if sent {
		return false
	}
	cause := false
	for _, t := range tasks {
		if !strings.HasPrefix(t.Key, "review.") || t.Key == record.TaskScope {
			continue
		}
		reason := deref(t.Reason)
		switch {
		case t.Status == string(domain.TaskUnsupported) && reviewNotRequestedUnsupported[reason]:
			cause = true
		case t.Status == string(domain.TaskSkippedPolicy) && reviewNotRequestedSkipped[reason]:
			cause = cause || reason == domain.ReasonModelSourceNotApproved
		default:
			return false
		}
	}
	return cause
}

// reviewNotRequestedIn is reviewNotRequested of the task states: a call is
// sent when the report lists one (calls) or any decoded review record of the
// attempt, accepted or set aside, holds one.
func reviewNotRequestedIn(states map[string]*taskState, calls []ReviewCall) bool {
	sent := modelRequested(calls)
	tasks := make([]Task, 0, len(states))
	for k, st := range states {
		tasks = append(tasks, Task{Key: k, Status: st.facts.Status, Reason: st.facts.Reason})
		if st.reviewResult != nil && st.reviewResult.Record != nil {
			sent = sent || slices.ContainsFunc(st.reviewResult.Record.Calls, func(c record.Call) bool { return c.RequestDigest != "" })
		}
	}
	return reviewNotRequested(tasks, sent)
}

// reviewNotRequestedRule reports a report whose rules read not_requested as
// an AI review that is not part of the run: builder AIReviewOptionalSince on.
func reviewNotRequestedRule(r Report) bool {
	return r.Coverage.AIReview.Status == AIReviewNotRequested && builderAtLeast(r.Builder.Version, AIReviewOptionalSince)
}

func decideAIReview(states map[string]*taskState, calls []ReviewCall) AIReview {
	out := AIReview{RequiredTasks: []AIReviewTask{}}
	required, optional := requiredReviewKeys(states)
	accepted, planned := 0, 0
	for _, k := range required {
		item, ok := reviewItem(k, states[k])
		if states[k] != nil {
			planned++
		}
		if ok {
			accepted++
		}
		out.RequiredTasks = append(out.RequiredTasks, item)
	}
	for _, k := range optional {
		item, _ := reviewItem(k, states[k])
		out.OptionalTasks = append(out.OptionalTasks, item)
	}
	reason := func(s string) *string { return &s }
	switch {
	case len(required) > 0 && accepted == len(required):
		out.Status = AIReviewPerformed
	case accepted == 0 && reviewNotRequestedIn(states, calls):
		out.Status = AIReviewNotRequested
	case accepted > 0:
		out.Status, out.Reason = AIReviewPartial, reason("required_review_incomplete")
	case planned == 0 && directSessions(states):
		// The direct path's sessions ran or were planned; this builder does
		// not show their candidates (record.LimDirectReviewNotShown).
		out.Status, out.Reason = AIReviewNotPerformed, reason(record.LimDirectReviewNotShown)
	case planned == 0:
		out.Status, out.Reason = AIReviewNotPerformed, reason("review_tasks_not_planned")
	default:
		out.Status, out.Reason = AIReviewNotPerformed, reason("review_results_not_accepted")
	}
	return out
}
