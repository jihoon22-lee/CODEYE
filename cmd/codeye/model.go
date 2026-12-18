package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// Probe stages: where a failed probe stopped.
const (
	probeStageConfig     = "configuration" // no usable executable, model ID or timeout
	probeStageCredential = "credential"    // the credential or relay file
	probeStageOpenCode   = "opencode"      // the executable or its --version answer
	probeStageRequest    = "request"       // the provider request
	probeStageOutput     = "output"        // the reply did not pass the output checks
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
	// Effort and Roles are the configured effort and role settings the
	// review calls use (the probe itself sends the model-wide effort).
	Effort string                          `json:"effort,omitempty"`
	Roles  map[string]opencode.RoleSetting `json:"roles,omitempty"`
	// Explore lists the roles whose calls explore (the plain probe never
	// explores; docs/REVIEW.md#모델-직접-읽기).
	Explore []string `json:"explore,omitempty"`
	// ExploreCheck is the tool round trip of a model of an OpenCode
	// configuration file whose direct reading is on (a second probe call,
	// opencode.Config.ProbeExploration); absent otherwise. It never changes
	// Verified or the exit status.
	ExploreCheck *opencode.ExplorationProbe `json:"explore_check,omitempty"`
	// ReviewOptions lists the review's comparison options turned on
	// (docs/REVIEW.md#조사-분리와-보충-후보).
	ReviewOptions []string `json:"review_options,omitempty"`
	// Recovered names what the client changed to read the probe's answer
	// (opencode.RecoveredTrailingText, opencode.RecoveredClosers). Only the
	// text output shows it; the JSON output and the stored probe are as
	// before.
	Recovered []string `json:"-"`
	// HighEffortKind: the provider kind gives Claude models the default
	// output cap at effort xhigh or max (opencode.Config.HighEffortKind).
	HighEffortKind bool `json:"-"`
}

// exploringRoles are the roles of cfg whose calls explore, in plan order.
func exploringRoles(cfg opencode.Config) []string {
	var out []string
	for _, role := range []string{"investigate", "verify"} {
		if cfg.Explores(role) {
			out = append(out, role)
		}
	}
	return out
}

// probeModel makes one live request with a synthetic input (2 + 3) and
// checks the answer. It is the same call a review task makes.
func probeModel(ctx context.Context, cfg opencode.Config) modelProbeResult {
	r := probeModelPlain(ctx, cfg)
	if r.Verified && cfg.ProbesExploration() {
		probeExploration(ctx, cfg, &r)
	}
	return r
}

