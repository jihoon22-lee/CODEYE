//go:build linux || windows

package executor

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// nativeExplorers are the models of an OpenCode configuration file whose
// tool calls were verified: each package of NativeToolPackages, and the
// self-served package with the compatibility settings that make the managed
// profile use OpenCode 2.x's own providers form.
func nativeExplorers() map[string]*ModelProvider {
	native := func(pkg string, compat map[string]any) *ModelProvider {
		return &ModelProvider{ID: "local", APIKey: "k", BaseURL: "http://127.0.0.1:9000/v1",
			Native: &NativeModel{Package: pkg, ID: "Local LLM", Name: "Local LLM", Limit: map[string]int{"context": 131072, "output": 8192}, Compatibility: compat}}
	}
	return map[string]*ModelProvider{
		"compatible":      native("@ai-sdk/openai-compatible", nil),
		"compatible-2x":   native("@ai-sdk/openai-compatible", map[string]any{"maxTokensField": "max_tokens", "streamUsage": true}),
		"openai":          native("@ai-sdk/openai", nil),
		"anthropic":       native("@ai-sdk/anthropic", nil),
		"compatible-3rd":  native("@ai-sdk/openai-compatible", map[string]any{"reasoningField": "reasoning_content"}),
		"unverified-pkg":  native("@ai-sdk/google", nil),
		"unverified-open": native("", nil),
	}
}

// A model of an OpenCode configuration file explores on OpenCode 2.x with a
// package whose tool calls were verified, and nowhere else: not on 1.x, not
// with another package, not with no package. The kinds that explored before
// still do on both generations.
func TestNativeToolCallVerification(t *testing.T) {
	for name, p := range nativeExplorers() {
		verified := !strings.HasPrefix(name, "unverified")
		if got := ToolCallVerifiedOn(p, true); got != verified {
			t.Errorf("%s on 2.x: %v", name, got)
		}
		if ToolCallVerifiedOn(p, false) || ToolCallVerified(p) {
			t.Errorf("%s on 1.x: verified", name)
		}
	}
	for _, p := range []*ModelProvider{{ID: "openai", APIKey: "k"}, {ID: "anthropic", APIKey: "k"}} {
		if !ToolCallVerifiedOn(p, true) || !ToolCallVerifiedOn(p, false) || !ToolCallVerified(p) {
			t.Errorf("%s key file lost its verification", p.ID)
		}
	}
	for _, p := range []*ModelProvider{nil, {ID: "local", APIKey: "k", OpenAICompatible: true}} {
		if ToolCallVerifiedOn(p, true) {
			t.Errorf("%+v explores", p)
		}
	}
}

// The profile of an exploring call of a native model differs from the
// profile of the same call without tools in the tool block alone, and the
// operator's file is never what grants it: the model declares tool calls
// (tool_call, or capabilities.tools in OpenCode 2.x's providers form) only
// for the call given the endpoint, every other tool stays off and denied,
// and the one MCP server is the platform's.
func TestNativeExploreProfileCarriesOnlyThePlatformTools(t *testing.T) {
	tools := &ToolEndpoint{URL: "http://127.0.0.1:40001/mcp", Token: strings.Repeat("t", 43)}
	for name, p := range nativeExplorers() {
		if strings.HasPrefix(name, "unverified") {
			continue
		}
		on := ManagedServerExploreProfile("local/Local LLM", p, time.Minute, tools, true)
		off := ManagedServerProfile("local/Local LLM", p, time.Minute, true)
		var onDoc, offDoc map[string]any
		if json.Unmarshal([]byte(on), &onDoc) != nil || json.Unmarshal([]byte(off), &offDoc) != nil {
			t.Fatalf("%s: not JSON", name)
		}
		declared := func(doc map[string]any) any {
			if providers, ok := doc["providers"].(map[string]any); ok {
				models := providers["local"].(map[string]any)["models"].(map[string]any)
				return models["Local LLM"].(map[string]any)["capabilities"].(map[string]any)["tools"]
			}
			models := doc["provider"].(map[string]any)["local"].(map[string]any)["models"].(map[string]any)
			return models["Local LLM"].(map[string]any)["tool_call"]
		}
		if declared(onDoc) != true || declared(offDoc) != false {
			t.Errorf("%s: tool calls declared %v with the endpoint, %v without", name, declared(onDoc), declared(offDoc))
		}
		perm, _ := onDoc["permission"].(map[string]any)
		toolSet, _ := onDoc["tools"].(map[string]any)
		mcp, _ := onDoc["mcp"].(map[string]any)
		if len(perm) != 2 || perm["*"] != "deny" || perm["codeye_*"] != "allow" || len(toolSet) != 2 || toolSet["*"] != false || toolSet["codeye_*"] != true || len(mcp) != 1 || mcp[ToolServer] == nil {
			t.Errorf("%s: permission %v tools %v mcp %v", name, perm, toolSet, mcp)
		}
		// Everything else is the call without tools, byte for byte once the
		// tool block and the model's declaration are the same.
		for _, doc := range []map[string]any{onDoc, offDoc} {
			delete(doc, "permission")
			delete(doc, "tools")
			delete(doc, "mcp")
		}
		setDeclared := func(doc map[string]any) {
			if providers, ok := doc["providers"].(map[string]any); ok {
				m := providers["local"].(map[string]any)["models"].(map[string]any)["Local LLM"].(map[string]any)
				m["capabilities"].(map[string]any)["tools"] = false
				return
			}
			doc["provider"].(map[string]any)["local"].(map[string]any)["models"].(map[string]any)["Local LLM"].(map[string]any)["tool_call"] = false
		}
		setDeclared(onDoc)
		if !reflect.DeepEqual(onDoc, offDoc) {
			t.Errorf("%s: the exploring profile differs from the plain one beyond the tool block", name)
		}
	}
}

// The executor refuses a tool endpoint for a model of an OpenCode
// configuration file unless the call runs through OpenCode 2.x with a
// verified package: the check does not rely on the adapter's.
func TestNativeToolEndpointNeedsAVerifiedKind(t *testing.T) {
	tools := &ToolEndpoint{URL: "http://127.0.0.1:40001/mcp", Token: strings.Repeat("t", 43)}
	for name, p := range nativeExplorers() {
		for _, generation := range []bool{false, true} {
			ws := newWorkspace(t)
			spec := helperSpec(t, ws, "env")
			spec.OpenCodeModel, spec.OpenCodeProvider, spec.OpenCodeTools, spec.OpenCodeServerGeneration = "local/Local LLM", p, tools, generation
			_, err := prepare(spec)
			want := generation && !strings.HasPrefix(name, "unverified")
			if (err == nil) != want || (err != nil && err.code != "invalid_opencode_tools") {
				t.Errorf("%s (2.x %v): %+v", name, generation, err)
			}
		}
	}
}
