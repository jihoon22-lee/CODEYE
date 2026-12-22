package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// Probe stages: where a failed probe stopped.
const (
	probeStageConfig     = "configuration" // no usable executable, model ID or timeout
	probeStageCredential = "credential"    // the credential file
	probeStageOpenCode   = "opencode"      // the executable or its --version answer
	probeStageRequest    = "request"       // the provider request
	probeStageOutput     = "output"        // the reply was not the expected answer
)

// modelProbeResult is what `codeye model probe` prints (never the key).
type modelProbeResult struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Login is store or home when the probe shared the service account's
	// OpenCode login (docs/REVIEW.md#opencode-로그인-방식); absent for the managed
	// mode.
	Login         string `json:"opencode_login,omitempty"`
	Version       string `json:"opencode_version,omitempty"`
	VersionTested bool   `json:"opencode_version_tested"`
	Verified      bool   `json:"verified"`
	Stage         string `json:"stage,omitempty"`
	Reason        string `json:"reason,omitempty"`
	// ProviderStatus and ProviderError are what the model provider answered
	// a probe that failed because of it: the HTTP status and OpenCode's
	// error type (opencode.Reply.Provider, A136); absent otherwise.
	ProviderStatus int              `json:"provider_status,omitempty"`
	ProviderError  string           `json:"provider_error,omitempty"`
	Cleanup        executor.Cleanup `json:"cleanup"`
	// Effort is the configured effort, which the probe sends as every
	// conversation does.
	Effort string `json:"effort,omitempty"`
	// ToolCheck is what the probe found of the model's use of the platform's
	// tools (nil when there was nothing to check). It never changes Verified
	// or the exit status.
	ToolCheck *modelToolCheck `json:"tool_check,omitempty"`
}

// Outcomes of the tool check (modelToolCheck.Status).
const (
	// toolCheckVerified: the model read a file through the platform's tool
	// server and then answered.
	toolCheckVerified = "verified"
	// toolCheckNoCall: the message ended normally but no call reached the
	// server.
	toolCheckNoCall = "no_tool_call"
	// toolCheckNotChecked: the message did not finish (the caller's time
	// limit cut it off, or its scratch directory could not be made).
	toolCheckNotChecked = "not_checked"
	// toolCheckFailed: the message failed; Reason says why.
	toolCheckFailed = "failed"
	// toolCheckUnsupported: this model cannot be offered the tools (Reason
	// and Rule say what is missing).
	toolCheckUnsupported = "unsupported"
)

// modelToolCheck is what a probe says of the model's tool use. It is judged
// from the calls the platform's server received, never from the model's
// words.
type modelToolCheck struct {
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	Rule      string `json:"rule,omitempty"`
	ToolCalls int    `json:"tool_calls"`
}

// The probe's two messages. The numbers of the second are only in the file.
const (
	probeText     = "Add 2 and 3. Answer with the sum only."
	probeToolText = "Read the file " + probePath + " with the codeye_" + stagetools.ToolReadFile + " tool. It holds two numbers. Answer with their sum only."
	probePath     = "probe/numbers.txt"
	// probeServerBytes bounds what the probe's tool server answers.
	probeServerBytes = 256 << 10
)

// probeFile is the project of the tool check: one file.
type probeFile struct{}

func (probeFile) Files() []explore.File { return []explore.File{{Path: probePath, Size: 5}} }

