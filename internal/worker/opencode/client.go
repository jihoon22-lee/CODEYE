// Package opencode holds the conversations of an analysis with the model
// through the OpenCode CLI: every message is its own OpenCode process with a
// managed profile, a private server and the platform's tools alone.
package opencode

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TestedVersions are the OpenCode releases CODEYE was exercised with. The
// evidence for each is in docs/REVIEW.md#opencode-어댑터-계약. Other 2.x
// releases run too; their records carry the opencode_version_untested
// limitation.
var TestedVersions = []string{"2.4.5", "2.6.3", "2.6.7"}

// VersionTested reports whether v is one of TestedVersions.
func VersionTested(v string) bool { return slices.Contains(TestedVersions, v) }

// TestedVersionList is the comma-separated list shown by the CLI.
func TestedVersionList() string { return strings.Join(TestedVersions, ", ") }

// MaxRequestBytes is the largest text one message sends.
const MaxRequestBytes = 1 << 20

// maxOutput bounds the answer text kept from one message.
const maxOutput = 512 << 10

// DefaultTimeout bounds a message that names no limit of its own (the
// agent's --model-timeout default); it is a ceiling for a stuck message, not
// a measured latency.
const DefaultTimeout = 600 * time.Second

// MaxTimeout is the longest accepted --model-timeout.
const MaxTimeout = 30 * time.Minute

const versionProbeTimeout = 30 * time.Second

// ReasonVersionTimeout means the local version probe timed out before a
// model request was started.
const ReasonVersionTimeout = "opencode_version_timeout"

var errMessageDeadline = errors.New("the message's time limit was reached")

// LimVersionUntested marks records whose conversations went through an
// OpenCode release that is not one of TestedVersions.
const LimVersionUntested = "opencode_version_untested"

// releaseVersion is the shape of `opencode --version`: the bare release of
// 1.x ("1.19.6") or the release after the program name and a v of 2.x
// ("opencode v2.4.5"). Anything else is not an OpenCode release this
// adapter can talk to.
var releaseVersion = regexp.MustCompile(`^(?:opencode )?v?(([0-9]{1,4})\.[0-9]{1,4}\.[0-9]{1,6}([-+.][0-9A-Za-z.-]{1,40})?)$`)

