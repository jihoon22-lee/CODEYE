package executor

import (
	"encoding/json"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/modelid"
)

// MaxOpenCodeModelLength bounds a whole PROVIDER/MODEL identifier.
const MaxOpenCodeModelLength = modelid.MaxLength

// GatewayProvider is the provider ID of the budgeted QA relay; only a relay
// descriptor may use it.
const GatewayProvider = "codeye-gateway"

// ValidOpenCodeModel reports whether id is a PROVIDER/MODEL identifier the
// managed profile accepts (see package modelid for the language).
func ValidOpenCodeModel(id string) bool { return modelid.Valid(id) }

// LocalModelRelay is the operator-launched metered loopback service. Its
// token is a short-lived local capability, never the upstream API key.
type LocalModelRelay struct {
	BaseURL string `json:"base_url"`
	Token   string `json:"token"`
	Model   string `json:"model"`
	// ToolRoundTrips is RelayMessagesFront when the relay serves the
	// Anthropic Messages API at BaseURL (a Claude relay started with
	// --messages-front): every call through it goes there, as built for a
	// direct Anthropic call. "" when it serves chat completions only.
	ToolRoundTrips string `json:"tool_round_trips"`
	// OutputTokens and ContextTokens are the limits the profile declares
	// for the model, set by the adapter from the review budget (never read
	// from the descriptor).
	OutputTokens  int `json:"-"`
	ContextTokens int `json:"-"`
}

// ModelProvider is the one provider of the managed OpenCode profile: the
// credential read at call time and an optional endpoint. The QA relay is the
// instance built by RelayProvider.
type ModelProvider struct {
	// ID is the provider part of the model ID (openai, anthropic, opencode, ...).
	ID string
	// APIKey goes only into OPENCODE_CONFIG_CONTENT and is masked in the
	// recorded command and captured output.
	APIKey string
	// KeyInStore: the key is the one OpenCode keeps itself (its data
	// directory or the account's own configuration), so APIKey is empty and
	// the profile has no apiKey for the provider (a call with
	// Spec.OpenCodeShare only).
	KeyInStore bool
	// BaseURL overrides the provider's endpoint (an http or https URL).
	BaseURL string
	// OpenAICompatible selects OpenCode's OpenAI-compatible (chat
	// completions) provider package, for endpoints that are not one of
	// OpenCode's built-in providers.
	OpenAICompatible bool
	// Native holds the selected provider and model settings projected from
	// an explicit OpenCode configuration file.
	Native *NativeModel
	// Effort is this call's reasoning effort, written into the model's
	// options under EffortOption; "" (and a provider kind without an
	// option) writes nothing.
	Effort string
	// OutputTokens and ContextTokens, when OutputTokens > 0, are this call's
	// output cap and the context declared with it as the model's limits (a
	// native model keeps its own context limit). 0 declares nothing new. The
	// relay's limits are LocalModelRelay's.
	OutputTokens  int
	ContextTokens int
	relay         *LocalModelRelay
	// front selects the relay's Messages front (RelayFrontProvider).
	front bool
	// chatTools selects the tool front of a self-served model's relay
	// (RelayChatToolsProvider).
	chatTools bool
}

// RelayMessagesFront is LocalModelRelay.ToolRoundTrips of a relay that
// serves the Messages front.
const RelayMessagesFront = "messages"

// RelayChatTools is LocalModelRelay.ToolRoundTrips of a relay that serves a
// model the operator serves behind an OpenAI-compatible endpoint
// (--served-model): chat completions that may declare the platform's tools,
// nothing priced.
const RelayChatTools = "chat_tools"

// ChatTools reports whether r declares a self-served model's tool front.
func (r *LocalModelRelay) ChatTools() bool {
	return r != nil && r.ToolRoundTrips == RelayChatTools
}

