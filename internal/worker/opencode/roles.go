package opencode

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// RoleSetting is the operator's setting for the model calls of one review
// role (agent.model.roles, codeye agent --model-roles;
// docs/REVIEW.md#역할별-모델-설정). A zero field keeps the model-wide value:
// the model, the model-wide effort, the review budget's output cap and the
// call time limit. The session roles (session, recheck) take Effort and
// OutputTokens only.
type RoleSetting struct {
	// Effort is the reasoning effort of the role's calls (domain.ModelEfforts).
	Effort string `json:"effort,omitempty"`
	// Model is PROVIDER/MODEL or a model name of the model's provider; the
	// role's calls use the model's credential, endpoint or relay.
	Model string `json:"model,omitempty"`
	// OutputTokens is the output cap of one call (reasoning and answer),
	// declared as the model's output limit. The answer the request asks for
	// stays sized by the review output budget.
	OutputTokens int `json:"output_tokens,omitempty"`
	// TimeoutSeconds bounds one call of the role (1..1800).
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	// Explore turns the read-only exploration of the role's calls on or off
	// (docs/REVIEW.md#모델-직접-읽기); nil keeps the model-wide switch. Only
	// an exploring role (ExploreRole) may set it.
	Explore *bool `json:"explore,omitempty"`
}

// ExploreRole reports a role whose calls may explore the snapshot: the
// investigations (whole run and module slots) and verify.
func ExploreRole(role string) bool { return role == "investigate" || role == "verify" }

// SettingRole reports a role a setting may name: a model role of the review
// instruction pack (not the live probe), or a session role of the direct
// review path (SessionRole), whose settings are effort and output_tokens
// only (A196). A stage's conversations use the model as it is set: its
// effort for every role and no cap of their own.
func SettingRole(role string) bool {
	return role != "probe" && role != SessionRoleStage && (ReviewRole(role) || SessionRole(role))
}

// LimSettingNotApplied marks records with a call whose effort or output cap
// was set but cannot be carried to the model's provider kind
// (executor.EffortOption; a model that needs no key has no provider entry).
// The call runs without it.
const LimSettingNotApplied = "model_setting_not_applied"

// MaxRoleOutputTokens is the largest output cap a role may set: the review
// budget's largest output (MaxOutputTokens), which is also the evaluation
// relay's largest --max-output-tokens. OpenCode sends at most 32000 output
// tokens on its own; a declared cap above that is carried by setting its
// maximum for the call (executor.OutputTokenMaxEnv), so the configured,
// sent, reserved and priced caps stay one value.
const MaxRoleOutputTokens = MaxOutputTokens

// HighEffortOutputTokens is the output cap of a call at effort xhigh or max
// on a Claude model whose role sets none: the max_tokens Anthropic
// recommends for those efforts. Measured 2026-12-03 (claude-sonnet-5-5,
// real API): investigate calls at xhigh stopped at the 32000 cap with
// 31,000-32,000 tokens of thinking; whether 64000 suffices on project-sized
// inputs is not measured.
const HighEffortOutputTokens = 64000

// LimOutputCapReached marks records with a call the provider stopped at its
// output cap: OpenCode's finish reason length, which its SDK packages give
// for max_tokens and max_output_tokens and, rarer, for the Anthropic stop
// model_context_window_exceeded. The call still ends
// model_output_incomplete; its record names the cap the call declared
// (output_cap) next to its effort.
const LimOutputCapReached = "model_output_cap_reached"

// HighEffort reports an effort whose thinking needs more than OpenCode's
// default output cap: xhigh and max.
func HighEffort(effort string) bool { return effort == "xhigh" || effort == "max" }

