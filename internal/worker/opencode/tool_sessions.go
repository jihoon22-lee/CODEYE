package opencode

import (
	"fmt"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Reasons a node cannot hold sessions whose model uses the platform's tools
// (Config.ToolSessions).
const (
	// ReasonToolsUnsupported: OpenCode 1.x, whose sessions cannot be
	// continued.
	ReasonToolsUnsupported = "model_tools_opencode_unsupported"
	// ReasonToolsVersionUnknown: the worker does not know the node's
	// OpenCode release.
	ReasonToolsVersionUnknown = "model_tools_opencode_unknown"
	// ReasonToolsNotVerified: tool calls of the model's provider were not
	// verified.
	ReasonToolsNotVerified = "model_tools_not_verified"
)

// ToolSessions says whether a session message can offer tools with cfg on a
// node whose OpenCode answered version ("" when it is not known): reason is
// "" when it can, and otherwise what is missing, with the rule that refused
// it. It runs nothing; it is the rules a message applies when it is sent.
func (cfg Config) ToolSessions(version string) (reason, rule string) {
	if cfg.Model == "" && cfg.ConfigFile == "" {
		return ReasonNotConfigured, ""
	}
	if err := cfg.ValidSettings(); err != nil {
		return ReasonConfigurationUnusable, err.Error()
	}
	if version == "" {
		return ReasonToolsVersionUnknown, ""
	}
	if releaseMajor(version) < serverGeneration {
		return ReasonToolsUnsupported, fmt.Sprintf("OpenCode %s, %d.x is needed", version, serverGeneration)
	}
	if cfg.homeWithoutTools() {
		return ReasonToolsNotVerified, "tool calls of the account's provider were not verified"
	}
	p, why := cfg.provider()
	if why != "" {
		return why, ""
	}
	if rule := cfg.toolsRefused(p); rule != "" {
		return ReasonToolsNotVerified, rule
	}
	return "", ""
}

// ValidSettings checks the reasoning effort.
func (cfg Config) ValidSettings() error {
	if cfg.Effort != "" && !domain.ValidModelEffort(cfg.Effort) {
		return fmt.Errorf("effort %q is not one of %s", cfg.Effort, strings.Join(domain.ModelEfforts, ", "))
	}
	return nil
}

// toolsRefused says why the model reached through p cannot be offered the
// platform's tools ("" when it can): tool calls of its provider were not
// verified (executor.ToolCallVerified).
func (cfg Config) toolsRefused(p *executor.ModelProvider) string {
	switch {
	case cfg.ConfigFile != "":
		if p != nil && p.Native != nil && !executor.NativeToolPackage(p.Native.Package) {
			pkg := p.Native.Package
			if pkg == "" {
				pkg = "(none)"
			}
			return fmt.Sprintf("needs a provider package whose tool calls were verified (%s): tool calls of the package %s of the OpenCode configuration file's provider were not verified", strings.Join(executor.NativeToolPackages, ", "), pkg)
		}
	case cfg.Login == executor.LoginHome:
		// The account's own provider is judged by homeWithoutTools.
		return ""
	case cfg.Login == executor.LoginStore:
		// Only OpenAI and Anthropic through the data directory's login were
		// verified (their wire is the key file's).
		if !executor.ToolCallVerified(p) {
			return "a model of an OpenCode login can be offered tools only as an OpenAI or Anthropic provider of the store login, or through an OpenCode configuration file (agent.model.config_file)"
		}
	case cfg.Provider() != "openai" && cfg.Provider() != "anthropic":
		return fmt.Sprintf("needs an OpenAI or Anthropic credential: tool calls of the provider %q were not verified", cfg.Provider())
	case cfg.CredentialFile == "":
		return "needs an OpenAI or Anthropic credential"
	case !executor.ToolCallVerified(p):
		return "needs an OpenAI or Anthropic credential: tool calls of an OpenAI-compatible endpoint were not verified"
	}
	if !cfg.Shared() && !executor.ToolCallVerified(p) {
		return "tool calls of the model's provider were not verified"
	}
	return ""
}

// ProbesTools reports whether the check of a new connection asks the model to
// use a platform tool: a model of an OpenCode configuration file, whose
// server's handling of tool calls is known only by trying. The providers
// reached with a key had their tool calls verified.
func (cfg Config) ProbesTools() bool { return cfg.ConfigFile != "" }
