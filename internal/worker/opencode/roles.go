package opencode

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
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
}

// SettingRole reports a role a setting may name: a model role of the review
// instruction pack (not the live probe).
func SettingRole(role string) bool { return role != "probe" && ReviewRole(role) }

// LimSettingNotApplied marks records with a call whose effort or output cap
// was set but cannot be carried to the model's provider kind
// (executor.EffortOption; a model that needs no key has no provider entry).
// The call runs without it.
const LimSettingNotApplied = "model_setting_not_applied"

// ValidRoleSettings checks the form of the settings: a known effort, known
// roles and the per-call limits. The model of a role is checked against the
// model itself by Config.ValidSettings.
func ValidRoleSettings(effort string, roles map[string]RoleSetting) error {
	if effort != "" && !domain.ValidModelEffort(effort) {
		return fmt.Errorf("effort %q is not one of %s", effort, strings.Join(domain.ModelEfforts, ", "))
	}
	names := make([]string, 0, len(roles))
	for role := range roles {
		names = append(names, role)
	}
	sort.Strings(names)
	for _, role := range names {
		r := roles[role]
		switch {
		case !SettingRole(role):
			return fmt.Errorf("roles has an unknown review role %q", role)
		case r.Effort != "" && !domain.ValidModelEffort(r.Effort):
			return fmt.Errorf("roles.%s.effort %q is not one of %s", role, r.Effort, strings.Join(domain.ModelEfforts, ", "))
		case r.Model != "" && !executor.ValidOpenCodeModel(r.Model) && (strings.Contains(r.Model, "/") || !executor.ValidOpenCodeModel("p/"+r.Model)):
			return fmt.Errorf("roles.%s.model must be PROVIDER/MODEL or a model name (no spaces)", role)
		case !ValidOutputTokens(r.OutputTokens):
			return fmt.Errorf("roles.%s.output_tokens must be between %d and %d", role, MinOutputTokens, MaxOutputTokens)
		case r.TimeoutSeconds < 0 || time.Duration(r.TimeoutSeconds)*time.Second > MaxTimeout:
			return fmt.Errorf("roles.%s.timeout_seconds must be 1..%d (0 = the model's)", role, int(MaxTimeout/time.Second))
		}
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
	for role, r := range cfg.Roles {
		if r.Model == "" {
			continue
		}
		m := RoleModel(cfg.Model, r.Model)
		provider, _, _ := strings.Cut(m, "/")
		switch {
		case provider != cfg.Provider():
			return fmt.Errorf("roles.%s.model %q is not a model of the provider %q (one provider serves every role)", role, m, cfg.Provider())
		case cfg.RelayFile != "" && m != cfg.Model:
			return fmt.Errorf("roles.%s.model %q: the relay serves %s only", role, m, cfg.Model)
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