// probeModelPlain is the probe without the tool round trip of a model of an
// OpenCode configuration file.
func probeModelPlain(ctx context.Context, cfg opencode.Config) modelProbeResult {
	r := modelProbeResult{Provider: cfg.Provider(), Model: cfg.Model, Effort: cfg.Effort, Login: sharedLogin(cfg), Roles: cfg.Roles, Explore: exploringRoles(cfg),
		ReviewOptions:  cfg.Options.Names(),
		HighEffortKind: cfg.HighEffortKind()}
	dir, err := os.MkdirTemp("", "codeye-model-probe-")
	if err != nil {
		r.Stage, r.Reason, r.Cleanup = probeStageConfig, "workspace_unreachable", executor.CleanupNotStarted
		return r
	}
	// An uncertain run may still own its private scratch directory.
	reply := cfg.Review(ctx, &executor.Executor{}, opencode.Request{Scratch: dir, SnapshotDigest: strings.Repeat("0", 64), Role: "probe",
		Instructions: "Return result.sum as the integer sum of a and b.", Input: json.RawMessage(`{"a":2,"b":3}`)})
	if reply.Cleanup != executor.CleanupUncertain {
		if err := os.RemoveAll(dir); err != nil {
			reply.Reason = "recovery_required"
			reply.Cleanup = executor.CleanupUncertain
		}
	}
	var result struct{ Sum int }
	if reply.Reason == "" && (json.Unmarshal(reply.Output, &result) != nil || result.Sum != 5) {
		reply.Reason = "model_output_invalid"
	}
	if reply.Reason == "" {
		r.Recovered = reply.Recovered
	}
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

// probeExploration adds the tool round trip to a verified probe. A round
// trip that did not finish (the caller's deadline, no scratch directory) is
// reported as not checked; a process that could not be confirmed stopped
// fails the probe as any call does.
func probeExploration(ctx context.Context, cfg opencode.Config, r *modelProbeResult) {
	notChecked := func(reason string) {
		r.ExploreCheck = &opencode.ExplorationProbe{Status: opencode.ProbeExplorationNotChecked, Reason: reason}
	}
	dir, err := os.MkdirTemp("", "codeye-model-probe-")
	if err != nil {
		notChecked("workspace_unreachable")
		return
	}
	check := cfg.ProbeExploration(ctx, &executor.Executor{}, dir)
	if check.Cleanup != executor.CleanupUncertain {
		if err := os.RemoveAll(dir); err != nil {
			check.Cleanup = executor.CleanupUncertain
		}
	}
	if check.Cleanup == executor.CleanupUncertain {
		r.Verified, r.Reason, r.Cleanup, r.Stage = false, "recovery_required", executor.CleanupUncertain, probeStageRequest
		return
	}
	if ctx.Err() != nil {
		notChecked("cancelled")
		return
	}
	r.ExploreCheck = check
}

// exploreChecked is whether the probe settled the direct reading question:
// true with no round trip to make, or with a conclusive one.
func (r modelProbeResult) exploreChecked() bool {
	return r.ExploreCheck == nil || r.ExploreCheck.Status != opencode.ProbeExplorationNotChecked
}

func probeStage(reply opencode.Reply) string {
	switch reply.Reason {
	case "model_not_configured", opencode.ReasonConfigurationUnusable, opencode.ReasonModelNameInvalid:
		return probeStageConfig
	case opencode.ReasonCompatibilityUnsupported:
		return probeStageOpenCode
	case opencode.ReasonCredentialUnavailable, "model_relay_unavailable":
		return probeStageCredential
	case "opencode_version_unsupported", opencode.ReasonVersionTimeout, opencode.ReasonSystemConfigPresent, opencode.ReasonInvalidShare:
		return probeStageOpenCode
	case "model_output_invalid", "model_output_incomplete", "workspace_unreachable", "policy_blocked":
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
	"model_relay_unavailable":               "the relay ready file is missing or does not match the model",
	"opencode_version_unsupported":          "the executable did not answer --version like an OpenCode release",
	opencode.ReasonVersionTimeout:           "OpenCode did not answer --version within its startup limit",
	opencode.ReasonAuthFailed:               "the provider rejected the API key",
	opencode.ReasonModelNotFound:            "the provider does not serve this model (check agent.model.name)",
	"model_rate_limited":                    "the provider's rate or usage limit was reached",
	"model_timeout":                         "no answer within the per-call timeout (agent.model.timeout_seconds)",
	"model_unavailable":                     "OpenCode or the provider failed (network, endpoint or provider error)",
	"model_output_invalid":                  "the model answered, but not with the requested JSON",
	"model_output_incomplete":               "the answer was cut off",
	"workspace_unreachable":                 "the answer did not prove it read the request's workspace file",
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
	if settings := roleSettingsText(r.Model, r.Effort, r.Roles, r.Explore, r.ReviewOptions, r.HighEffortKind); settings != "" {
		fmt.Fprintf(&b, "model settings: %s\n", settings)
	}
	if r.Verified {
		b.WriteString("model probe: OK - the model answered the test request correctly\n")
		if len(r.Recovered) > 0 {
			fmt.Fprintf(&b, "model probe: note - the answer was read after recovery (%s); review calls read such answers the same way and record it\n", strings.Join(r.Recovered, ", "))
		}
		b.WriteString(r.exploreCheckText())
		return b.String()
	}
	hint := r.hint()
	if hint == "" {
		hint = "see docs/REVIEW.md#실패와-task-결과"
	}
	fmt.Fprintf(&b, "model probe: FAILED at %s: %s%s - %s\n", r.Stage, r.Reason, r.providerText(), hint)
	b.WriteString("model probe: analysis still runs; model review is reported as not performed with this reason\n")
	return b.String()
}

// exploreCheckText is what the operator is told about the tool round trip:
// the roles named in the model settings keep their direct reading, and each
// call's record shows what the model did (its tool calls, or none).
func (r modelProbeResult) exploreCheckText() string {
	c := r.ExploreCheck
	if c == nil {
		return ""
	}
	roles := strings.Join(r.Explore, ", ")
	switch c.Status {
	case opencode.ProbeExplorationVerified:
		return fmt.Sprintf("model probe: direct reading OK - the model called the platform's read tool (%d tool calls) and answered after it\n", c.ToolCalls)
	case opencode.ProbeExplorationNoToolCall:
		return "model probe: direct reading NOT CONFIRMED - the model answered without calling any platform tool, so the calls of " + roles +
			" would read nothing: their records show 0 tool calls. Turn direct reading off for this model (agent.model.explore) or use a model that makes tool calls\n"
	case opencode.ProbeExplorationNotChecked:
		return "model probe: direct reading NOT CHECKED - the tool round trip did not finish (" + c.Reason + "); run codeye model probe again to check it\n"
	case opencode.ProbeExplorationUnsupported:
		return "model probe: direct reading NOT AVAILABLE - " + c.Rule + "; the calls of " + roles + " end " + opencode.ReasonSettingsInvalid + " and no review call falls back to reading without tools\n"
	}
	hint := probeHints[c.Reason]
	if hint == "" {
		hint = "see docs/REVIEW.md#실패와-task-결과"
	}
	return fmt.Sprintf("model probe: direct reading FAILED at the tool round trip: %s - %s. The calls of %s fail the same way (no fallback to reading without tools); the plain answer above still works with direct reading off (agent.model.explore)\n", c.Reason, hint, roles)
}

// model probe is an explicit live request. doctor stays local and does not
// consume the model quota. With --executable/--model it probes exactly that
// configuration; otherwise the service configuration's model (as codeye
// start passes it to the agent).
func modelCommand(ctx context.Context, args []string, out, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "probe" {
		fmt.Fprintln(stderr, "expected model probe [--config PATH] or model probe --executable PATH --model PROVIDER/MODEL [--opencode-config-file PATH [--explore]] [--credential-file PATH | --relay-file PATH | --opencode-login store|home [--opencode-data-dir PATH]]")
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
	flags.StringVar(&cfg.RelayFile, "relay-file", "", "")
	flags.StringVar(&cfg.CredentialFile, "credential-file", "", "")
	flags.StringVar(&cfg.ConfigFile, "opencode-config-file", "", "")
	flags.StringVar(&cfg.Login, "opencode-login", "", "")
	flags.StringVar(&cfg.DataDir, "opencode-data-dir", "", "")
	flags.DurationVar(&cfg.Timeout, "timeout", 0, "")
	flags.StringVar(&configPath, "config", "", "")
	flags.BoolVar(&asJSON, "json", false, "")
	flags.BoolVar(&cfg.Explore, "explore", false, "")
	flagsDefined(flags)
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "invalid model probe options")
		return 2
	}
	if cfg.Explore && cfg.Executable == "" {
		fmt.Fprintln(stderr, "--explore goes with --executable and --model; the service configuration's own direct reading is probed as it is set")
		return 2
	}
	explicit := cfg.Executable != "" || cfg.Model != "" || cfg.RelayFile != "" || cfg.CredentialFile != "" || cfg.ConfigFile != ""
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
		var settingsErr *opencode.SettingsError
		if errors.As(err, &settingsErr) {
			fmt.Fprintf(stderr, "model role settings invalid (%s): agent.model.%s\n", opencode.ReasonSettingsInvalid, settingsErr)
			return 1
		}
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
		if !executor.ValidLogin(cfg.Login) || (cfg.DataDir != "" && cfg.Login != executor.LoginStore) || (cfg.Shared() && (cfg.RelayFile != "" || cfg.CredentialFile != "")) {
			fmt.Fprintln(stderr, "--opencode-login must be managed, store or home; --opencode-data-dir goes with store; a shared login is no alternative to --relay-file or --credential-file")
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
		if cfg.RelayFile != "" || !filepath.IsAbs(cfg.ConfigFile) {
			fmt.Fprintln(stderr, "--opencode-config-file must be an absolute path and cannot be used with --relay-file")
			return 2
		}
		cfg.NativeHome = instanceModelEnv().Home
	}
	if explicit && cfg.Explore {
		// The settings are judged as the service judges them, so a model
		// that cannot read directly is named here and not as an unusable
		// model.
		var settingsErr *opencode.SettingsError
		if err := cfg.ValidSettings(); errors.As(err, &settingsErr) {
			fmt.Fprintf(stderr, "model role settings invalid (%s): agent.model.%s\n", opencode.ReasonSettingsInvalid, settingsErr)
			return 1
		}
	}
	r := probeModel(ctx, cfg)
	if recordModel != nil && r.Reason != "cancelled" {
		if err := instance.RecordModelProbeWith(recordLayout, recordModel.ProbeFingerprint(), r.Verified, r.Reason, r.exploreChecked(), r.provider()); err != nil {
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

// roleSettingsText is the effort and role settings in one line, "" without
// any (docs/REVIEW.md#역할별-모델-설정).
// highKind is whether the provider kind gives Claude models the default
// output cap at effort xhigh or max (opencode.Config.HighEffortKind).
func roleSettingsText(model, effort string, roles map[string]opencode.RoleSetting, exploring, options []string, highKind bool) string {
	var parts []string
	if effort != "" {
		parts = append(parts, "effort "+effort)
		switch {
		case opencode.HighEffort(effort) && highKind && opencode.ClaudeModel(model):
			parts[len(parts)-1] += fmt.Sprintf(" (a role without output_tokens: output %d tokens, timeout scaled with it)", opencode.HighEffortOutputTokens)
		case opencode.HighEffort(effort) && opencode.ClaudeModel(model):
			parts[len(parts)-1] += fmt.Sprintf(" (set output_tokens: %d is recommended for it, and this provider gets no default)", opencode.HighEffortOutputTokens)
		}
	}
	if len(exploring) > 0 {
		parts = append(parts, "exploration "+strings.Join(exploring, ", "))
	}
	if len(options) > 0 {
		parts = append(parts, "review options "+strings.Join(options, ", "))
	}
	names := make([]string, 0, len(roles))
	for role := range roles {
		names = append(names, role)
	}
	sort.Strings(names)
	for _, role := range names {
		r := roles[role]
		var fields []string
		if r.Model != "" {
			fields = append(fields, "model "+opencode.RoleModel(model, r.Model))
		}
		if r.Effort != "" {
			fields = append(fields, "effort "+r.Effort)
		}
		roleEffort := effort
		if r.Effort != "" {
			roleEffort = r.Effort
		}
		roleModel := model
		if r.Model != "" {
			roleModel = opencode.RoleModel(model, r.Model)
		}
		high := opencode.HighEffort(roleEffort) && opencode.ClaudeModel(roleModel)
		switch {
		case r.OutputTokens > 0 && high && r.OutputTokens < opencode.HighEffortOutputTokens:
			fields = append(fields, fmt.Sprintf("output %d tokens (below the %d recommended for effort %s: calls may stop at the cap)", r.OutputTokens, opencode.HighEffortOutputTokens, roleEffort))
		case r.OutputTokens > 0:
			fields = append(fields, fmt.Sprintf("output %d tokens", r.OutputTokens))
		case high && r.Effort != "" && highKind:
			fields = append(fields, fmt.Sprintf("output %d tokens (default for effort %s)", opencode.HighEffortOutputTokens, roleEffort))
		case high && r.Effort != "":
			fields = append(fields, fmt.Sprintf("no output_tokens (%d is recommended for effort %s, and this provider gets no default)", opencode.HighEffortOutputTokens, roleEffort))
		}
		if r.TimeoutSeconds > 0 {
			fields = append(fields, fmt.Sprintf("timeout %ds", r.TimeoutSeconds))
		}
		if len(fields) > 0 {
			parts = append(parts, role+": "+strings.Join(fields, ", "))
		}
	}
	return strings.Join(parts, "; ")
}

func configArgs(path string) []string {
	if path == "" {
		return nil
	}
	return []string{"--config", path}
}
