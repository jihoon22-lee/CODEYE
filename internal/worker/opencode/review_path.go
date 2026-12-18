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
// what they find. auto takes the direct path when a session can use the
// tools on this node (DirectReviewChoice), the excerpt path otherwise.
const (
	ReviewPathExcerpt = "excerpt"
	ReviewPathDirect  = "direct"
	ReviewPathAuto    = "auto"
)

// ReviewPaths are the accepted settings, in documentation order.
var ReviewPaths = []string{ReviewPathExcerpt, ReviewPathDirect, ReviewPathAuto}

// ValidReviewPath reports an accepted setting; "" is the default
// (ReviewPathExcerpt).
func ValidReviewPath(s string) bool {
	return s == "" || s == ReviewPathExcerpt || s == ReviewPathDirect || s == ReviewPathAuto
}

// NormalReviewPath is the setting as Config.ReviewPath holds it: excerpt,
// the default, as "".
func NormalReviewPath(s string) string {
	if s == ReviewPathExcerpt {
		return ""
	}
	return s
}

// Reasons of a review path choice (PathChoice.Reason): why the path the
// attempt runs is the one it runs. They are record codes.
const (
	// PathConfigured: the setting named the path (excerpt or direct).
	PathConfigured = "review_path_configured"
	// PathToolsVerified: auto, and the node's OpenCode is 2.x with a
	// provider whose tool calls were verified.
	PathToolsVerified = "review_path_tools_verified"
	// PathOpenCodeUnsupported: auto, and the node's OpenCode is 1.x, whose
	// sessions were not verified.
	PathOpenCodeUnsupported = "review_path_opencode_unsupported"
	// PathOpenCodeUnknown: auto, and the node's OpenCode release is not
	// known to the worker.
	PathOpenCodeUnknown = "review_path_opencode_unknown"
	// PathToolsNotVerified: auto, and the configuration's provider is not one
	// whose tool calls were verified (or the model is not configured).
	PathToolsNotVerified = "review_path_tools_not_verified"
)

// PathChoice is the review path an attempt runs and why.
type PathChoice struct {
	// Setting is the configured setting ("" reads as excerpt), Path the
	// path chosen (ReviewPathExcerpt or ReviewPathDirect).
	Setting string `json:"setting"`
	Path    string `json:"path"`
	Reason  string `json:"reason"`
	// Rule says, for PathToolsNotVerified, which rule refused the tools;
	// it names settings, never a credential or an address.
	Rule string `json:"rule,omitempty"`
	// RecheckStatic: on the direct path, the static analysis results the
	// report shows first are rechecked (on unless the configuration turns
	// it off, Config.RecheckStaticOff).
	RecheckStatic bool `json:"recheck_static,omitempty"`
}

// Direct reports the direct path.
func (c PathChoice) Direct() bool { return c.Path == ReviewPathDirect }

// DirectReviewChoice decides the review path of cfg on a node whose
// OpenCode answered version ("" when the worker does not know it). It runs
// nothing: the version comes from the worker's probe at start or from the
// service's kept copy. excerpt and direct are taken as configured (a direct
// session that cannot use its tools fails with its own reason); auto
// chooses direct only for OpenCode 2.x and a configuration whose tool calls
// were verified, the rule the session messages apply (call: a session's
// tools need a provider whose tool calls were verified).
func DirectReviewChoice(cfg Config, version string) PathChoice {
	setting := cfg.ReviewPath
	switch setting {
	case "", ReviewPathExcerpt:
		return PathChoice{Setting: ReviewPathExcerpt, Path: ReviewPathExcerpt, Reason: PathConfigured}
	case ReviewPathDirect:
		return PathChoice{Setting: setting, Path: ReviewPathDirect, Reason: PathConfigured, RecheckStatic: !cfg.RecheckStaticOff}
	}
	excerpt := func(reason, rule string) PathChoice {
		return PathChoice{Setting: setting, Path: ReviewPathExcerpt, Reason: reason, Rule: rule}
	}
	if cfg.Model == "" && cfg.ConfigFile == "" {
		return excerpt(PathToolsNotVerified, "no model is configured")
	}
	if cfg.homeWithoutDirectReading() {
		return excerpt(PathToolsNotVerified, "the account's provider is not one whose tool calls were verified")
	}
	if version == "" {
		return excerpt(PathOpenCodeUnknown, "")
	}
	if releaseMajor(version) < serverGeneration {
		return excerpt(PathOpenCodeUnsupported, fmt.Sprintf("OpenCode %s: sessions were verified with %d.x only", version, serverGeneration))
	}
	// The provider as a session message resolves it (call): an
	// OpenAI-compatible key file, a relay without a tool front or a
	// package nothing verified gives the excerpt path.
	p, why := cfg.provider(true)
	if why != "" {
		return excerpt(PathToolsNotVerified, "the model's provider cannot be read: "+why)
	}
	if err := cfg.exploreSettingsError(SessionRoleReview, p, true); err != nil {
		return excerpt(PathToolsNotVerified, err.Error())
	}
	if !cfg.Shared() && !executor.ToolCallVerifiedOn(p, true) {
		return excerpt(PathToolsNotVerified, "tool calls of the model's provider were not verified")
	}
	return PathChoice{Setting: setting, Path: ReviewPathDirect, Reason: PathToolsVerified, RecheckStatic: !cfg.RecheckStaticOff}
}