// MessagesFront reports whether r declares the Messages front for its
// model (a Claude model only: the relay serves it for no other).
func (r *LocalModelRelay) MessagesFront() bool {
	return r != nil && r.ToolRoundTrips == RelayMessagesFront && strings.HasPrefix(r.Model, "claude-")
}

// EffortOption is the model option OpenCode turns into the provider's
// reasoning effort parameter for p, "" for a provider kind whose option was
// not verified (docs/REVIEW.md#역할별-모델-설정). Verified with OpenCode 1.19.6
// against scripts/fake_model_upstream.py: reasoningEffort becomes
// reasoning.effort in a Responses request (@ai-sdk/openai) and
// reasoning_effort in a chat completions request (@ai-sdk/openai-compatible,
// also the relay's); effort becomes output_config.effort in a Messages
// request (@ai-sdk/anthropic).
func EffortOption(p *ModelProvider) string {
	if p == nil {
		return ""
	}
	pkg := ""
	switch {
	case p.front:
		pkg = "@ai-sdk/anthropic"
	case p.relay != nil || p.OpenAICompatible:
		pkg = "@ai-sdk/openai-compatible"
	case p.Native != nil:
		pkg = p.Native.Package
	case p.ID == "openai" || p.ID == "anthropic":
		pkg = "@ai-sdk/" + p.ID
	}
	switch pkg {
	case "@ai-sdk/openai", "@ai-sdk/openai-compatible":
		return "reasoningEffort"
	case "@ai-sdk/anthropic":
		return "effort"
	}
	return ""
}

// ToolEndpoint is the loopback MCP endpoint of the platform's read-only
// tools for one exploring call (internal/worker/explore): an http URL on
// 127.0.0.1 with the path /mcp and the call's bearer token. The token is a
// credential: it goes only into OPENCODE_CONFIG_CONTENT and is masked.
type ToolEndpoint struct {
	URL   string
	Token string
}

// ToolServer is the MCP server name of the platform's tools; OpenCode
// prefixes each tool with it (codeye_read_source).
const ToolServer = "codeye"

