package opencode

import (
	"fmt"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The review paths (agent.model.review_path, codeye agent
// --model-review-path; docs/REVIEW.md#검토-경로). The excerpt path is the
// review the platform ran before the setting existed: roles that answer
// from the excerpts their requests carry. The direct path runs review
// sessions that read the snapshot through the platform's tools and submit
// what they find. auto, the default, takes the direct path when a session
// can use the tools on this node and the run is not a pull request's
// (DirectReviewChoice, PathChoice.ForRun), the excerpt path otherwise.
const (
	ReviewPathExcerpt = "excerpt"
	ReviewPathDirect  = "direct"
	ReviewPathAuto    = "auto"
)

// ReviewPaths are the accepted settings, in documentation order.
var ReviewPaths = []string{ReviewPathExcerpt, ReviewPathDirect, ReviewPathAuto}

// ValidReviewPath reports an accepted setting; "" is the default
// (ReviewPathAuto). A configuration or a stored setting without the key
// therefore reads as auto.
func ValidReviewPath(s string) bool {
	return s == "" || s == ReviewPathExcerpt || s == ReviewPathDirect || s == ReviewPathAuto
}

// NormalReviewPath is the setting as Config.ReviewPath holds it: auto, the
// default, as "". An explicit excerpt or direct is kept.
func NormalReviewPath(s string) string {
	if s == ReviewPathAuto {
		return ""
	}
	return s
}

// Reasons of a review path choice (PathChoice.Reason): why the path the
// attempt runs is the one it runs. They are record codes.
const (
	// ReasonPathConfigured: the setting named the path (excerpt or direct).
	ReasonPathConfigured = "review_path_configured"
	// ReasonPathToolsVerified: auto, and the node's OpenCode is 2.x with a
	// provider whose tool calls were verified.
	ReasonPathToolsVerified = "review_path_tools_verified"
	// ReasonPathOpenCodeUnsupported: auto, and the node's OpenCode is 1.x, whose
	// sessions were not verified.
	ReasonPathOpenCodeUnsupported = "review_path_opencode_unsupported"
	// ReasonPathOpenCodeUnknown: auto, and the node's OpenCode release is not
	// known to the worker.
	ReasonPathOpenCodeUnknown = "review_path_opencode_unknown"
	// ReasonPathToolsNotVerified: auto, and the configuration's provider is not one
	// whose tool calls were verified (or the model is not configured).
	ReasonPathToolsNotVerified = "review_path_tools_not_verified"
	// ReasonPathPullRequest: auto, and the run reviews a pull request. The direct
	// path's sessions are not told which files the pull request changed,
	// while the excerpt path's roles review the changed files first.
	ReasonPathPullRequest = "review_path_pull_request"
)

// PathChoice is the review path an attempt runs and why.
type PathChoice struct {
	// Setting is the configured setting ("" reads as auto), Path the
	// path chosen (ReviewPathExcerpt or ReviewPathDirect).
	Setting string `json:"setting"`
	Path    string `json:"path"`
	Reason  string `json:"reason"`
	// Rule says, for ReasonPathToolsNotVerified, which rule refused the tools;
	// it names settings, never a credential or an address.
	Rule string `json:"rule,omitempty"`
	// RecheckStatic: on the direct path, the static analysis results the
	// report shows first are rechecked (on unless the configuration turns
	// it off, Config.RecheckStaticOff).
	RecheckStatic bool `json:"recheck_static,omitempty"`
}

// Direct reports the direct path.
func (c PathChoice) Direct() bool { return c.Path == ReviewPathDirect }

// ForRun is the choice for one run: auto keeps the excerpt path for a
// pull request's run (ReasonPathPullRequest), the last check of auto. A
// configured path is kept as it is.
func (c PathChoice) ForRun(pullRequest bool) PathChoice {
	if c.Setting == ReviewPathAuto && c.Direct() && pullRequest {
		return PathChoice{Setting: c.Setting, Path: ReviewPathExcerpt, Reason: ReasonPathPullRequest}
	}
	return c
}

// DirectReviewChoice decides the review path of cfg on a node whose
// OpenCode answered version ("" when the worker does not know it). It runs
// nothing: the version is the release of the executable the calls use (the
// kept copy's recorded release, else the worker's probe of the executable).
// excerpt and direct are taken as configured (a direct session that cannot
// use its tools fails with its own reason). auto, the default, is the rule
// the session messages apply (call: a session's tools need a provider whose
// tool calls were verified). It takes the direct path when all of these
// hold, in this order, and otherwise the excerpt path with the reason of
// the first that does not:
//
//  1. a model is configured (a model name or an OpenCode configuration
//     file) - ReasonPathToolsNotVerified;
//  2. the calls do not use the account's own (home) login with a provider
//     whose tool calls were not verified - ReasonPathToolsNotVerified;
//  3. the OpenCode release is known - ReasonPathOpenCodeUnknown;
//  4. it is 2.x or later; an untested 2.x release also counts and its calls
//     carry LimVersionUntested - ReasonPathOpenCodeUnsupported;
//  5. the model's provider can be read - ReasonPathToolsNotVerified;
//  6. the provider may explore (exploreSettingsError: an OpenCode
//     configuration file's provider package is one of
//     executor.NativeToolPackages, a relay declares a tool front, a key
//     file is OpenAI's or Anthropic's) - ReasonPathToolsNotVerified;
//  7. outside a shared login, the provider's tool calls were verified on
//     this generation (executor.ToolCallVerifiedOn) - ReasonPathToolsNotVerified;
//  8. the run is not a pull request's (PathChoice.ForRun, applied by the
//     review handler, which knows the run) - ReasonPathPullRequest.
func DirectReviewChoice(cfg Config, version string) PathChoice {
	setting := cfg.ReviewPath
	switch setting {
	case ReviewPathExcerpt:
		return PathChoice{Setting: ReviewPathExcerpt, Path: ReviewPathExcerpt, Reason: ReasonPathConfigured}
	case ReviewPathDirect:
		return PathChoice{Setting: setting, Path: ReviewPathDirect, Reason: ReasonPathConfigured, RecheckStatic: !cfg.RecheckStaticOff}
	}
	setting = ReviewPathAuto
	excerpt := func(reason, rule string) PathChoice {
		return PathChoice{Setting: setting, Path: ReviewPathExcerpt, Reason: reason, Rule: rule}
	}
	if cfg.Model == "" && cfg.ConfigFile == "" {
		return excerpt(ReasonPathToolsNotVerified, "no model is configured")
	}
	if cfg.homeWithoutDirectReading() {
		return excerpt(ReasonPathToolsNotVerified, "the account's provider is not one whose tool calls were verified")
	}
	if version == "" {
		return excerpt(ReasonPathOpenCodeUnknown, "")
	}
	if releaseMajor(version) < serverGeneration {
		return excerpt(ReasonPathOpenCodeUnsupported, fmt.Sprintf("OpenCode %s: sessions were verified with %d.x only", version, serverGeneration))
	}
	// The provider as a session message resolves it (call): an
	// OpenAI-compatible key file, a relay without a tool front or a
	// package nothing verified gives the excerpt path.
	p, why := cfg.provider(true)
	if why != "" {
		return excerpt(ReasonPathToolsNotVerified, "the model's provider cannot be read: "+why)
	}
	if err := cfg.exploreSettingsError(SessionRoleReview, p, true); err != nil {
		return excerpt(ReasonPathToolsNotVerified, err.Error())
	}
	if !cfg.Shared() && !executor.ToolCallVerifiedOn(p, true) {
		return excerpt(ReasonPathToolsNotVerified, "tool calls of the model's provider were not verified")
	}
	return PathChoice{Setting: setting, Path: ReviewPathDirect, Reason: ReasonPathToolsVerified, RecheckStatic: !cfg.RecheckStaticOff}
}
