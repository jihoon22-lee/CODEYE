package report

import "github.com/jihoon22-lee/CODEYE/internal/domain"

// How far a check ran, read from its tasks' recorded statuses (and, for an
// analyzer task, whether its result reached the report). A "none found"
// sentence stands for a tool result, so the report words it from this and
// never claims a clean result a run did not produce (docs/DECISIONS.md A164):
// every task completed says the sentence as is, some completed says it of the
// checked part, and none completed says the state instead.
const (
	CheckAll         = "all"
	CheckSome        = "some"
	CheckRunning     = "running"
	CheckFailed      = "failed"
	CheckCancelled   = "cancelled"
	CheckUnsupported = "unsupported"
	CheckNotRun      = "not_run"
)

// checkOutcome is one task of a check: its status and whether its result
// reached the report.
type checkOutcome struct {
	status   string
	accepted bool
}

// checkCoverage classifies the outcomes of one check. No task is not run:
// zero tasks never reads as every task completed. With none completed, a
// task still waiting or running comes first, then a failure (a succeeded
// task whose result did not reach the report counts as one), then a
// cancellation, then an unsupported check; skipped and anything else are not
// run.
func checkCoverage(outcomes []checkOutcome) string {
	done, running, failed, cancelled, unsupported := 0, false, false, false, false
	for _, o := range outcomes {
		switch domain.TaskStatus(o.status) {
		case domain.TaskSucceeded:
			if o.accepted {
				done++
			} else {
				failed = true
			}
		case domain.TaskQueued, domain.TaskBlocked, domain.TaskRunning:
			running = true
		case domain.TaskFailed, domain.TaskTimedOut, domain.TaskBudgetExhausted:
			failed = true
		case domain.TaskCancelled:
			cancelled = true
		case domain.TaskUnsupported:
			unsupported = true
		}
	}
	switch {
	case len(outcomes) > 0 && done == len(outcomes):
		return CheckAll
	case done > 0:
		return CheckSome
	case running:
		return CheckRunning
	case failed:
		return CheckFailed
	case cancelled:
		return CheckCancelled
	case unsupported:
		return CheckUnsupported
	}
	return CheckNotRun
}

// toolOutcomes are the outcomes of analyzer tasks.
func toolOutcomes(tools []StaticTool) []checkOutcome {
	out := make([]checkOutcome, 0, len(tools))
	for _, t := range tools {
		out = append(out, checkOutcome{status: t.TaskStatus, accepted: t.Result == DiscoveryAccepted})
	}
	return out
}

// keyOutcomes are the outcomes of the tasks keys: the analyzer row of a key
// when the report has one, else the task row (no result to check).
func keyOutcomes(r Report, keys []string) []checkOutcome {
	tools := map[string]StaticTool{}
	if r.StaticAnalysis != nil {
		for _, lang := range r.StaticAnalysis.Languages {
			for _, t := range lang.Tools {
				tools[t.TaskKey] = t
			}
		}
	}
	rows := map[string]string{}
	for _, t := range r.Tasks {
		rows[t.Key] = t.Status
	}
	out := make([]checkOutcome, 0, len(keys))
	for _, k := range keys {
		if t, ok := tools[k]; ok {
			out = append(out, toolOutcomes([]StaticTool{t})...)
			continue
		}
		out = append(out, checkOutcome{status: rows[k], accepted: true})
	}
	return out
}

// SecretsCoverage is how far the secret scan ran.
func SecretsCoverage(r Report) string {
	if r.Secrets == nil {
		return CheckNotRun
	}
	return checkCoverage(keyOutcomes(r, r.Secrets.TaskKeys))
}

// StaticCoverage is how far the analyzers of the static analysis section
// ran (structure, duplication and secret tools are in their own sections).
func StaticCoverage(r Report) string {
	var tools []StaticTool
	for _, lang := range regularStaticLanguages(r) {
		tools = append(tools, lang.Tools...)
	}
	return checkCoverage(toolOutcomes(tools))
}

// AnalysisCoverage is how far the run's analysis ran: every analyzer task
// and, when it was requested, the AI code review. A report without analyzer
// sections reads it from the run status.
func AnalysisCoverage(r Report) string {
	if r.StaticAnalysis == nil {
		switch r.Status {
		case StatusCompleted:
			return CheckAll
		case StatusPartial:
			return CheckSome
		case StatusFailed:
			return CheckFailed
		case StatusCancelled:
			return CheckCancelled
		}
		return CheckNotRun
	}
	var tools []StaticTool
	for _, lang := range r.StaticAnalysis.Languages {
		tools = append(tools, lang.Tools...)
	}
	c := checkCoverage(toolOutcomes(tools))
	switch r.Coverage.AIReview.Status {
	case AIReviewPerformed:
		switch {
		case len(tools) == 0:
			c = CheckAll
		case c != CheckAll:
			c = CheckSome
		}
	case AIReviewPartial:
		c = CheckSome
	case AIReviewNotPerformed:
		if c == CheckAll {
			c = CheckSome
		}
	}
	return c
}

// noneText words a "none found" sentence by how far its check ran: key as
// is when every task completed, key+"_partial" of the checked part, and the
// check's state when none completed.
func noneText(l Locale, key, coverage string) string {
	switch coverage {
	case CheckAll:
		return l.Label(key)
	case CheckSome:
		return l.Label(key + "_partial")
	}
	return l.Label("check." + coverage)
}

// aiNoneText words a "no AI finding" sentence by the AI review's status:
// key as is for a whole review, key+"_partial" for a partial one, and what
// happened to the review otherwise.
func aiNoneText(l Locale, key, status string) string {
	switch status {
	case AIReviewPerformed:
		return l.Label(key)
	case AIReviewPartial:
		return l.Label(key + "_partial")
	case AIReviewNotRequested:
		return l.Label("opening.model.not_requested")
	}
	return l.Label("opening.model.not_performed")
}