func (t *ToolEndpoint) valid() bool {
	u, err := url.Parse(t.URL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || u.Port() == "" ||
		u.Path != "/mcp" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	n, err := strconv.Atoi(u.Port())
	return err == nil && n > 0 && n <= 65535 && len(t.Token) >= 32 && len(t.Token) <= 256 && !strings.ContainsAny(t.Token, " \t\r\n\x00")
}

// ToolCallVerified reports a provider kind whose tool calls through
// OpenCode 1.19.6 were verified against scripts/fake_model_upstream.py
// --tools: a credential of OpenAI (Responses: function_call items and
// function_call_output) or of Anthropic (Messages: tool_use and
// tool_result blocks), the evaluation relay's Messages front (the same
// Anthropic package, through scripts/model_budget_relay.py), and the relay's
// self-served tool front (OpenAI-compatible chat completions with
// tool_calls, verified with OpenCode 2.4.5 against a loopback fake). A model
// of an OpenCode configuration file is verified for OpenCode 2.x only
// (ToolCallVerifiedOn). The relay's plain chat completions front and
// keyless models were not verified and cannot explore.
func ToolCallVerified(p *ModelProvider) bool { return ToolCallVerifiedOn(p, false) }

// NativeToolPackages are the packages of an OpenCode configuration file's
// provider whose tool calls through OpenCode 2.4.5 were verified against
// scripts/fake_model_upstream.py --tools: chat completions with tool_calls
// (@ai-sdk/openai-compatible, a self-served model), Responses
// function_call items (@ai-sdk/openai) and Messages tool_use blocks
// (@ai-sdk/anthropic). Any other package reaches its provider by a wire
// nothing here exercised.
var NativeToolPackages = []string{"@ai-sdk/openai-compatible", "@ai-sdk/openai", "@ai-sdk/anthropic"}

// NativeToolPackage reports a package of NativeToolPackages.
func NativeToolPackage(pkg string) bool { return slices.Contains(NativeToolPackages, pkg) }

// ToolCallVerifiedOn is ToolCallVerified for a call through OpenCode 2.x
// (serverGeneration) or 1.x. A model of an OpenCode configuration file
// qualifies on 2.x only, when its package is one of NativeToolPackages.
func ToolCallVerifiedOn(p *ModelProvider, serverGeneration bool) bool {
	if p != nil && p.Native != nil {
		return serverGeneration && p.relay == nil && NativeToolPackage(p.Native.Package)
	}
	if p != nil && p.chatTools {
		return p.relay.ChatTools()
	}
	if p != nil && p.front {
		return p.relay.MessagesFront()
	}
	return p != nil && p.relay == nil && !p.OpenAICompatible && p.Native == nil && (p.ID == "openai" || p.ID == "anthropic")
}

// callModel adds p's effort and output cap to a model entry of the profile.
func callModel(entry map[string]any, p *ModelProvider) map[string]any {
	if key := EffortOption(p); key != "" && p.Effort != "" {
		entry["options"] = map[string]any{key: p.Effort}
	}
	if p.OutputTokens > 0 && p.relay == nil {
		limit := map[string]int{"context": p.ContextTokens}
		if old, ok := entry["limit"].(map[string]int); ok {
			for key, value := range old {
				limit[key] = value
			}
		}
		limit["output"] = p.OutputTokens
		entry["limit"] = limit
	}
	return entry
}

// NativeModel carries the subset of OpenCode settings used by the managed
// adapter. It does not carry instructions, plugins or local module paths.
type NativeModel struct {
	Package      string
	ID           string
	Name         string
	Limit        map[string]int
	Headers      map[string]string
	Timeouts     map[string]any
	IncludeUsage *bool
	// Compatibility holds the compatibility settings of an OpenCode 2.x
	// configuration entry (provider and model level merged, model winning),
	// validated by the reader: only the keys of NativeCompatibilityKeys,
	// with a string or boolean each. Empty for a 1.x configuration entry.
	// OpenCode 2.x applies them from a `providers` entry; OpenCode 1.x has
	// no such setting, so NativeCompatibilityIssue says which of them it can
	// carry and which make the call impossible.
	Compatibility map[string]any
}

// NativeCompatibilityKeys are the compatibility settings of an OpenCode 2.x
// provider or model entry that the managed profile carries, with their
// value kind: "bool", or the allowed strings. reasoningField takes any
// field name.
var NativeCompatibilityKeys = map[string][]string{
	"reasoningField": {"string"}, "requireReasoning": {"bool"}, "maxTokensField": {"max_completion_tokens", "max_tokens"},
	"requireFinishReason": {"bool"}, "requireAssistantAfterTool": {"bool"}, "supportsPromptCacheKey": {"bool"},
	"streamUsage": {"bool"}, "cacheFormat": {"anthropic", "alibaba"}, "requireSignature": {"bool"},
	"supportsThinkingBlockBinding": {"bool"}, "supportsEffortUpdates": {"bool"}, "supportsSystemUpdates": {"bool"},
	"mediaInput": {"assets", "state", "root"},
}

// NativeCompatibilityIssue names the first compatibility setting of p's
// native model that the OpenCode generation cannot apply, "" when all can
// be. OpenCode 2.x (serverGeneration) applies every setting. OpenCode 1.x
// always sends the output cap as max_tokens and takes the stream usage
// option from the provider's includeUsage, and reads a reasoning field by
// its own names only on the response, which changes no request of a call
// without tools; every other setting would change what the model server is
// sent, so a call is not made without it.
func NativeCompatibilityIssue(p *ModelProvider, serverGeneration bool) string {
	if p == nil || p.Native == nil || serverGeneration {
		return ""
	}
	keys := make([]string, 0, len(p.Native.Compatibility))
	for key := range p.Native.Compatibility {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		switch key {
		case "reasoningField", "streamUsage":
		case "maxTokensField":
			if p.Native.Compatibility[key] != "max_tokens" {
				return key
			}
		default:
			return key
		}
	}
	return ""
}

// RelayProvider is the QA relay as a model provider.
func RelayProvider(r *LocalModelRelay) *ModelProvider {
	return &ModelProvider{ID: GatewayProvider, APIKey: r.Token, BaseURL: r.BaseURL, OpenAICompatible: true, relay: r}
}

// RelayFrontProvider is the QA relay's Messages front as a model provider:
// OpenCode's Anthropic package against the relay, for every call through a
// relay that declares the front.
func RelayFrontProvider(r *LocalModelRelay) *ModelProvider {
	return &ModelProvider{ID: GatewayProvider, APIKey: r.Token, BaseURL: r.BaseURL, relay: r, front: true}
}

// RelayChatToolsProvider is the tool front of a self-served model's relay as
// a model provider: OpenCode's OpenAI-compatible package against the relay,
// with the platform's tools declared when the call explores.
func RelayChatToolsProvider(r *LocalModelRelay) *ModelProvider {
	return &ModelProvider{ID: GatewayProvider, APIKey: r.Token, BaseURL: r.BaseURL, OpenAICompatible: true, relay: r, chatTools: true}
}

// ChatToolsFront reports whether p is the tool front of a self-served model's relay.
func (p *ModelProvider) ChatToolsFront() bool { return p != nil && p.relay != nil && p.chatTools }

// Relay reports whether p is the QA relay (any front).
func (p *ModelProvider) Relay() bool { return p != nil && p.relay != nil }

// RelayFront reports whether p is the QA relay's Messages front.
func (p *ModelProvider) RelayFront() bool { return p.Relay() && p.front }

// MeteredModel reports whether the budget relay accepts this upstream model
// (scripts/model_budget_relay.py ALLOWED_MODELS: its OpenAI and Anthropic
// models).
func MeteredModel(id string) bool {
	switch id {
	case "gpt-6.2-sol", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-luna", "claude-opus-5-5", "claude-sonnet-5-5":
		return true
	}
	return false
}

// validModel: the metered relay serves the models of MeteredModel; a
// self-served model's relay serves any model name that is no metered one.
func (r *LocalModelRelay) validModel() bool {
	if r.ToolRoundTrips == RelayChatTools {
		return !MeteredModel(r.Model) && ValidOpenCodeModel(GatewayProvider+"/"+r.Model)
	}
	return MeteredModel(r.Model)
}

// Valid reports whether r is a relay descriptor the profile accepts for the
// model name (PROVIDER/MODEL).
func (r *LocalModelRelay) Valid(name string) bool { return r != nil && r.valid(name) }

func (r *LocalModelRelay) valid(name string) bool {
	u, err := url.Parse(r.BaseURL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil ||
		u.Port() == "" || u.Path != "/v1" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	n, err := strconv.Atoi(u.Port())
	switch r.ToolRoundTrips {
	case "", RelayMessagesFront, RelayChatTools:
	default:
		return false
	}
	return err == nil && n > 0 && n <= 65535 && r.validModel() &&
		name == GatewayProvider+"/"+r.Model && len(r.Token) >= 32 && len(r.Token) <= 256 && !strings.ContainsAny(r.Token, "\r\n\x00")
}

// validOpenCode checks the model ID and the provider it is sent through.
func validOpenCode(name string, p *ModelProvider) bool {
	if !ValidOpenCodeModel(name) {
		return false
	}
	provider, _, _ := strings.Cut(name, "/")
	if p == nil {
		// Without a credential only providers that need none (OpenCode Zen's
		// free models) can answer; the relay's provider needs its descriptor.
		return provider != GatewayProvider
	}
	if p.relay != nil {
		return p.ID == GatewayProvider && p.relay.valid(name)
	}
	if p.ID != provider {
		return false
	}
	if p.KeyInStore {
		return p.APIKey == "" && provider != GatewayProvider && (p.BaseURL == "" || ValidBaseURL(p.BaseURL))
	}
	if p.Native != nil && p.APIKey == "" {
		return provider != GatewayProvider && (p.BaseURL == "" || ValidBaseURL(p.BaseURL))
	}
	return ValidProvider(p)
}

// ValidProvider checks a credential-backed provider (not the relay): an ID
// that may prefix a model ID, a single-line API key and an optional endpoint.
func ValidProvider(p *ModelProvider) bool {
	if p == nil || p.relay != nil || p.ID == GatewayProvider || !ValidOpenCodeModel(p.ID+"/m") ||
		p.APIKey == "" || len(p.APIKey) > 8192 || strings.ContainsAny(p.APIKey, "\r\n\t\x00 ") {
		return false
	}
	return p.BaseURL == "" || ValidBaseURL(p.BaseURL)
}

// ValidBaseURL accepts an absolute http(s) endpoint without credentials,
// query or fragment.
func ValidBaseURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil &&
		u.RawQuery == "" && u.Fragment == "" && !strings.ContainsAny(s, " \t\r\n\x00")
}

// Arbitrary OPENCODE_* values in Spec.Env still follow the credential filter.
// timeout is the call's wall-clock limit (Spec.Timeout). tools, when set,
// offers the platform's codeye_* tools and only them: every other tool stays
// off and denied, and the model entry declares tool calls.
func managedOpenCodeEnv(model string, p *ModelProvider, timeout time.Duration, tools *ToolEndpoint, serverGeneration bool) map[string]string {
	provider, name, _ := strings.Cut(model, "/")
	// OpenCode aborts a provider request that gets no response headers, or
	// no next stream chunk, within headerTimeout or chunkTimeout (300,000 ms
	// each unless set; OpenCode 1.19.5). The relay sends its headers only
	// once the upstream answer is complete, so the provider profiles CODEYE
	// writes wait as long as the call may run.
	waits := map[string]any{}
	if ms := timeout.Milliseconds(); ms > 0 {
		waits["headerTimeout"], waits["chunkTimeout"] = ms, ms
	}
	settings := map[string]any{
		"enabled_providers": []string{provider}, "model": model, "small_model": model,
		"permission": "deny", "tools": map[string]bool{"*": false}, "share": "disabled", "snapshot": false,
		"autoupdate": false, "lsp": false, "formatter": false, "plugin": []string{},
	}
	if tools != nil {
		settings["permission"] = map[string]string{"*": "deny", ToolServer + "_*": "allow"}
		settings["tools"] = map[string]bool{"*": false, ToolServer + "_*": true}
		settings["mcp"] = map[string]any{ToolServer: map[string]any{"type": "remote", "url": tools.URL,
			"headers": map[string]string{"Authorization": "Bearer " + tools.Token}, "oauth": false}}
	}
	switch {
	case p.RelayFront():
		// The Messages front: OpenCode's Anthropic package against the
		// relay, so the request is the one a direct Anthropic call sends.
		r := p.relay
		entry := relayModel(r)
		entry["tool_call"] = tools != nil
		settings["provider"] = map[string]any{provider: map[string]any{
			"npm": "@ai-sdk/anthropic", "name": "CODEYE budgeted QA relay",
			"options": withWaits(map[string]any{"apiKey": r.Token, "baseURL": r.BaseURL}, waits),
			"models":  map[string]any{r.Model: callModel(entry, p)},
		}}
	case p.Relay():
		r := p.relay
		entry := relayModel(r)
		if p.chatTools {
			entry["tool_call"] = tools != nil
		}
		settings["provider"] = map[string]any{provider: map[string]any{
			"npm": "@ai-sdk/openai-compatible", "name": "CODEYE budgeted QA relay",
			"options": withWaits(map[string]any{"apiKey": r.Token, "baseURL": r.BaseURL}, waits),
			"models":  map[string]any{r.Model: callModel(entry, p)},
		}}
	case p != nil && p.Native != nil:
		n := p.Native
		// The operator's own timeouts stay as set.
		options := withWaits(map[string]any{}, waits)
		for key, value := range n.Timeouts {
			options[key] = value
		}
		if n.IncludeUsage != nil {
			options["includeUsage"] = *n.IncludeUsage
		}
		if usage, ok := n.Compatibility["streamUsage"].(bool); ok && !serverGeneration {
			// OpenCode 1.x's stream usage option is the provider's includeUsage.
			options["includeUsage"] = usage
		}
		if p.APIKey != "" {
			options["apiKey"] = p.APIKey
		}
		if p.BaseURL != "" {
			options["baseURL"] = p.BaseURL
		}
		if len(n.Headers) > 0 {
			options["headers"] = n.Headers
		}
		// The operator's file never grants tools: the model declares tool
		// calls only for a call that was given the platform's endpoint.
		entry := map[string]any{"tool_call": tools != nil}
		if n.ID != "" {
			entry["id"] = n.ID
		}
		if n.Name != "" {
			entry["name"] = n.Name
		}
		if len(n.Limit) > 0 {
			entry["limit"] = n.Limit
		}
		entry = callModel(entry, p)
		if len(n.Compatibility) > 0 && serverGeneration {
			// The compatibility settings exist only in OpenCode 2.x's own
			// `providers` form, which takes the whole entry: the same
			// connection, limits, headers and effort, in that form.
			settings["providers"] = map[string]any{provider: nativeProviders(p, options, entry, name, tools != nil)}
			break
		}
		block := map[string]any{"options": options, "models": map[string]any{name: entry}}
		if n.Package != "" {
			block["npm"] = n.Package
		}
		settings["provider"] = map[string]any{provider: block}
	case p != nil:
		options := withWaits(map[string]any{}, waits)
		if !p.keyless() {
			options["apiKey"] = p.APIKey
		}
		if p.BaseURL != "" {
			options["baseURL"] = p.BaseURL
		}
		// The model is always declared: OpenCode's offline catalog does not
		// know every model a provider serves, and a declared catalog model
		// keeps its catalog metadata.
		entry := map[string]any{"name": name}
		if p.OpenAICompatible {
			entry["tool_call"] = false
		}
		if tools != nil {
			entry["tool_call"] = true
		}
		block := map[string]any{"options": options, "models": map[string]any{name: callModel(entry, p)}}
		if p.OpenAICompatible {
			block["npm"] = "@ai-sdk/openai-compatible"
		}
		settings["provider"] = map[string]any{provider: block}
	}
	if serverGeneration {
		// OpenCode 2.x asks loopback ports 11434, 1234 and 8000 at start
		// whether a local model server runs there. An empty baseURL for
		// those providers turns the lookups off (observed with strace on
		// 2.4.5); the selected provider keeps its own entry.
		blocks, _ := settings["provider"].(map[string]any)
		if blocks == nil {
			blocks = map[string]any{}
		}
		for _, local := range LocalDiscoveryProviders {
			if local != provider {
				blocks[local] = map[string]any{"options": map[string]any{"baseURL": ""}}
			}
		}
		settings["provider"] = blocks
	}
	data, _ := json.Marshal(settings)
	env := map[string]string{
		"OPENCODE_CONFIG_CONTENT": string(data), "DO_NOT_TRACK": "1",
		"OPENCODE_DISABLE_AUTOUPDATE": "1", "OPENCODE_DISABLE_DEFAULT_PLUGINS": "1",
		"OPENCODE_DISABLE_LSP_DOWNLOAD": "1", "OPENCODE_DISABLE_MODELS_FETCH": "1",
		"OPENCODE_DISABLE_PROJECT_CONFIG": "1", "OPENCODE_DISABLE_EXTERNAL_SKILLS": "1",
		"OPENCODE_DISABLE_CLAUDE_CODE": "1",
		// OpenCode asks the npm registry for its plugin package on every
		// start, plugins off or not (measured with 1.19.5). The managed
		// profile needs no package, so the lookup goes to a closed loopback
		// port instead of registry.npmjs.org or an internal mirror.
		"npm_config_registry": OpenCodeNpmRegistry,
	}
	// OpenCode sends min(declared output limit, its maximum): set the
	// maximum to the declared cap only when the cap is above OpenCode's
	// default, so every other call's environment is what it was.
	if cap := DeclaredOutputCap(p); cap > OpenCodeOutputTokenMax {
		env[OutputTokenMaxEnv] = strconv.Itoa(cap)
	}
	return env
}

// nativeProviders is the native model's entry in OpenCode 2.x's `providers`
// form, built from the legacy entry's options (connection, timeouts, waits,
// headers) and model entry (id, name, limit, effort). The model declares
// tool calls only when the call is given the platform's tool endpoint.
func nativeProviders(p *ModelProvider, options map[string]any, entry map[string]any, name string, tools bool) map[string]any {
	n := p.Native
	connection := map[string]any{}
	for _, key := range []string{"baseURL", "apiKey", "timeout", "headerTimeout", "chunkTimeout"} {
		if value, ok := options[key]; ok {
			connection[key] = value
		}
	}
	model := map[string]any{"capabilities": map[string]any{"tools": tools}}
	if id, ok := entry["id"]; ok {
		model["modelID"] = id
	}
	for _, key := range []string{"name", "limit"} {
		if value, ok := entry[key]; ok {
			model[key] = value
		}
	}
	if effort, ok := entry["options"]; ok {
		model["settings"] = effort
	}
	block := map[string]any{"settings": connection, "compatibility": n.Compatibility, "models": map[string]any{name: model}}
	if headers, ok := options["headers"]; ok {
		block["headers"] = headers
	}
	if n.Package != "" {
		block["package"] = n.Package
	}
	return block
}

// LocalDiscoveryProviders are the providers whose local servers OpenCode
// 2.x looks for on loopback at start (ollama 11434, lmstudio 1234, vllm 8000).
var LocalDiscoveryProviders = []string{"ollama", "lmstudio", "vllm"}

// ManagedConfigDirEnv is OpenCode 1.x's variable for its system
// configuration directory; the managed environment points it at a
// directory that does not exist. 2.x does not read it.
const ManagedConfigDirEnv = "OPENCODE_TEST_MANAGED_CONFIG_DIR"

// OpenCodeOutputTokenMax is the largest output cap OpenCode 1.19.6 sends
// unless OutputTokenMaxEnv raises it: a request carries min(the model's
// declared limit.output, this), and this when the model declares none
// (measured against scripts/fake_model_upstream.py, docs/REVIEW.md#역할별-모델-설정).
const OpenCodeOutputTokenMax = 32000

// OutputTokenMaxEnv is OpenCode's variable for that maximum (its runtime
// flag outputTokenMax, a positive integer). Set, it replaces 32000 in the
// same rule: a call that declares no limit would then send it, so the
// managed environment sets it only to a declared cap above 32000.
const OutputTokenMaxEnv = "OPENCODE_EXPERIMENTAL_OUTPUT_TOKEN_MAX"

// DeclaredOutputCap is the output limit the managed profile declares for
// the call through p: the relay's profile limit, or the call's own cap; 0
// when the profile declares none (a native model's own limit is the
// operator's and is not counted).
func DeclaredOutputCap(p *ModelProvider) int {
	switch {
	case p == nil:
		return 0
	case p.relay != nil:
		if p.relay.ContextTokens > 0 {
			return p.relay.OutputTokens
		}
		return 0
	}
	return p.OutputTokens
}

// ManagedProfile is the OPENCODE_CONFIG_CONTENT a managed call of model
// through p with this timeout runs with. It holds p's key: callers use it
// in tests and never log or record it.
func ManagedProfile(model string, p *ModelProvider, timeout time.Duration) string {
	return managedOpenCodeEnv(model, p, timeout, nil, false)["OPENCODE_CONFIG_CONTENT"]
}

// ManagedServerProfile is ManagedProfile of a call through OpenCode 2.x
// (serverGeneration) or 1.x.
func ManagedServerProfile(model string, p *ModelProvider, timeout time.Duration, serverGeneration bool) string {
	return managedOpenCodeEnv(model, p, timeout, nil, serverGeneration)["OPENCODE_CONFIG_CONTENT"]
}

// ManagedExploreProfile is ManagedProfile of an exploring call through the
// tool endpoint t; it holds the endpoint's token as well.
func ManagedExploreProfile(model string, p *ModelProvider, timeout time.Duration, t *ToolEndpoint) string {
	return managedOpenCodeEnv(model, p, timeout, t, false)["OPENCODE_CONFIG_CONTENT"]
}

// ManagedServerExploreProfile is ManagedExploreProfile of a call through
// OpenCode 2.x (serverGeneration) or 1.x.
func ManagedServerExploreProfile(model string, p *ModelProvider, timeout time.Duration, t *ToolEndpoint, serverGeneration bool) string {
	return managedOpenCodeEnv(model, p, timeout, t, serverGeneration)["OPENCODE_CONFIG_CONTENT"]
}

func withWaits(options, waits map[string]any) map[string]any {
	for key, value := range waits {
		options[key] = value
	}
	return options
}

// OpenCodeNpmRegistry is the npm registry of the managed OpenCode profile: a
// loopback port nothing listens on (discard), so the lookup fails at once.
const OpenCodeNpmRegistry = "http://127.0.0.1:9/"

// relayModel is the relay's one model entry. Its token limits are the
// review budget's (the adapter sets them); a relay without them declares
// none.
func relayModel(r *LocalModelRelay) map[string]any {
	m := map[string]any{"id": r.Model, "name": r.Model, "tool_call": false}
	if r.OutputTokens > 0 && r.ContextTokens > 0 {
		m["limit"] = map[string]int{"context": r.ContextTokens, "output": r.OutputTokens}
	}
	return m
}

// How a call reaches the provider's credential (docs/REVIEW.md#opencode-로그인-방식).
const (
	// LoginManaged: the profile carries the key and the call runs in an
	// isolated home. The default; Spec.OpenCodeShare is nil.
	LoginManaged = "managed"
	// LoginStore: the call shares OpenCode's data directory (the login it
	// kept) and nothing else of the service account's OpenCode.
	LoginStore = "store"
	// LoginHome: the call runs in the service account's own home, with its
	// OpenCode configuration, plugins and MCP servers.
	LoginHome = "home"
)

// ValidLogin reports whether mode is "" or one of the three modes.
func ValidLogin(mode string) bool {
	switch mode {
	case "", LoginManaged, LoginStore, LoginHome:
		return true
	}
	return false
}

// OpenCodeShare is the part of the service account's OpenCode a call shares.
// The worker has no host environment of its own, so the agent resolves the
// directories and the spec carries them.
type OpenCodeShare struct {
	// Mode is LoginStore or LoginHome.
	Mode string
	// DataHome (LoginStore) is the XDG data home whose opencode directory
	// holds the login; the call's XDG_DATA_HOME. An absolute path of an
	// existing directory owned by the service account that overlaps no
	// protected root and none of the call's own directories.
	DataHome string
	// Home (LoginHome) is the service account's home, the call's HOME.
	Home string
}

// keyless reports whether p's key is kept by OpenCode (a shared call): the
// profile then carries no apiKey and the provider needs none from us.
func (p *ModelProvider) keyless() bool { return p != nil && p.KeyInStore }
