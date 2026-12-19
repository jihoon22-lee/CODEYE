package review

import (
	"context"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

const MediaType = record.MediaType

// Caller makes the model calls of review tasks. Exploration tells, for the
// attempt whose scratch directory is given (opencode.Request.Scratch), whether
// a call of role explores and the budget of such a call
// (docs/REVIEW.md#모델-직접-읽기). It must answer from the same configuration
// the attempt's Review calls use: a role's requests carry the tools exactly
// when its calls take them. Both methods are required, so a caller that wraps
// another (the agent's per-attempt selection) cannot drop the answer.
type Caller interface {
	Review(context.Context, executor.Runner, opencode.Request) opencode.Reply
	Exploration(scratch, role string) (bool, explore.Budget)
}

var _ Caller = opencode.Config{}

// OptionsCaller is a Caller that may turn on the review's comparison
// options for an attempt (docs/REVIEW.md#조사-분리와-보충-후보); a Caller
// without the method runs with every option off.
type OptionsCaller interface {
	ReviewOptions(scratch string) opencode.ReviewOptions
}

var _ OptionsCaller = opencode.Config{}

// Record types live in the I/O-free record package so report decoders can
// validate artifacts without importing model or process code.
type (
	CandidateText = record.CandidateText
	Excerpt       = record.Excerpt
	Verification  = record.Verification
)

func result(status domain.TaskStatus, reason string) analysis.TaskResult {
	return analysis.TaskResult{Status: status, Reason: reason}
}
func failure(reply opencode.Reply) analysis.TaskResult {
	switch reply.Reason {
	case "cancelled":
		return result(domain.TaskCancelled, reply.Reason)
	case "model_timeout", opencode.ReasonVersionTimeout:
		return result(domain.TaskTimedOut, reply.Reason)
	case opencode.ReasonNotConfigured, opencode.ReasonConfigurationUnusable, "opencode_version_unsupported", opencode.ReasonCredentialUnavailable, opencode.ReasonSystemConfigPresent, opencode.ReasonInvalidShare:
		return result(domain.TaskUnsupported, reply.Reason)
	case "policy_blocked":
		return result(domain.TaskSkippedPolicy, reply.Reason)
	}
	return result(domain.TaskFailed, reply.Reason)
}

// sessionReply is a session message's reply as the stage reads it. A
// message the provider stopped at its output cap ends with
// opencode.ReasonStepOutputCap only when the controller reads that outcome
// (analysis.Job.SessionCapStops, A196); for an earlier controller it is
// model_output_incomplete, the outcome its record decoder knows, and the
// stage reads it as before (no restart, no further try).
func (s *roleStage) sessionReply(r opencode.Reply) opencode.Reply {
	if r.Reason == opencode.ReasonStepOutputCap && !s.j.SessionCapStops {
		r.Reason = "model_output_incomplete"
	}
	return r
}

// capStopRan reports a session message the provider stopped at its output
// cap whose process was confirmed cleaned up (A196).
func capStopRan(r opencode.Reply) bool {
	return r.Reason == opencode.ReasonStepOutputCap && r.Cleanup == executor.CleanupConfirmed
}

// outputCapReached is the output cap a call record names: the cap the call
// declared when the provider stopped it there, 0 otherwise (also when the
// call declared none).
func outputCapReached(reply opencode.Reply) int {
	if !reply.CapStopped() {
		return 0
	}
	return reply.OutputCap
}

// noteVersion adds opencode_version_untested when reply came through an
// OpenCode release other than the tested one, and model_setting_not_applied
// when the call could not carry its effort or output cap, and
// opencode_copy_unused when it ran the configured executable instead of the
// service's copy, and the login limitation of a call that used the service
// account's own OpenCode login.
func noteVersion(lims []string, reply opencode.Reply) []string {
	if opencode.VersionUntested(reply.Version) {
		lims = addLim(lims, opencode.LimVersionUntested)
	}
	if reply.SettingNotApplied {
		lims = addLim(lims, opencode.LimSettingNotApplied)
	}
	if reply.CapStopped() || reply.CappedSteps > 0 {
		// A message that went on after steps the cap ended empty says so
		// too, whatever its outcome (A196).
		lims = addLim(lims, opencode.LimOutputCapReached)
	}
	if reply.CopyUnused {
		lims = addLim(lims, opencode.LimOpenCodeCopyUnused)
	}
	if reply.DirectReadingOff {
		lims = addLim(lims, opencode.LimLoginHomeNoDirectReading)
	}
	switch reply.Login {
	case executor.LoginStore:
		lims = addLim(lims, opencode.LimLoginStore)
	case executor.LoginHome:
		lims = addLim(lims, opencode.LimLoginHome)
	}
	return lims
}

// expect binds record validation to this attempt and its immutable snapshot
// manifest; prior stage records in scratch are not trusted on their own.
func expect(j analysis.Job, stage string) record.Expect {
	index := map[string]string{}
	for _, e := range j.Snapshot.Manifest.Entries {
		if e.Kind == "file" && e.SHA256 != "" && e.ExcludedReason == "" && inScope(e.Path, j.Scope) {
			index[e.Path] = e.SHA256
		}
	}
	shipped := shippedSourceOf(j)
	return record.Expect{Snapshot: j.Snapshot.Digest, RunID: j.RunID, AttemptID: j.AttemptID, Stage: stage, ShippedSource: &shipped,
		Lookup: func(p string) (string, bool) { sha, ok := index[p]; return sha, ok }}
}

// noteProvider copies what the provider answered a call that ended because
// of it (opencode.Reply.Provider) into its record. A call not sent for an
// earlier failure records no request size: nothing was sent, and the
// report's bytes sent stay the bytes sent. A session-role call not sent for
// the step limit's hold is marked so (record.Call.StepEarlier, A190).
func noteProvider(c *record.Call, reply opencode.Reply) {
	c.StepEarlier = reply.StepEarlier && reply.Reason == opencode.ReasonStepTimeout
	if f := reply.Provider; f != nil && opencode.ProviderReason(reply.Reason) {
		c.ProviderStatus, c.ProviderError, c.ProviderEarlier = f.Status, f.Error, reply.ProviderEarlier
		if reply.ProviderEarlier {
			c.RequestBytes = 0
		}
	}
}

func usage(u *opencode.Usage) *record.Usage {
	if u == nil {
		return nil
	}
	return &record.Usage{Input: u.Input, Output: u.Output}
}

// shippedSourceOf is record.ShippedSourceIn of a job: its snapshot's included
// files, its scope and, for a pull request, the files it changes.
func shippedSourceOf(j analysis.Job) bool {
	var paths []string
	for _, e := range j.Snapshot.Manifest.Entries {
		if e.Kind == "file" && e.ExcludedReason == "" {
			paths = append(paths, e.Path)
		}
	}
	var changed []string
	if j.PullRequest != nil {
		changed = j.PullRequest.Changed
	}
	return record.ShippedSourceIn(paths, j.Scope, j.PullRequest != nil, changed)
}