func (probeFile) Lines(p string) ([]string, string, error) {
	if p != probePath {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	return []string{"17", "25"}, "", nil
}

func (probeFile) EvidenceID(string, int, int) string { return "" }

// probeModel asks the model one small question in a conversation of its own,
// as an analysis stage holds one, and then checks that it can use the
// platform's tools.
func probeModel(ctx context.Context, cfg opencode.Config) modelProbeResult {
	r := probeModelPlain(ctx, cfg)
	if r.Verified {
		probeTools(ctx, cfg, &r)
	}
	return r
}

// probeModelPlain is the question without the tool check.
func probeModelPlain(ctx context.Context, cfg opencode.Config) modelProbeResult {
	r := modelProbeResult{Provider: cfg.Provider(), Model: cfg.Model, Effort: cfg.Effort, Login: sharedLogin(cfg)}
	reply := probeMessage(ctx, cfg, opencode.Message{Text: probeText}, 5)
	r.Version, r.VersionTested = reply.Version, opencode.VersionTested(reply.Version)
	r.Verified, r.Reason, r.Cleanup = reply.Reason == "", reply.Reason, reply.Cleanup
	if !r.Verified {
		r.Stage = probeStage(reply)
		if f := reply.Provider; f != nil && opencode.ProviderReason(reply.Reason) {
			r.ProviderStatus, r.ProviderError = f.Status, f.Error
		}
	}
	return r
}

// probeMessage sends m as the only message of a conversation and expects
// want as the last number of the answer. A scratch directory that could not
// be made is workspace_unreachable without a started process.
func probeMessage(ctx context.Context, cfg opencode.Config, m opencode.Message, want int) opencode.Reply {
	dir, err := os.MkdirTemp("", "codeye-model-probe-")
	if err != nil {
		return opencode.Reply{Reason: "workspace_unreachable", Cleanup: executor.CleanupNotStarted}
	}
	session, err := cfg.OpenSession(&executor.Executor{}, dir, strings.Repeat("0", 64), opencode.SessionRoleStage, nil)
	if err != nil {
		_ = os.RemoveAll(dir)
		return opencode.Reply{Reason: "workspace_unreachable", Cleanup: executor.CleanupNotStarted}
	}
	reply := session.Send(ctx, m)
	if session.Close() == executor.CleanupUncertain && reply.Cleanup != executor.CleanupUncertain {
		reply.Reason, reply.Cleanup = "recovery_required", executor.CleanupUncertain
	}
	// An uncertain run may still own its private scratch directory.
	if reply.Cleanup != executor.CleanupUncertain {
		if err := os.RemoveAll(dir); err != nil {
			reply.Reason, reply.Cleanup = "recovery_required", executor.CleanupUncertain
		}
	}
	if reply.Reason == "" && !endsWithNumber(reply.Text, want) {
		reply.Reason = "model_output_invalid"
	}
	return reply
}

var probeNumber = regexp.MustCompile(`[0-9]+`)

// endsWithNumber reports whether want is the last number text holds.
func endsWithNumber(text string, want int) bool {
	found := probeNumber.FindAllString(text, -1)
	return len(found) > 0 && found[len(found)-1] == strconv.Itoa(want)
}

// provider is the provider detail of a failed probe (nil without one), as
// it is recorded.
func (r modelProbeResult) provider() *opencode.ProviderFailure {
	if r.ProviderStatus == 0 && r.ProviderError == "" {
		return nil
	}
	return &opencode.ProviderFailure{Status: r.ProviderStatus, Error: r.ProviderError}
}

// providerText says what the model provider answered a probe that failed
// because of it ("" without detail): the status and OpenCode's error type.
func (r modelProbeResult) providerText() string {
	switch {
	case r.ProviderStatus != 0 && r.ProviderError != "":
		return fmt.Sprintf(" (the model provider answered HTTP %d, %s)", r.ProviderStatus, r.ProviderError)
	case r.ProviderStatus != 0:
		return fmt.Sprintf(" (the model provider answered HTTP %d)", r.ProviderStatus)
	case r.ProviderError != "":
		return fmt.Sprintf(" (OpenCode reported the provider error %s)", r.ProviderError)
	}
	return ""
}

// probeTools adds the tool check to a verified probe. A model the tools
// cannot be offered to is named without a call. A model of an OpenCode
// configuration file is asked to read a file: how such a model and its
// server handle tool calls is known only by trying. A process that could not
// be confirmed stopped fails the probe as any message does.
func probeTools(ctx context.Context, cfg opencode.Config, r *modelProbeResult) {
	if reason, rule := cfg.ToolSessions(r.Version); reason != "" {
		r.ToolCheck = &modelToolCheck{Status: toolCheckUnsupported, Reason: reason, Rule: rule}
		return
	}
	if !cfg.ProbesTools() {
		return
	}
	server, err := stagetools.Serve(ctx, stagetools.NewReadSet(probeFile{}))
	if err != nil {
		r.ToolCheck = &modelToolCheck{Status: toolCheckNotChecked, Reason: opencode.ReasonExplorationUnavailable}
		return
	}
	reply := probeMessage(ctx, cfg, opencode.Message{Text: probeToolText, Server: server, ServerBytes: probeServerBytes}, 42)
	check := &modelToolCheck{Reason: reply.Reason, ToolCalls: len(server.Close())}
	switch {
	case reply.Cleanup == executor.CleanupUncertain:
		r.Verified, r.Reason, r.Cleanup, r.Stage = false, "recovery_required", executor.CleanupUncertain, probeStageRequest
		return
	case ctx.Err() != nil:
		check.Status, check.Reason = toolCheckNotChecked, "cancelled"
	case reply.Reason == "workspace_unreachable" && reply.Cleanup == executor.CleanupNotStarted:
		check.Status = toolCheckNotChecked
	case check.ToolCalls == 0 && (reply.Reason == "" || reply.Reason == "model_output_invalid"):
		check.Status, check.Reason = toolCheckNoCall, ""
	case reply.Reason != "":
		check.Status = toolCheckFailed
	default:
		check.Status = toolCheckVerified
	}
	r.ToolCheck = check
}

// toolsChecked is whether the probe settled the model's tool use: true with
// nothing to check, or with a conclusive check.
func (r modelProbeResult) toolsChecked() bool {
	return r.ToolCheck == nil || r.ToolCheck.Status != toolCheckNotChecked
}

func probeStage(reply opencode.Reply) string {
	switch reply.Reason {
	case "model_not_configured", opencode.ReasonConfigurationUnusable, opencode.ReasonModelNameInvalid:
		return probeStageConfig
	case opencode.ReasonCompatibilityUnsupported:
		return probeStageOpenCode
	case opencode.ReasonCredentialUnavailable:
		return probeStageCredential
	case "opencode_version_unsupported", opencode.ReasonVersionTimeout, opencode.ReasonSystemConfigPresent, opencode.ReasonInvalidShare, opencode.ReasonSessionUnsupported:
		return probeStageOpenCode
	case "model_output_invalid", "model_output_incomplete", opencode.ReasonAnswerEmpty, opencode.ReasonStepOutputCap, "policy_blocked":
		if reply.Version != "" {
			return probeStageOutput
		}
	}
	if reply.Version == "" {
		// The probe did not obtain an OpenCode version.
		return probeStageOpenCode
	}
	return probeStageRequest
}

// probeHints explain a failed probe in one line.
var probeHints = map[string]string{
	"model_not_configured":                  "no model is set: give the OpenCode path and PROVIDER/MODEL",
	opencode.ReasonConfigurationUnusable:    "the OpenCode path, PROVIDER/MODEL, configuration file, settings or timeout is not usable",
	opencode.ReasonModelNameInvalid:         "the model must be PROVIDER/MODEL: a lowercase provider, then a model name of letters, digits and . _ : @ + / - with single spaces inside it (no leading or trailing space, no other whitespace)",
	opencode.ReasonCompatibilityUnsupported: "the model entry of the OpenCode 2.x configuration file has a compatibility setting this OpenCode release cannot apply (only 2.x does; 1.x carries maxTokensField max_tokens, streamUsage and reasoningField): use an OpenCode 2.x executable or remove the setting",
	opencode.ReasonCredentialUnavailable:    "the API key file is missing, readable by others (needs mode 0600) or has no key for this provider",
	"opencode_version_unsupported":          "the executable did not answer --version like an OpenCode release",
	opencode.ReasonVersionTimeout:           "OpenCode did not answer --version within its startup limit",
	opencode.ReasonAuthFailed:               "the provider rejected the API key",
	opencode.ReasonModelNotFound:            "the provider does not serve this model (check agent.model.name)",
	"model_rate_limited":                    "the provider's rate or usage limit was reached",
	"model_timeout":                         "no answer within the per-call timeout (agent.model.timeout_seconds)",
	"model_unavailable":                     "OpenCode or the provider failed (network, endpoint or provider error)",
	"model_output_invalid":                  "the model answered, but not with the right sum",
	opencode.ReasonAnswerEmpty:              "the model ended without an answer",
	opencode.ReasonStepOutputCap:            "the model used its whole output limit before it answered",
	opencode.ReasonStepTimeout:              "the model sent nothing for too long",
	opencode.ReasonSessionUnsupported:       "the analysis holds conversations, which need an OpenCode 2.x executable (agent.model.opencode)",
	opencode.ReasonToolsNotVerified:         "the stages a model does need tool calls: use an OpenAI or Anthropic key, or an OpenCode configuration file whose provider package was verified (docs/REVIEW.md#모델-설정)",
	"model_output_incomplete":               "the answer was cut off",
	"workspace_unreachable":                 "no private directory could be made for the request",
	"policy_blocked":                        "the model tried to use a tool",
	opencode.ReasonInvalidShare:             "the login mode home needs an OpenCode 2.x executable (measured with 2.4.5 only), or the account's OpenCode configuration cannot be read as JSON to disable its MCP servers, or the shared directory is not usable",
	opencode.ReasonExplorationUnavailable:   "OpenCode did not offer the platform's tools to the model",
	"recovery_required":                     "the OpenCode process could not be confirmed stopped; its scratch directory is kept",
	"cancelled":                             "the probe was interrupted",
	"invalid_review_input":                  "internal error: probe input rejected",
	"invalid_review_role":                   "internal error: probe role rejected",
}

func init() {
	probeHints[opencode.ReasonSystemConfigPresent] = systemConfigHint
}

// systemConfigHint is what the operator can do about a system-wide OpenCode
// configuration the call would not be safe under.
var systemConfigHint = "a system-wide OpenCode configuration (" + strings.Join(opencode.SystemConfigDirs(runtime.GOOS, os.Getenv("ProgramData")), " or ") +
	") holds files that OpenCode 2.x applies over CODEYE's tool block, so no call is made: remove or move it, or set agent.model.opencode to an OpenCode 1.19.x executable"

// sharedLogin is the login mode of a call that uses the service account's
// OpenCode login, "" otherwise.
func sharedLogin(cfg opencode.Config) string {
	if cfg.Shared() {
		return cfg.Login
	}
	return ""
}

// loginNote says, in one line, what the probe used of the service account's
// OpenCode.
func (r modelProbeResult) loginNote() string {
	switch r.Login {
	case executor.LoginStore:
		return "model probe: OpenCode login: store - the login OpenCode keeps in the service account's data directory is used; CODEYE passes no key, and OpenCode writes its own records there\n"
	case executor.LoginHome:
		return "model probe: OpenCode login: home - the service account's own OpenCode home is used, with its configuration, plugins and MCP servers; CODEYE passes no key, and OpenCode writes its own records there\n"
	}
	return ""
}

// hint is the one-line explanation of a failed probe's reason. A rejected
// login of a shared mode is the account's own OpenCode login, which CODEYE
// cannot renew.
func (r modelProbeResult) hint() string {
	if r.Login != "" && r.Reason == opencode.ReasonAuthFailed {
		return "the provider rejected the login: the OpenCode login of the service account may have expired - log in again with OpenCode on the service machine (as the service account)"
	}
	return probeHints[r.Reason]
}

// text is the human form of r.
func (r modelProbeResult) text() string {
	var b strings.Builder
	version := r.Version
	switch {
	case version == "":
		version = "unknown version"
	case !r.VersionTested:
		version += " (not a tested release: " + opencode.TestedVersionList() + "; results are marked opencode_version_untested)"
	}
	fmt.Fprintf(&b, "model probe: provider %s, model %s, OpenCode %s\n", r.Provider, r.Model, version)
	b.WriteString(r.loginNote())
	if r.Effort != "" {
		fmt.Fprintf(&b, "model settings: effort %s\n", r.Effort)
	}
	if r.Verified {
		b.WriteString("model probe: OK - the model answered the test request correctly\n")
		b.WriteString(r.toolCheckText())
		return b.String()
	}
	hint := r.hint()
	if hint == "" {
		hint = "see docs/REVIEW.md#실패와-task-결과"
	}
	fmt.Fprintf(&b, "model probe: FAILED at %s: %s%s - %s\n", r.Stage, r.Reason, r.providerText(), hint)
	b.WriteString("model probe: an analysis still runs its tools; the stages a model does are reported as not done with this reason\n")
	return b.String()
}

// toolCheckText is what the operator is told of the tool check ("" without
// one).
func (r modelProbeResult) toolCheckText() string {
	c := r.ToolCheck
	if c == nil {
		return ""
	}
	hint := probeHints[c.Reason]
	if hint == "" {
		hint = "see docs/REVIEW.md#실패와-task-결과"
	}
	switch c.Status {
	case toolCheckVerified:
		return fmt.Sprintf("model probe: tools OK - the model read a file with the platform's tool (%d tool calls) and answered after it\n", c.ToolCalls)
	case toolCheckNoCall:
		return "model probe: tools NOT CONFIRMED - the model answered without calling the platform's tool; the stages a model does need tool calls, so use a model that makes them\n"
	case toolCheckNotChecked:
		return "model probe: tools NOT CHECKED - the check did not finish (" + c.Reason + "); run codeye model probe again to check it\n"
	case toolCheckUnsupported:
		rule := c.Rule
		if rule == "" {
			rule = hint
		}
		return "model probe: tools NOT AVAILABLE (" + c.Reason + ") - " + rule + "; the stages a model does are reported as not done with this reason\n"
	}
	return fmt.Sprintf("model probe: tools FAILED: %s - %s; the stages a model does fail the same way\n", c.Reason, hint)
}

// model probe is an explicit live request. doctor stays local and does not
// consume the model quota. With --executable/--model it probes exactly that
// configuration; otherwise the service configuration's model (as codeye
// start passes it to the agent).
func modelCommand(ctx context.Context, args []string, out, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "probe" {
		fmt.Fprintln(stderr, "expected model probe [--config PATH] or model probe --executable PATH --model PROVIDER/MODEL [--opencode-config-file PATH] [--credential-file PATH | --opencode-login store|home [--opencode-data-dir PATH]]")
		return 2
	}
	flags := flag.NewFlagSet("model probe", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var cfg opencode.Config
	var configPath string
	var asJSON bool
	// The service configuration's model and layout, when that is what is
	// probed: its outcome is recorded, so that codeye up and the setup screen
	// show it.
	var recordModel *instance.ResolvedModel
	var recordLayout instance.Layout
	flags.StringVar(&cfg.Executable, "executable", "", "")
	flags.StringVar(&cfg.Model, "model", "", "")
	flags.StringVar(&cfg.CredentialFile, "credential-file", "", "")
	flags.StringVar(&cfg.ConfigFile, "opencode-config-file", "", "")
	flags.StringVar(&cfg.Login, "opencode-login", "", "")
	flags.StringVar(&cfg.DataDir, "opencode-data-dir", "", "")
	flags.DurationVar(&cfg.Timeout, "timeout", 0, "")
	flags.StringVar(&configPath, "config", "", "")
	flags.BoolVar(&asJSON, "json", false, "")
	flagsDefined(flags)
	retired := defineRetired(flags, retiredProbeFlags)
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "invalid model probe options")
		return 2
	}
	if line := retired.text(); line != "" {
		fmt.Fprintln(stderr, "model probe:", line)
	}
	explicit := cfg.Executable != "" || cfg.Model != "" || cfg.CredentialFile != "" || cfg.ConfigFile != ""
	switch {
	case explicit && (cfg.Executable == "" || cfg.Model == "" || configPath != ""):
		fmt.Fprintln(stderr, "model probe needs both --executable and --model (or neither, to probe the service configuration)")
		return 2
	case !explicit:
		pcfg, layout, ok := loadInstanceConfig("model probe", configArgs(configPath), stderr, nil)
		if !ok {
			return 2
		}
		m, err := instance.ResolveModel(pcfg, layout, instanceModelEnv())
		if err != nil {
			fmt.Fprintln(stderr, "model not configured:", err)
			return 1
		}
		if m == nil {
			fmt.Fprintln(stderr, "no model configured: set OPENAI_API_KEY (or ANTHROPIC_API_KEY, OPENCODE_API_KEY) and run codeye up, or set agent.model")
			if note := instanceModelEnv().OpenCodeStoreNote(); note != "" {
				fmt.Fprintln(stderr, "model:", note)
			}
			return 1
		}
		if m.Notice != "" {
			fmt.Fprintln(stderr, "model:", m.Notice)
		}
		if m.OpenCodeCopy.Unused {
			fmt.Fprintf(stderr, "model: the service's OpenCode copy is not used (%s); probing %s - `codeye up --refresh-opencode` takes a new copy\n", m.OpenCodeCopy.Why, m.OpenCode)
		}
		recordModel, recordLayout = m, layout
		timeout := cfg.Timeout
		cfg = m.Caller()
		if timeout != 0 {
			cfg.Timeout = timeout
		}
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = opencode.DefaultTimeout
	}
	if explicit {
		if !executor.ValidLogin(cfg.Login) || (cfg.DataDir != "" && cfg.Login != executor.LoginStore) || (cfg.Shared() && cfg.CredentialFile != "") {
			fmt.Fprintln(stderr, "--opencode-login must be managed, store or home; --opencode-data-dir goes with store; a shared login does not go with --credential-file")
			return 2
		}
		switch cfg.Login {
		case executor.LoginStore:
			if cfg.DataDir == "" {
				cfg.DataDir = instanceModelEnv().OpenCodeDataHome()
			}
		case executor.LoginHome:
			cfg.AccountHome = instanceModelEnv().Home
		}
	}
	if explicit && cfg.ConfigFile != "" {
		if !filepath.IsAbs(cfg.ConfigFile) {
			fmt.Fprintln(stderr, "--opencode-config-file must be an absolute path")
			return 2
		}
		cfg.NativeHome = instanceModelEnv().Home
	}
	r := probeModel(ctx, cfg)
	if recordModel != nil && r.Reason != "cancelled" {
		if err := instance.RecordModelProbeWith(recordLayout, recordModel.ProbeFingerprint(), r.Verified, r.Reason, r.toolsChecked(), r.provider()); err != nil {
			fmt.Fprintln(stderr, "model: cannot record the probe result:", err)
		}
	}
	if asJSON {
		if err := json.NewEncoder(out).Encode(r); err != nil {
			return 1
		}
	} else {
		fmt.Fprint(out, r.text())
	}
	if !r.Verified {
		return 1
	}
	return 0
}

func configArgs(path string) []string {
	if path == "" {
		return nil
	}
	return []string{"--config", path}
}
