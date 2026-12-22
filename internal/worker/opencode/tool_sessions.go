package opencode

import (
	"fmt"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Reasons a node cannot hold sessions whose model uses the platform's tools
// (Config.ToolSessions).
const (
	// ReasonToolsUnsupported: OpenCode 1.x, whose sessions were not
	// verified.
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
	if cfg.homeWithoutDirectReading() {
		return ReasonToolsNotVerified, "tool calls of the account's provider were not verified"
	}
	p, why := cfg.provider(true)
	if why != "" {
		return why, ""
	}
	if err := cfg.exploreSettingsError(SessionRoleStage, p, true); err != nil {
		return ReasonToolsNotVerified, err.Error()
	}
	if !cfg.Shared() && !executor.ToolCallVerifiedOn(p, true) {
		return ReasonToolsNotVerified, "tool calls of the model's provider were not verified"
	}
	return "", ""
}

// ProbesTools reports whether the check of a new connection asks the model to
// use a platform tool: a model of an OpenCode configuration file, whose
// server's handling of tool calls is known only by trying. The providers
// reached with a key had their tool calls verified.
func (cfg Config) ProbesTools() bool { return cfg.ConfigFile != "" }
