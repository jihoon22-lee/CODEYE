package executor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/jihoon22-lee/CODEYE/internal/jsonc"
)

// HomeAgent is the agent a home-login call runs as (`--agent`). The account's
// own OpenCode configuration is read in that mode and may give the built-in
// agents (build, plan, ...) permissive permissions or tools that the call's
// global deny does not override, so the call defines an agent of its own with
// nothing allowed (only the platform's reading tools when the call explores)
// and selects it. OpenCode 2.4.5 offers the model no tool under it.
const HomeAgent = "codeye-review"

// accountConfigNames are the configuration files of the account's OpenCode
// directory (~/.config/opencode) that OpenCode 2.4.5 loads: both are read when
// both exist. config.json and ~/.opencode/opencode.json were not loaded.
var accountConfigNames = []string{"opencode.json", "opencode.jsonc"}

// accountMCPServers lists the MCP servers the account's OpenCode
// configuration names, read as data only. OpenCode 2.4.5 reads both
// `mcp.<name>` and `mcp.servers.<name>`, and a flat server may itself be
// named "servers" (it then has a type of its own), so every key of mcp is a
// name and so is every object under mcp.servers. A file that exists and
// cannot be read as JSON makes the list unknowable, which refuses the call.
func accountMCPServers(home string) ([]string, error) {
	seen := map[string]bool{}
	for _, name := range accountConfigNames {
		raw, err := os.ReadFile(filepath.Join(home, ".config", "opencode", name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		var doc struct {
			MCP map[string]json.RawMessage `json:"mcp"`
		}
		if err := json.Unmarshal(jsonc.StripJSONC(raw), &doc); err != nil {
			return nil, fmt.Errorf("%s is not readable as JSON", name)
		}
		for key, value := range doc.MCP {
			seen[key] = true
			if key != "servers" {
				continue
			}
			var nested map[string]json.RawMessage
			if json.Unmarshal(value, &nested) != nil {
				continue
			}
			for server, entry := range nested {
				var object map[string]json.RawMessage
				if json.Unmarshal(entry, &object) == nil {
					seen[server] = true
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// homeCallProfile adds the dedicated agent, its selection and the disabling
// of the account's MCP servers to the call's profile. A later document that
// names a server with enabled false keeps OpenCode 2.4.5 from starting it
// (measured: a server named only by its enabled flag still started).
func homeCallProfile(content string, explore bool, servers []string) (string, error) {
	var settings map[string]any
	if err := json.Unmarshal([]byte(content), &settings); err != nil {
		return "", err
	}
	permission := map[string]string{"*": "deny"}
	tools := map[string]bool{"*": false}
	if explore {
		permission[ToolServer+"_*"] = "allow"
		tools[ToolServer+"_*"] = true
	}
	settings["agent"] = map[string]any{HomeAgent: map[string]any{
		"mode": "primary", "description": "CODEYE review call", "permission": permission, "tools": tools}}
	settings["default_agent"] = HomeAgent
	mcp, _ := settings["mcp"].(map[string]any)
	if mcp == nil {
		mcp = map[string]any{}
	}
	for _, name := range servers {
		if _, ours := mcp[name]; !ours {
			mcp[name] = map[string]any{"type": "local", "command": []string{"true"}, "enabled": false}
		}
	}
	if len(mcp) > 0 {
		settings["mcp"] = mcp
	}
	data, err := json.Marshal(settings)
	return string(data), err
}

// homeTools reports a home-login call that carries the platform's tools: its
// provider is the account's own, which the adapter has judged (the executor
// cannot know it).
func homeTools(spec Spec) bool {
	return spec.OpenCodeShare != nil && spec.OpenCodeShare.Mode == LoginHome && spec.OpenCodeProvider == nil && spec.OpenCodeServerGeneration
}
