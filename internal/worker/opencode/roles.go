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
// call time limit.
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
// instruction pack (not the live probe).
func SettingRole(role string) bool { return role != "probe" && ReviewRole(role) }

// LimSettingNotApplied marks records with a call whose effort or output cap
// was set but cannot be carried to the model's provider kind
// (executor.EffortOption; a model that needs no key has no provider entry).
// The call runs without it.
const LimSettingNotApplied = "model_setting_not_applied"

// MaxRoleOutputTokens is the largest output cap a role may set: OpenCode
// 1.19.6 sends min(declared output limit, 32000) for every model (its
// OUTPUT_TOKEN_MAX, which the managed environment does not raise), so a
// larger setting would be declared, priced and recorded but never sent.
const MaxRoleOutputTokens = 32000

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
			return bad("model", "must be PROVIDER/MODEL or a model name (no spaces)")
		case r.OutputTokens != 0 && (r.OutputTokens < MinOutputTokens || r.OutputTokens > MaxRoleOutputTokens):
			return bad("output_tokens", "must be between %d and %d (OpenCode sends at most %d output tokens)", MinOutputTokens, MaxRoleOutputTokens, MaxRoleOutputTokens)
		case r.TimeoutSeconds < 0 || time.Duration(r.TimeoutSeconds)*time.Second > MaxTimeout:
			return bad("timeout_seconds", "must be 1..%d (0 = the model's)", int(MaxTimeout/time.Second))
		case r.Explore != nil && !ExploreRole(role):
			return bad("explore", "is only for the roles investigate and verify")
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
// the model-wide one, for an exploring role only.
func (cfg Config) Explores(role string) bool {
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

// exploreSettingsError is the settings error of an exploring role whose
// calls cannot explore: through the evaluation relay of a model other than
// a Claude model, or a relay whose descriptor declares no Messages front
// (the chat completions front carries no tool round trips), or a provider
// kind whose tool calls were not verified (executor.ToolCallVerified; a
// model that needs no key, a native configuration). p is the call's
// provider when known.
func (cfg Config) exploreSettingsError(role string, p *executor.ModelProvider, known bool) error {
	bad := func(rule string) error { return &SettingsError{Role: role, Field: "explore", Rule: rule} }
	switch {
	case cfg.RelayFile != "" && !strings.HasPrefix(cfg.Model, executor.GatewayProvider+"/claude-"):
		return bad("cannot run through the evaluation relay of " + cfg.Model + ": only a Claude relay carries tool round trips (its Messages front)")
	case cfg.RelayFile != "" && known && !p.RelayFront():
		return bad("cannot run through this evaluation relay: its descriptor declares no Messages front (tool_round_trips: start the relay with --messages-front), and its chat completions front carries no tool round trips")
	case cfg.RelayFile != "":
		return nil
	case cfg.ConfigFile != "":
		return bad("needs an OpenAI or Anthropic credential: tool calls of a native OpenCode configuration were not verified")
	case cfg.Provider() != "openai" && cfg.Provider() != "anthropic":
		return bad(fmt.Sprintf("needs an OpenAI or Anthropic credential: tool calls of the provider %q were not verified", cfg.Provider()))
	case cfg.CredentialFile == "":
		return bad("needs an OpenAI or Anthropic credential")
	case known && !executor.ToolCallVerified(p):
		return bad("needs an OpenAI or Anthropic credential: tool calls of an OpenAI-compatible endpoint were not verified")
	}
	return nil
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
// the output cap a provider entry declares (0: none).
func (cfg Config) forRole(role string) (Config, string, int) {
	r, ok := cfg.Roles[role]
	if !ok || !SettingRole(role) {
		return cfg, cfg.Effort, 0
	}
	effort := cfg.Effort
	if r.Effort != "" {
		effort = r.Effort
	}
	if r.Model != "" {
		cfg.Model = RoleModel(cfg.Model, r.Model)
	}
	if r.TimeoutSeconds > 0 {
		cfg.Timeout = time.Duration(r.TimeoutSeconds) * time.Second
	}
	if r.OutputTokens > 0 && cfg.RelayFile != "" {
		cfg.OutputTokens = r.OutputTokens
	}
	return cfg, effort, r.OutputTokens
}

// applySettings writes the call's effort and output cap into p when its kind
// can carry them and reports what was written; notApplied is a setting
// that could not be.
func (cfg Config) applySettings(p *executor.ModelProvider, effort string, outputCap int) (sent string, notApplied bool) {
	if p == nil {
		return "", effort != "" || outputCap > 0
	}
	if outputCap > 0 && !p.Relay() {
		withCap := cfg
		withCap.OutputTokens = outputCap
		p.OutputTokens, p.ContextTokens = withCap.relayLimits()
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