// ClaudeModel reports a PROVIDER/MODEL whose model name (its last path
// segment) is a Claude model.
func ClaudeModel(model string) bool {
	_, name, _ := strings.Cut(model, "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return strings.HasPrefix(strings.ToLower(name), "claude-")
}

// HighEffortKind reports a provider kind whose Claude models get
// HighEffortOutputTokens at effort xhigh or max when their role sets no
// cap: the evaluation relay, or a CODEYE key file of the anthropic provider
// that OpenCode's Anthropic package sends (not openai_compatible). Those are
// the kinds known to carry the effort to the Claude model itself
// (executor.EffortOption). The kind is the one the call uses, not the
// provider's name: an operator's OpenCode configuration (native, whose
// limit.output and model id are the operator's) and an OpenAI-compatible
// endpoint (a router) get no default, whatever they are called. The key
// file is read here as each call reads it; an unreadable one is no default
// (the call then fails on its credential anyway).
func (cfg Config) HighEffortKind() bool {
	switch {
	case cfg.RelayFile != "":
		return true
	case cfg.ConfigFile != "" || cfg.CredentialFile == "" || cfg.Provider() != "anthropic":
		return false
	}
	p, err := ReadCredential(cfg.CredentialFile, cfg.Provider())
	return err == nil && !p.OpenAICompatible && p.Native == nil
}

// CallTimeout is the time limit of a call whose role sets none: base, or,
// for a declared output cap above OpenCode's default, the default limit
// scaled with the cap (1200 s for 64000 tokens, where an answer of 64000
// tokens takes about 8 minutes at the measured 136 tokens a second),
// whichever is longer, at most MaxTimeout.
func CallTimeout(base time.Duration, outputCap int) time.Duration {
	if base <= 0 || outputCap <= executor.OpenCodeOutputTokenMax {
		return base
	}
	seconds := (int(DefaultTimeout/time.Second)*outputCap + executor.OpenCodeOutputTokenMax - 1) / executor.OpenCodeOutputTokenMax
	return min(max(base, time.Duration(seconds)*time.Second), MaxTimeout)
}

// ReasonSettingsInvalid is the reason configuration surfaces (codeye up and
// start, codeye model probe, GET /admin/opencode) give for effort or role
// settings that break a rule; the SettingsError names the role and rule.
const ReasonSettingsInvalid = "model_settings_invalid"

// SettingsError is a setting of agent.model.effort or agent.model.roles that
// breaks a rule. Role is empty for the model-wide effort; Field is the
// setting (empty for an unknown role).
type SettingsError struct {
	Role, Field, Rule string
}

func (e *SettingsError) Error() string {
	path := e.Field
	if e.Role != "" {
		path = "roles." + e.Role
		if e.Field != "" {
			path += "." + e.Field
		}
	}
	return path + " " + e.Rule
}

// ValidRoleSettings checks the form of the settings: a known effort, known
// roles and the per-call limits. The model of a role is checked against the
// model itself by Config.ValidSettings. An error is a *SettingsError.
func ValidRoleSettings(effort string, roles map[string]RoleSetting) error {
	if effort != "" && !domain.ValidModelEffort(effort) {
		return &SettingsError{Field: "effort", Rule: fmt.Sprintf("%q is not one of %s", effort, strings.Join(domain.ModelEfforts, ", "))}
	}
	names := make([]string, 0, len(roles))
	for role := range roles {
		names = append(names, role)
	}
	sort.Strings(names)
	for _, role := range names {
		r := roles[role]
		bad := func(field, rule string, args ...any) error {
			return &SettingsError{Role: role, Field: field, Rule: fmt.Sprintf(rule, args...)}
		}
		switch {
		case !SettingRole(role):
			return bad("", "is not a review role")
		case r.Effort != "" && !domain.ValidModelEffort(r.Effort):
			return bad("effort", "%q is not one of %s", r.Effort, strings.Join(domain.ModelEfforts, ", "))
		case r.Model != "" && !executor.ValidOpenCodeModel(r.Model) && (strings.Contains(r.Model, "/") || !executor.ValidOpenCodeModel("p/"+r.Model)):
			return bad("model", "must be PROVIDER/MODEL or a model name (single spaces only inside the model name, and no text shaped like a key or token)")
		case r.OutputTokens != 0 && (r.OutputTokens < MinOutputTokens || r.OutputTokens > MaxRoleOutputTokens):
			return bad("output_tokens", "must be between %d and %d", MinOutputTokens, MaxRoleOutputTokens)
		case r.TimeoutSeconds < 0 || time.Duration(r.TimeoutSeconds)*time.Second > MaxTimeout:
			return bad("timeout_seconds", "must be 1..%d (0 = the model's)", int(MaxTimeout/time.Second))
		case r.Explore != nil && !ExploreRole(role):
			return bad("explore", "is only for the roles investigate and verify")
		case r.Model != "" && SessionRole(role):
			// The review path's choice and both holds of an attempt are the
			// model's: a session role uses the model itself.
			return bad("model", "is not for the session roles session and recheck: their messages use the model itself (effort and output_tokens only)")
		case r.TimeoutSeconds != 0 && SessionRole(role):
			// Every session message carries its own time limit, which
			// replaces the role's call limit.
			return bad("timeout_seconds", "is not for the session roles session and recheck: each session message has its own time limit (effort and output_tokens only)")
		}
	}
	return nil
}

// ValidExploreBudget checks the exploration budget (agent.model.explore_budget).
func ValidExploreBudget(b explore.Budget) error {
	if field, rule := b.Validate(); field != "" {
		return &SettingsError{Field: "explore_budget." + field, Rule: rule}
	}
	return nil
}

// Explores reports whether a call of role explores: the role's switch, else
// the model-wide one, for an exploring role only. The live probe's tool
// round trip (ProbeExploration) is allowed whenever a role explores; no
// review role is affected.
func (cfg Config) Explores(role string) bool {
	return cfg.exploresConfigured(role) && !cfg.homeWithoutDirectReading()
}

// exploresConfigured is the setting alone: whether the configuration asks
// the role to explore.
func (cfg Config) exploresConfigured(role string) bool {
	if role == "probe" {
		return cfg.exploresConfigured("investigate") || cfg.exploresConfigured("verify")
	}
	if !ExploreRole(role) {
		return false
	}
	if r, ok := cfg.Roles[role]; ok && r.Explore != nil {
		return *r.Explore
	}
	return cfg.Explore
}

// ExplorationBudget is the budget of one exploring call, defaults filled.
func (cfg Config) ExplorationBudget() explore.Budget { return cfg.ExploreBudget.Resolved() }

// Exploration reports whether a call of role explores and the budget of
// such a call (review.Caller). A Config is one attempt's configuration
// already, so the attempt's scratch directory does not change the answer.
func (cfg Config) Exploration(_, role string) (bool, explore.Budget) {
	return cfg.Explores(role), cfg.ExplorationBudget()
}

// exploring reports whether any role explores.
func (cfg Config) exploring() bool { return cfg.Explores("investigate") || cfg.Explores("verify") }

// homeWithoutDirectReading is a home-login call whose provider is not one
// whose tool calls were verified (see homeDirectReading): it runs without
// direct reading and the reply says so (Reply.DirectReadingOff).
func (cfg Config) homeWithoutDirectReading() bool {
	return cfg.Login == executor.LoginHome && !cfg.homeDirectReading()
}

// exploreSettingsError is the settings error of an exploring role whose
// calls cannot explore: through the evaluation relay of a gpt model, or a
// relay whose descriptor declares neither the Messages front nor a
// self-served model's tool front (the plain chat completions front carries
// no tool round trips), or a provider
// kind whose tool calls were not verified (executor.ToolCallVerifiedOn; a
// model that needs no key, a native configuration whose package is none of
// executor.NativeToolPackages). p is the call's provider when known. The
// OpenCode generation is not known here: a native configuration is also
// refused on OpenCode 1.x once the call has asked for its version.
func (cfg Config) exploreSettingsError(role string, p *executor.ModelProvider, known bool) error {
	bad := func(rule string) error { return &SettingsError{Role: settingsRole(role), Field: "explore", Rule: rule} }
	switch {
	case cfg.RelayFile != "" && strings.HasPrefix(cfg.Model, executor.GatewayProvider+"/gpt-"):
		return bad("cannot run through the evaluation relay of " + cfg.Model + ": only a Claude relay carries tool round trips (its Messages front), or the relay of a self-served model (--served-model)")
	case cfg.RelayFile != "" && known && !p.RelayFront() && !p.ChatToolsFront():
		return bad("cannot run through this evaluation relay: its descriptor declares no Messages front or self-served tool front (tool_round_trips: start the relay with --messages-front, or --served-model for a self-served model), and its chat completions front carries no tool round trips")
	case cfg.RelayFile != "":
		return nil
	case cfg.ConfigFile != "":
		pkg, read := "", false
		if known && p != nil && p.Native != nil {
			pkg, read = p.Native.Package, true
		} else if _, selected, err := nativeSelectionIn(cfg.ConfigFile, cfg.Model, cfg.CredentialFile, cfg.Offline, cfg.NativeHome, cfg.NativeConfigDigest, cfg.Shared()); err == nil && selected.Native != nil {
			pkg, read = selected.Native.Package, true
		}
		// A file or key that cannot be read has its own reason when the call
		// reads them; the package is judged only from what was read.
		if read && !executor.NativeToolPackage(pkg) {
			if pkg == "" {
				pkg = "(none)"
			}
			return bad(fmt.Sprintf("needs a provider package whose tool calls were verified (%s): tool calls of the package %s of the OpenCode configuration file's provider were not verified", strings.Join(executor.NativeToolPackages, ", "), pkg))
		}
		return nil
	case cfg.Login == executor.LoginHome:
		// Whether the account's provider is one whose tool calls were
		// verified is judged by Explores (homeDirectReading): a home call
		// that is not never explores.
		return nil
	case cfg.Shared():
		// Without a configuration file only OpenAI and Anthropic through the
		// data directory's login were verified (their wire is the key
		// file's); the account's own OpenCode configuration (home) defines
		// a provider whose package is not known here.
		if cfg.Login == executor.LoginStore && (cfg.Provider() == "openai" || cfg.Provider() == "anthropic") && (!known || executor.ToolCallVerified(p)) {
			return nil
		}
		return bad("a model of an OpenCode login reads directly only as an OpenAI or Anthropic provider of the store login, or through an OpenCode configuration file (agent.model.config_file)")
	case cfg.Provider() != "openai" && cfg.Provider() != "anthropic":
		return bad(fmt.Sprintf("needs an OpenAI or Anthropic credential: tool calls of the provider %q were not verified", cfg.Provider()))
	case cfg.CredentialFile == "":
		return bad("needs an OpenAI or Anthropic credential")
	case known && !executor.ToolCallVerified(p):
		return bad("needs an OpenAI or Anthropic credential: tool calls of an OpenAI-compatible endpoint were not verified")
	}
	return nil
}

// settingsRole is the role a settings error names: the live probe's tool
// round trip is no review role and follows the model-wide switch.
func settingsRole(role string) string {
	if role == "probe" {
		return ""
	}
	return role
}

// RoleModel is the model a role setting names, PROVIDER/MODEL, with model's
// provider when the setting names a bare model.
func RoleModel(model, setting string) string {
	if setting == "" || strings.Contains(setting, "/") {
		return setting
	}
	provider, _, _ := strings.Cut(model, "/")
	return provider + "/" + setting
}

// ValidSettings checks the effort and role settings against the model: a
// role model is a model of the same provider, and through the relay the
// relay's own model (the relay serves one).
func (cfg Config) ValidSettings() error {
	if err := ValidRoleSettings(cfg.Effort, cfg.Roles); err != nil {
		return err
	}
	if err := ValidExploreBudget(cfg.ExploreBudget); err != nil {
		return err
	}
	if !ValidReviewPath(cfg.ReviewPath) {
		return &SettingsError{Field: "review_path", Rule: fmt.Sprintf("must be one of %s, got %q", strings.Join(ReviewPaths, ", "), cfg.ReviewPath)}
	}
	for _, role := range []string{"investigate", "verify"} {
		if cfg.Explores(role) {
			if err := cfg.exploreSettingsError(role, nil, false); err != nil {
				return err
			}
		}
	}
	for role, r := range cfg.Roles {
		if r.Model == "" {
			continue
		}
		m := RoleModel(cfg.Model, r.Model)
		provider, _, _ := strings.Cut(m, "/")
		switch {
		case provider != cfg.Provider():
			return &SettingsError{Role: role, Field: "model", Rule: fmt.Sprintf("%q is not a model of the provider %q (one provider serves every role)", m, cfg.Provider())}
		case cfg.RelayFile != "" && m != cfg.Model:
			return &SettingsError{Role: role, Field: "model", Rule: fmt.Sprintf("%q: the relay serves %s only", m, cfg.Model)}
		}
	}
	return nil
}

// forRole is cfg for one call of role: the role's model, time limit and,
// through the relay, output cap. It also returns the effort to send and
// the output cap a provider entry declares (0: none). A call at effort
// xhigh or max on a Claude model whose role sets no output cap gets
// HighEffortOutputTokens (through the relay, unless the review budget's
// output is larger already); a call whose role sets no time limit gets
// CallTimeout of the cap it declares.
func (cfg Config) forRole(role string) (Config, string, int) {
	r, ok := cfg.Roles[role]
	if !ok || !SettingRole(role) {
		r = RoleSetting{}
	}
	effort := cfg.Effort
	if r.Effort != "" {
		effort = r.Effort
	}
	if r.Model != "" {
		cfg.Model = RoleModel(cfg.Model, r.Model)
	}
	if !SettingRole(role) {
		// The live probe keeps its cap and time limit: its answer is one
		// small object, and its wait is what codeye up and start announce.
		return cfg, effort, 0
	}
	outputCap := r.OutputTokens
	// A session role declares only the cap its setting names: without one
	// its messages keep the model's own limit (A196).
	if outputCap == 0 && !SessionRole(role) && HighEffort(effort) && ClaudeModel(cfg.Model) && cfg.HighEffortKind() {
		if output, _ := cfg.relayLimits(); cfg.RelayFile == "" || output < HighEffortOutputTokens {
			outputCap = HighEffortOutputTokens
		}
	}
	declared := outputCap
	if cfg.RelayFile != "" {
		if outputCap > 0 {
			cfg.OutputTokens = outputCap
		}
		declared, _ = cfg.relayLimits()
	}
	if r.TimeoutSeconds > 0 {
		cfg.Timeout = time.Duration(r.TimeoutSeconds) * time.Second
	} else {
		cfg.Timeout = CallTimeout(cfg.Timeout, declared)
	}
	return cfg, effort, outputCap
}

// RoleLimits are the output cap a call of role declares (0: none, the
// provider's own) and its time limit, as forRole sets them.
func (cfg Config) RoleLimits(role string) (outputCap int, timeout time.Duration) {
	c, _, outputCap := cfg.forRole(role)
	if c.RelayFile != "" {
		outputCap, _ = c.relayLimits()
	}
	return outputCap, c.Timeout
}

// applySettings writes the call's effort and output cap into p when its kind
// can carry them and reports what was written; notApplied is a setting
// that could not be.
func (cfg Config) applySettings(p *executor.ModelProvider, effort string, outputCap int, exploring bool) (sent string, notApplied bool) {
	if p == nil {
		return "", effort != "" || outputCap > 0
	}
	if outputCap > 0 && !p.Relay() {
		withCap := cfg
		withCap.OutputTokens = outputCap
		p.OutputTokens, p.ContextTokens = withCap.relayLimits()
		if exploring {
			// As on the relay's Messages front (provider): OpenCode compacts
			// the conversation once a turn's usage reaches the declared
			// context less the output cap, so an exploring call declares the
			// exploration budget besides the request.
			p.ContextTokens += cfg.ExploreBudget.Resolved().Bytes + frontOverheadTokens
		}
	}
	if effort == "" {
		return "", false
	}
	if executor.EffortOption(p) == "" {
		return "", true
	}
	p.Effort = effort
	return effort, false
}
