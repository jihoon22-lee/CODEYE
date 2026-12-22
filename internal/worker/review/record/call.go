package record

import "slices"

// OutcomeAccepted is the outcome of a call whose answer was used.
const OutcomeAccepted = "accepted"

const (
	// StepOutputCapOutcome is the call outcome of a session message the
	// provider stopped at its output cap.
	StepOutputCapOutcome = "model_step_output_cap"
	// outputCapOutcome is the same for a call with a single answer.
	outputCapOutcome = "model_output_incomplete"
)

// Usage is the tokens a provider reported for one call.
type Usage struct {
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
}

// Call is what the rules of one listed model call read.
type Call struct {
	Outcome       string
	RequestDigest string
	RequestBytes  int
	// Version is the OpenCode version.
	Version string
	Usage   *Usage
	// ProviderStatus and ProviderError are what the model provider answered
	// a call that ended because of it: the HTTP status and OpenCode's error
	// type. ProviderEarlier: the call was not sent, because an earlier call
	// to the same model ended so and that still held; the status and type
	// are that call's (docs/REVIEW.md#공급자가-계속-실패할-때).
	ProviderStatus  int
	ProviderError   string
	ProviderEarlier bool
}

// ProviderOutcome reports whether a call outcome is one a provider's answer
// ends a call with: only such a call may carry provider detail.
func ProviderOutcome(outcome string) bool {
	switch outcome {
	case "model_unavailable", "model_rate_limited", "model_auth_failed", "model_not_found":
		return true
	}
	return false
}

// providerErrors are the provider error types a call is recorded with as
// they are; any other type OpenCode named is recorded as "other". The list
// is opencode.ProviderErrors (this package imports no model code; a test
// there compares the two) and the enum of the report schema.
var providerErrors = []string{
	"APIError",
	"ModelNotFoundError",
	"ProviderAuthError",
	"ProviderModelNotFoundError",
	"provider.auth",
	"provider.budget-limit",
	"provider.chatgpt-limit",
	"provider.chatgpt-workspace-limit",
	"provider.content-filter",
	"provider.error",
	"provider.free-limit",
	"provider.go-limit",
	"provider.internal",
	"provider.invalid-output",
	"provider.invalid-request",
	"provider.model-budget-limit",
	"provider.no-route",
	"provider.quota",
	"provider.rate-limit",
	"provider.timeout",
	"provider.transport",
	"provider.unknown",
	"provider.unsupported-operation",
}

// ProviderErrors is the list of provider error types recorded as they are.
func ProviderErrors() []string { return slices.Clone(providerErrors) }

// validProviderError reports whether s is a recordable provider error type.
func validProviderError(s string) bool { return s == "other" || slices.Contains(providerErrors, s) }

// ValidCallProvider reports whether a call's provider detail is absent or
// belongs to a call that ended for its provider: a status 100..599 and a
// known error type (or "other"), each optional. A call not sent for an
// earlier failure carries no request digest or size, OpenCode version or
// usage.
func ValidCallProvider(c Call) bool {
	if c.ProviderStatus == 0 && c.ProviderError == "" && !c.ProviderEarlier {
		return true
	}
	if !ProviderOutcome(c.Outcome) || (c.ProviderStatus != 0 && (c.ProviderStatus < 100 || c.ProviderStatus > 599)) ||
		(c.ProviderError != "" && !validProviderError(c.ProviderError)) {
		return false
	}
	return !c.ProviderEarlier || (c.RequestDigest == "" && c.RequestBytes == 0 && c.Version == "" && c.Usage == nil)
}

// MaxCallOutputCap is the largest output cap a call declares.
const MaxCallOutputCap = 65536

// ValidCallOutputCap reports whether a call's output cap is absent (0) or,
// on a call that ended at its cap, 1..MaxCallOutputCap.
func ValidCallOutputCap(outputCap int, outcome string) bool {
	return outputCap == 0 || ((outcome == outputCapOutcome || outcome == StepOutputCapOutcome) && outputCap > 0 && outputCap <= MaxCallOutputCap)
}

// Call ceilings of a review: LegacyMaxCalls is the largest one before the
// ledger said the coverage was extended.
const (
	minMaxCalls    = 15
	LegacyMaxCalls = 207
	maxMaxCalls    = 2013
)

// ValidMaxCalls reports a call ceiling a review could have.
func ValidMaxCalls(n int) bool { return n >= minMaxCalls && n <= maxMaxCalls }