// ParseVersion reads the answer of `opencode --version`: the release it
// names without the program name or the v ("2.4.5"), and whether the answer
// names a release at all.
func ParseVersion(answer string) (string, bool) {
	m := releaseVersion.FindStringSubmatch(strings.TrimSpace(answer))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// releaseMajor is the major number of a release ParseVersion returned.
func releaseMajor(release string) int {
	major, _, _ := strings.Cut(release, ".")
	n, _ := strconv.Atoi(major)
	return n
}

// serverGeneration is the first major release whose `run` drives a session
// server and continues a session (docs/REVIEW.md#opencode-어댑터-계약): the
// oldest one a conversation can be held with.
const serverGeneration = 2

// serverLogLevel keeps the private server of a 2.x run to its errors on
// stderr: its own level comes from this variable, not from --log-level, and
// at its default (INFO) a long call would fill the stderr limit.
const serverLogLevel = "OPENCODE_LOG_LEVEL"

// Config is supplied by the operator, never by a project. Empty
// configuration makes no requests.
type Config struct {
	Executable string
	// Model is PROVIDER/MODEL.
	Model string
	// Timeout is the limit of a message that names none.
	Timeout time.Duration
	// CredentialFile holds the provider's API key (a CODEYE model credential
	// or an OpenCode auth.json); it is read at every message.
	CredentialFile string
	// ConfigFile supplies native OpenCode provider and model settings.
	ConfigFile string
	// NativeHome resolves ~/ when the native profile names a private file.
	NativeHome string
	// NativeConfigDigest is the config pinned before source acquisition.
	NativeConfigDigest string
	// Offline: a message goes only to an endpoint the operator named (the
	// credential's base_url); a provider's public default endpoint and
	// keyless models are refused (ReasonEndpointNotConfigured).
	Offline bool
	// CABundle is the PEM file OpenCode trusts for the endpoint's TLS
	// (executor.CAEnv); "" keeps OpenCode's own store.
	CABundle string
	// Effort is the reasoning effort of every message; "" sends none
	// (docs/REVIEW.md#모델-설정).
	Effort string
	// Login is how the messages reach the provider's credential
	// (executor.LoginManaged, the default, LoginStore, LoginHome;
	// docs/REVIEW.md#opencode-로그인-방식). In a shared mode the profile carries no
	// key: OpenCode finds the one it keeps. DataDir is the XDG data home of
	// LoginStore and AccountHome the home of LoginHome, both resolved by the
	// agent (the worker has no host environment). Left out of the JSON in
	// the managed mode.
	Login       string `json:",omitzero"`
	DataDir     string `json:",omitzero"`
	AccountHome string `json:",omitzero"`
	// stepLimit replaces SessionStepLimit in tests; never an operator
	// setting, and not part of the configuration's JSON.
	stepLimit time.Duration
}

// Shared reports whether the messages use the service account's own OpenCode
// login (store or home).
func (cfg Config) Shared() bool {
	return cfg.Login == executor.LoginStore || cfg.Login == executor.LoginHome
}

// share is the typed spec field of a shared login.
func (cfg Config) share() *executor.OpenCodeShare {
	switch cfg.Login {
	case executor.LoginStore:
		return &executor.OpenCodeShare{Mode: cfg.Login, DataHome: cfg.DataDir}
	case executor.LoginHome:
		return &executor.OpenCodeShare{Mode: cfg.Login, Home: cfg.AccountHome}
	}
	return nil
}

// ReasonInvalidShare is the reason of a message with a shared login that
// cannot run as asked (the executor's code of the same name).
const ReasonInvalidShare = "invalid_opencode_share"

// ReasonModelNameInvalid: the model is not a name the managed profile
// accepts (PROVIDER/MODEL; the model part may hold single spaces inside it).
// Nothing was called.
const ReasonModelNameInvalid = "model_name_invalid"

// ReasonEndpointNotConfigured: offline mode and the model would be reached
// through a provider's public default endpoint (no base_url).
const ReasonEndpointNotConfigured = "model_endpoint_not_configured"

// ReasonNotConfigured: the attempt has no model (none is set for the
// service or the agent). Nothing was called. ReasonConfigurationUnusable:
// a model is set but its configuration cannot be used when the message is
// sent (an unreadable or invalid configuration file, invalid settings).
// Nothing was called. The report reads the first as a model that was not
// asked for and the second as one that failed (docs/DECISIONS.md A181).
const (
	ReasonNotConfigured         = "model_not_configured"
	ReasonConfigurationUnusable = "model_configuration_unusable"
)

// Usage is the tokens OpenCode reports for a step. Input leaves out the
// input tokens the provider read from its prompt cache or wrote to it; Cache
// counts those.
type Usage struct {
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
	Cache  struct {
		Read  int64 `json:"read"`
		Write int64 `json:"write"`
	} `json:"cache"`
}

// sum adds step to total, which is nil until a step reports its tokens.
func (total *Usage) sum(step Usage) *Usage {
	if total == nil {
		total = &Usage{}
	}
	total.Input += step.Input
	total.Output += step.Output
	total.Cache.Read += step.Cache.Read
	total.Cache.Write += step.Cache.Write
	return total
}

// Reply is what one message brought.
type Reply struct {
	// Text is the answer: the text of the step that ended with stop, as
	// written; "" for a message that failed. SessionID is the OpenCode
	// session the message's output named, kept whatever the outcome.
	Text      string
	SessionID string
	Usage     *Usage
	// Steps counts the model steps the message's output started.
	Steps int
	// Model is the model the message used and Effort the reasoning effort it
	// sent ("" when none was sent: none is set, or the provider kind has no
	// verified option for it).
	Model  string
	Effort string
	// OutputCapReached: the provider stopped the answer at its output cap
	// (finish reason length); Reason is then ReasonStepOutputCap.
	OutputCapReached bool
	Version          string
	Cleanup          executor.Cleanup
	Reason           string
	// Provider is what the model provider answered when the message ended
	// because of it (ProviderReason: unavailable, rate limited,
	// authentication, model not found) and OpenCode named a status or an
	// error type; nil for every other message. ProviderEarlier: the message
	// was not sent, because an earlier message of the same attempt to the
	// same model ended for the provider and that still holds (A136);
	// Provider and Reason are that message's.
	Provider        *ProviderFailure
	ProviderEarlier bool
	// StepDone: a message whose output finished at least one step (a
	// step_finish event), whatever its outcome. StepEarlier: the message was
	// not sent and Reason is ReasonStepTimeout, because the attempt holds
	// the model after messages the step limit cut before they finished any
	// step (A190).
	StepDone    bool
	StepEarlier bool
	// Stopped is the model process the message itself ended at a limit it
	// applies (stoppedAtLimit), with its end confirmed; zero for every other
	// message. A handler that accounts for such a message in its outcome
	// names it in its task result (analysis.TaskResult.StoppedAtLimit).
	Stopped executor.ProcessIdentity
	// providerRepeated: the provider failed request after request before
	// the message ended (retryWatch.repeated).
	providerRepeated bool
	// modelStarted: the message got as far as starting the model's process
	// (not only the version probe).
	modelStarted bool
}

// ReasonExplorationUnavailable means the platform tools were unavailable
// when the model answered, including a catalog requested too late.
const ReasonExplorationUnavailable = "exploration_unavailable"

// Provider is the provider part of the model ID.
func (cfg Config) Provider() string {
	p, _, _ := strings.Cut(cfg.Model, "/")
	return p
}

func (cfg Config) valid() bool {
	if !executor.ValidLogin(cfg.Login) {
		return false
	}
	if cfg.Shared() {
		// The key is OpenCode's own: no key file beside it, and the
		// directories the agent resolved.
		if cfg.CredentialFile != "" {
			return false
		}
		if (cfg.Login == executor.LoginStore && !filepath.IsAbs(cfg.DataDir)) || (cfg.Login == executor.LoginHome && !filepath.IsAbs(cfg.AccountHome)) {
			return false
		}
	}
	return filepath.IsAbs(cfg.Executable) && executor.ValidOpenCodeModel(cfg.Model) && cfg.Timeout > 0 && cfg.Timeout <= MaxTimeout &&
		(cfg.ConfigFile == "" || filepath.IsAbs(cfg.ConfigFile)) && (cfg.CredentialFile == "" || filepath.IsAbs(cfg.CredentialFile))
}

// VersionUntested reports whether v, a release OpenCode reported, is not a
// tested one.
func VersionUntested(v string) bool { return v != "" && !VersionTested(v) }

// provider reads this message's credential; nil when the model needs none.
func (cfg Config) provider() (*executor.ModelProvider, string) {
	if cfg.Shared() {
		return cfg.sharedProvider()
	}
	switch {
	case cfg.ConfigFile != "":
		_, p, err := nativeSelection(cfg.ConfigFile, cfg.Model, cfg.CredentialFile, cfg.Offline, cfg.NativeHome, cfg.NativeConfigDigest)
		switch {
		case errors.Is(err, ErrNativeEndpoint):
			return nil, ReasonEndpointNotConfigured
		case errors.Is(err, ErrCredentialUnavailable):
			return nil, ReasonCredentialUnavailable
		case errors.Is(err, ErrNativeModelInvalid):
			return nil, ReasonModelNameInvalid
		case err != nil:
			return nil, ReasonConfigurationUnusable
		}
		return p, ""
	case cfg.CredentialFile != "":
		p, err := ReadCredential(cfg.CredentialFile, cfg.Provider())
		if err != nil {
			return nil, ReasonCredentialUnavailable
		}
		if cfg.Offline && p.BaseURL == "" {
			return nil, ReasonEndpointNotConfigured
		}
		return p, ""
	}
	if cfg.Offline {
		// A keyless model answers from the provider's public endpoint.
		return nil, ReasonEndpointNotConfigured
	}
	return nil, ""
}

// sharedProvider is the provider of a call that uses the service account's
// OpenCode login: it names the endpoint and the model the operator's
// configuration file selects, and never a key. Offline, OpenCode's own
// configuration is not read for an endpoint, so only a configuration file
// that names one can be used.
func (cfg Config) sharedProvider() (*executor.ModelProvider, string) {
	if cfg.ConfigFile != "" {
		_, p, err := nativeSelectionIn(cfg.ConfigFile, cfg.Model, "", cfg.Offline, cfg.NativeHome, cfg.NativeConfigDigest, true)
		switch {
		case errors.Is(err, ErrNativeEndpoint):
			return nil, ReasonEndpointNotConfigured
		case errors.Is(err, ErrNativeModelInvalid):
			return nil, ReasonModelNameInvalid
		case err != nil:
			return nil, ReasonConfigurationUnusable
		}
		return p, ""
	}
	if cfg.Offline {
		return nil, ReasonEndpointNotConfigured
	}
	if cfg.Login == executor.LoginStore {
		// The model is declared in the profile with the provider's own
		// settings left to OpenCode: a model its offline catalog does not
		// list is not found without it (measured with 2.4.5).
		return &executor.ModelProvider{ID: cfg.Provider(), KeyInStore: true}, ""
	}
	// Home: the account's own OpenCode configuration defines the provider.
	return nil, ""
}

// stoppedAtLimit reports a model process the message ended itself at a limit
// it applies, with its end confirmed: its own time limit (the process timer
// or the message's deadline), the step limit, or the watch that ends a
// message whose provider keeps failing. ctx is the message's own context. A
// process the caller's context ended (the attempt's cancellation) is not
// one, nor is one whose cleanup was not confirmed.
func stoppedAtLimit(ctx context.Context, r executor.Result) bool {
	if r.Cleanup != executor.CleanupConfirmed || r.Process.PID == 0 {
		return false
	}
	switch r.Status {
	case executor.StatusTimedOut:
		return true
	case executor.StatusCancelled:
		return limitCause(ctx)
	}
	return false
}

// limitCause reports whether the message's context ended at a limit the
// message applies: its own deadline, the step limit, the watch of a provider
// that keeps failing or the end of a model that had finished.
func limitCause(ctx context.Context) bool {
	cause := context.Cause(ctx)
	return errors.Is(cause, errMessageDeadline) || errors.Is(cause, errStepLimit) ||
		errors.Is(cause, errProviderFailing) || errors.Is(cause, errFinished)
}

func outcome(r executor.Result) string {
	switch {
	case r.Cleanup == executor.CleanupUncertain:
		return "recovery_required"
	case r.Status == executor.StatusCancelled:
		return "cancelled"
	case r.Status == executor.StatusTimedOut:
		return "model_timeout"
	case r.Status != executor.StatusExited || r.ExitCode == nil || *r.ExitCode != 0:
		return "model_unavailable"
	case r.Stdout.Truncated || r.Stdout.Incomplete || r.Stderr.Truncated || r.Stderr.Incomplete:
		return "model_output_incomplete"
	}
	return ""
}

// CapStopped reports whether the message ended because the provider stopped
// it at its output cap. The mark belongs to that outcome only, whatever else
// later changed the reason.
func (r Reply) CapStopped() bool { return r.OutputCapReached && r.Reason == ReasonStepOutputCap }

// finishIncomplete is the reason of a step that ended other than with stop
// or tool-calls: outputCapped for the provider's output cap (OpenCode's
// finish reason length), model_output_incomplete otherwise.
func finishIncomplete(reason string) string {
	if reason == "length" {
		return outputCapped
	}
	return "model_output_incomplete"
}

// Keep only the fixed reason from the managed CLI's error stream.
func providerLimited(stderr []byte) bool {
	for line := range bytes.Lines(stderr) {
		if bytes.Contains(line, []byte(`message="stream error"`)) &&
			bytes.Contains(line, []byte(`AI_APICallError: Free usage limit reached`)) {
			return true
		}
	}
	return false
}

// Provider failure reasons read from OpenCode's error event.
const (
	ReasonAuthFailed    = "model_auth_failed"
	ReasonModelNotFound = "model_not_found"
)

// providerFailure classifies a failed `opencode run` by its JSON error event
// (HTTP status and error name only; the provider's message is not kept). A
// run whose step already ended at the output cap (finish reason length) with
// text or a tool call is the cap stop whatever error follows: OpenCode then
// asks the provider to go on, and a refused or failed continuation is not
// the message's own failure. A capped step left empty (emptyCappedStep) does
// not hide a later error: collectText reads on past it, so the error is
// reported as it is when the process exits 0, with the same reason, detail
// and hold (A196). With no error event after it the run is still the cap
// stop. A run whose stream requested a tool outside the platform's before
// any error event never gets here: the message ends policy_blocked first
// (A197).
func providerFailure(stdout []byte) string {
	var text strings.Builder
	var tool, skipped bool
	for line := range bytes.Lines(stdout) {
		ev := stepEventOf(line)
		switch ev.Type {
		case "step_start":
			text.Reset()
			tool = false
		case "text":
			text.WriteString(ev.Part.Text)
		case "tool_use":
			tool = true
		}
		if cappedStep(line) {
			if emptyCappedStep(text.String(), tool) {
				skipped = true
				continue
			}
			return outputCapped
		}
		if reason := errorEventReason(line); reason != "" {
			return reason
		}
	}
	if skipped {
		return outputCapped
	}
	return "model_unavailable"
}

// stepEvent is what providerFailure reads of a message's step events: the type, and the text of a text event.
type stepEvent struct {
	Type string `json:"type"`
	Part struct {
		Text string `json:"text"`
	} `json:"part"`
}

func stepEventOf(line []byte) (ev stepEvent) {
	if json.Unmarshal(line, &ev) != nil {
		return stepEvent{}
	}
	return ev
}

// errorFailure is the provider failure of the run's first error event when
// reason is one a provider answer ends a call with; nil otherwise or when
// the event names neither a status nor a type.
func errorFailure(stdout []byte, reason string) *ProviderFailure {
	if !ProviderReason(reason) {
		return nil
	}
	for line := range bytes.Lines(stdout) {
		if ev := readEvent(line); ev.Type == "error" {
			if providerSide(ev.Failure) {
				return &ev.Failure
			}
			return nil
		}
	}
	return nil
}

func cappedStep(line []byte) bool {
	var event struct {
		Type string `json:"type"`
		Part struct {
			Reason string `json:"reason"`
		} `json:"part"`
	}
	return json.Unmarshal(line, &event) == nil && event.Type == "step_finish" && event.Part.Reason == "length"
}

// errorEventReason is "" when line is not an error event. 1.x names the
// error (name) and puts the HTTP status in data.statusCode; 2.x gives the
// error a type (provider.auth, provider.rate-limit, ...) and the status in
// status.
func errorEventReason(line []byte) string {
	var event struct {
		Type  string `json:"type"`
		Error struct {
			Name string `json:"name"`
			Data struct {
				StatusCode int `json:"statusCode"`
			} `json:"data"`
			Type   string `json:"type"`
			Status int    `json:"status"`
		} `json:"error"`
	}
	if json.Unmarshal(line, &event) != nil || event.Type != "error" {
		return ""
	}
	status, kind := cmp.Or(event.Error.Data.StatusCode, event.Error.Status), event.Error.Type
	switch {
	case status == 401 || status == 403 || event.Error.Name == "ProviderAuthError" || kind == "provider.auth":
		return ReasonAuthFailed
	case status == 404 || event.Error.Name == "ProviderModelNotFoundError" || event.Error.Name == "ModelNotFoundError" || kind == "provider.no-route":
		return ReasonModelNotFound
	case status == 429 || kind == "provider.rate-limit" || kind == "provider.free-limit":
		return "model_rate_limited"
	case kind == outputLimitError:
		return outputCapped
	}
	return "model_unavailable"
}

// invalidAnswer is the reason of an event stream that breaks its form.
const invalidAnswer = "model_output_invalid"

// outputCapped is what the reading of a stream calls a step the provider
// stopped at its output cap; the message then ends with ReasonStepOutputCap.
const outputCapped = "output_capped"

// outputLimitError is the error type OpenCode ends a run with when the
// provider stopped the answer at its output cap: it then asks the provider
// to go on twice (a request each, with the answer so far) and fails if the
// third answer is cut too. It is the provider's cap stop.
const outputLimitError = "output-limit"

// retryEvent is OpenCode's notice that the provider request of the open step
// failed and is sent again (it has no part). The answer is what the step
// streams after it; a retry that never succeeds ends with an error event.
const retryEvent = "retry"

// foreignRequest reports whether the event stream requests what a message
// may not: a permission, or a tool other than the platform's codeye_* tools
// (any tool when the message offered none, tools false). The events are read
// in order and an error event ends the reading: whichever of the two comes
// first decides, as when collectText meets them. Lines that do not parse are
// skipped, so a stream a kill cut mid-line is read up to its last complete
// event. The rule is collectText's own; this applies it to a stream it did
// not read to its end: one whose process ended at a limit or other than with
// exit 0, or one it left at a step the output cap cut (A197).
func foreignRequest(raw []byte, tools bool) bool {
	for line := range bytes.Lines(raw) {
		var event struct {
			Type string `json:"type"`
			Part struct {
				Tool string `json:"tool"`
			} `json:"part"`
		}
		if json.Unmarshal(line, &event) != nil {
			continue
		}
		switch event.Type {
		case "permission":
			return true
		case "tool_use":
			if !tools || !strings.HasPrefix(event.Part.Tool, executor.ToolServer+"_") {
				return true
			}
		case "error":
			return false
		}
	}
	return false
}

// limitStop is the reason of a message whose reading stopped at a limit
// before the stream's end: policy_blocked when the stream requests a tool
// outside the platform's or a permission (foreignRequest), reason
// otherwise. The reading had met no such request and no error event
// before it stopped, so screening the whole stream screens the rest.
func limitStop(raw []byte, tools bool, reason string) string {
	if foreignRequest(raw, tools) {
		return "policy_blocked"
	}
	return reason
}

// stepsSeen counts the steps the output started and sums the tokens of the
// steps it finished, whatever the message's outcome. usage is nil when no
// finished step reported tokens.
func stepsSeen(raw []byte) (int, *Usage) {
	n := 0
	var usage *Usage
	for line := range bytes.Lines(raw) {
		var event struct {
			Type string `json:"type"`
			Part struct {
				Tokens *Usage `json:"tokens"`
			} `json:"part"`
		}
		if json.Unmarshal(line, &event) != nil {
			continue
		}
		switch {
		case event.Type == "step_start":
			n++
		case event.Type == "step_finish" && event.Part.Tokens != nil:
			usage = usage.sum(*event.Part.Tokens)
		}
	}
	return n, usage
}
