package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// registeredKey is assembled at run time: a literal would be a key-shaped
// string in the repository.
var registeredKey = "fixture-" + "key-" + strings.Repeat("0", 10)

func writeNative(t *testing.T, dir, raw string) string {
	t.Helper()
	path := filepath.Join(dir, "opencode.json")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// twoPointX is a configuration file of OpenCode 2.x registering a model with
// a two-word name, with the neighbouring settings of such a file.
func twoPointX(extra string) string {
	return `{
	  "$schema": "https://opencode.ai/config.json",
	  "model": "local/Local LLM#high",
	  "providers": {"local": {
	    "name": "Local AI", "package": "@ai-sdk/openai-compatible",
	    "settings": {"baseURL": "http://127.0.0.1:9000/v1", "apiKey": "` + registeredKey + `"},
	    "headers": {"X-Route": "lab"},
	    "compatibility": {"reasoningField": "reasoning_content", "maxTokensField": "max_tokens", "streamUsage": true},
	    "models": {
	      "Local LLM": {"name": "Local LLM", "modelID": "upstream/two words", "limit": {"context": 1048576, "output": 131072},
	        "cost": {"input": 0, "output": 0, "cache": {"read": 0, "write": 0}},
	        "capabilities": {"tools": true, "input": ["text", "image"], "output": ["text"], "temperature": true, "reasoning": {"supported": true, "effort": ["low", "high"]}},
	        "compatibility": {"requireReasoning": false}},
	      "Other": {"name": "Other", "disabled": true}
	    }
	  }},
	  "lsp": true,
	  "mcp": {"notes": {"type": "local", "command": ["/bin/true"], "enabled": true}},
	  "permission": "allow", "plugin": ["file:///must-not-load"]` + extra + `
	}`
}

func TestTwoPointXFileSelectsARegisteredModelWithSpaces(t *testing.T) {
	dir := t.TempDir()
	path := writeNative(t, dir, twoPointX(""))
	for _, override := range []string{"", "Local LLM", "local/Local LLM"} {
		name, p, err := NativeSelection(path, override, "", true, dir)
		if err != nil || name != "local/Local LLM" || p.ID != "local" || p.BaseURL != "http://127.0.0.1:9000/v1" || p.APIKey != registeredKey {
			t.Fatalf("override %q: %q %+v %v", override, name, p, err)
		}
		n := p.Native
		wantCompat := map[string]any{"reasoningField": "reasoning_content", "maxTokensField": "max_tokens", "streamUsage": true, "requireReasoning": false}
		if n.Package != "@ai-sdk/openai-compatible" || n.ID != "upstream/two words" || n.Name != "Local LLM" || n.Limit["output"] != 131072 ||
			n.Headers["X-Route"] != "lab" || !reflect.DeepEqual(n.Compatibility, wantCompat) || n.IncludeUsage != nil {
			t.Fatalf("native model: %+v", n)
		}
	}
	// Nothing of the file's neighbouring settings is in the selection.
	_, p, _ := NativeSelection(path, "", "", true, dir)
	profile := executor.ManagedProfile("local/Local LLM", p, time.Minute)
	for _, leaked := range []string{"mcp", "notes", "must-not-load", "permission\":\"allow", "\"lsp\":true", "cost", "temperature", "image"} {
		if strings.Contains(profile, leaked) {
			t.Fatalf("the profile carries %q: %s", leaked, profile)
		}
	}
	if !strings.Contains(profile, `"tool_call":false`) || !strings.Contains(profile, `"lsp":false`) || !strings.Contains(profile, `"plugin":[]`) {
		t.Fatalf("the profile does not turn tools, language servers and plugins off: %s", profile)
	}
}

func TestTwoPointXModelSelectionFormsAndErrors(t *testing.T) {
	dir := t.TempDir()
	object := strings.Replace(twoPointX(""), `"model": "local/Local LLM#high"`, `"model": {"providerID": "local", "model": "Local LLM", "variant": "high"}`, 1)
	if name, _, err := NativeSelection(writeNative(t, dir, object), "", "", true, dir); err != nil || name != "local/Local LLM" {
		t.Fatalf("object form: %q %v", name, err)
	}
	none := strings.Replace(twoPointX(""), `"model": "local/Local LLM#high",`, "", 1)
	if _, _, err := NativeSelection(writeNative(t, dir, none), "", "", true, dir); !errors.Is(err, ErrNativeModelUnset) {
		t.Fatalf("no default model: %v", err)
	}
	if name, _, err := NativeSelection(writeNative(t, dir, none), "Local LLM", "", true, dir); err != nil || name != "local/Local LLM" {
		t.Fatalf("the only provider takes a bare model name: %q %v", name, err)
	}
	for _, bad := range []string{"local/Local LLM ", "local/ Local", "local/a\tb", "Local/Local LLM", executor.GatewayProvider + "/m", "local/"} {
		if _, _, err := NativeSelection(writeNative(t, dir, none), bad, "", true, dir); !errors.Is(err, ErrNativeModelInvalid) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

func TestTwoPointXEntriesTheProfileCannotCarryAreRefused(t *testing.T) {
	dir := t.TempDir()
	for name, edit := range map[string][2]string{
		"canonical provider":         {`"name": "Local AI",`, `"name": "Local AI", "canonical": "openai",`},
		"provider body":              {`"headers": {"X-Route": "lab"},`, `"headers": {"X-Route": "lab"}, "body": {"extra": 1},`},
		"tls settings":               {`"apiKey": "` + registeredKey + `"`, `"apiKey": "` + registeredKey + `", "tls": {"cert": "c", "key": "k"}`},
		"free setting":               {`"apiKey": "` + registeredKey + `"`, `"apiKey": "` + registeredKey + `", "transport": "websocket"`},
		"model settings":             {`"modelID": "upstream/two words",`, `"modelID": "upstream/two words", "settings": {"reasoningEffort": "high"},`},
		"model body":                 {`"modelID": "upstream/two words",`, `"modelID": "upstream/two words", "body": {"x": 1},`},
		"embedding model":            {`"modelID": "upstream/two words",`, `"modelID": "upstream/two words", "type": "embedding",`},
		"unknown compatibility":      {`"streamUsage": true`, `"streamUsage": true, "extraField": true`},
		"compatibility kind":         {`"streamUsage": true`, `"streamUsage": "yes"`},
		"compatibility value":        {`"maxTokensField": "max_tokens"`, `"maxTokensField": "tokens"`},
		"model-only on the provider": {`"streamUsage": true`, `"streamUsage": true, "supportsEffortUpdates": true`},
		"other package":              {`"package": "@ai-sdk/openai-compatible"`, `"package": "@ai-sdk/anthropic"`},
		"runtime package":            {`"package": "@ai-sdk/openai-compatible"`, `"package": "file:///outside"`},
	} {
		raw := strings.Replace(twoPointX(""), edit[0], edit[1], 1)
		if raw == twoPointX("") {
			t.Fatalf("%s: the edit did not apply", name)
		}
		if _, _, err := NativeSelection(writeNative(t, dir, raw), "", "", true, dir); !errors.Is(err, errNativeProvider) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	disabled := strings.Replace(twoPointX(""), `"model": "local/Local LLM#high"`, `"model": "local/Other"`, 1)
	if _, _, err := NativeSelection(writeNative(t, dir, disabled), "", "", true, dir); !errors.Is(err, errNativeProvider) {
		t.Fatalf("a disabled model: %v", err)
	}
}

func TestTwoPointXFileKeepsPrivateReferencesProtected(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "token")
	if err := os.WriteFile(key, []byte(registeredKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(twoPointX(""), `"apiKey": "`+registeredKey+`"`, `"apiKey": "{file:token}"`, 1)
	path := writeNative(t, dir, raw)
	_, p, err := NativeSelection(path, "", "", true, dir)
	if err != nil || p.APIKey != registeredKey {
		t.Fatalf("file reference: %v", err)
	}
	if digest, paths := PinNativeConfig(path, "", dir); digest == "" || len(paths) != 1 || paths[0] != key {
		t.Fatalf("pin: %q %v", digest, paths)
	}
	env := strings.Replace(twoPointX(""), `"apiKey": "`+registeredKey+`"`, `"apiKey": "{env:LOCAL_KEY}"`, 1)
	var ref *NativeKeyReference
	if _, _, err := NativeSelection(writeNative(t, dir, env), "", "", true, dir); !errors.As(err, &ref) || ref.Variable != "LOCAL_KEY" {
		t.Fatalf("env reference: %v", err)
	}
}

func TestListNativeModelsGivesNamesOnly(t *testing.T) {
	dir := t.TempDir()
	both := `{"model":"legacy/alias","providers":{"local":{"name":"Local AI","package":"@ai-sdk/openai-compatible",
	  "settings":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"` + registeredKey + `"},"headers":{"X-Secret":"hunter2"},
	  "models":{"Local LLM":{"name":"Local LLM"},"No Name":{},"Off":{"disabled":true},"Bad#id":{},"Odd":{"settings":{"reasoningEffort":"high"}}}},
	  "codeye-gateway":{"package":"@ai-sdk/openai-compatible","models":{"m":{}}}},
	  "provider":{"legacy":{"name":"Legacy Server","npm":"@ai-sdk/openai-compatible","options":{"baseURL":"http://127.0.0.1:9001/v1"},"models":{"alias":{"id":"up/stream","name":"Alias"}}}}}`
	models, truncated, err := ListNativeModels(writeNative(t, dir, both))
	if err != nil || truncated {
		t.Fatal(err, truncated)
	}
	want := []RegisteredModel{
		{ID: "legacy/alias", Name: "Alias", Provider: "Legacy Server", Default: true},
		{ID: "local/Local LLM", Name: "Local LLM", Provider: "Local AI"},
		{ID: "local/No Name", Name: "No Name", Provider: "Local AI"},
	}
	if !reflect.DeepEqual(models, want) {
		t.Fatalf("models: %+v", models)
	}
	data, _ := json.Marshal(models)
	for _, secret := range []string{registeredKey, "127.0.0.1", "hunter2", "X-Secret", "baseURL"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("the list carries %q: %s", secret, data)
		}
	}
	for name, raw := range map[string]string{"not json": `{"providers": [`, "empty": ``, "no models": `{"providers":{}}`} {
		got, _, err := ListNativeModels(writeNative(t, dir, raw))
		if name == "no models" && (err != nil || len(got) != 0 || got == nil) {
			t.Fatalf("no models: %v %v", got, err)
		}
		if name != "no models" && err == nil {
			t.Fatalf("%s: read", name)
		}
	}
	if _, _, err := ListNativeModels(filepath.Join(dir, "absent.json")); err == nil {
		t.Fatal("an absent file is listed")
	}
}

// versionAnswering is a runner whose `--version` answer is the given text
// and whose run, if it comes to one, is kept.
func versionAnswering(t *testing.T, answer string, ran *executor.Spec) runnerFunc {
	return func(_ context.Context, s executor.Spec) executor.Result {
		if len(s.Args) == 1 && s.Args[0] == "--version" {
			return successful(answer + "\n")
		}
		*ran = s
		proof, err := os.ReadFile(s.Args[len(s.Args)-1])
		if err != nil {
			t.Fatal(err)
		}
		return successful(events(`{"workspace_proof":"` + strings.TrimSpace(string(proof)) + `","result":{"sum":5}}`))
	}
}

func TestCompatibilityNeedingTwoPointXIsRefusedByOneWithoutACall(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name, compat string
		oneRuns      bool
	}{
		{"carried by 1.x", `{"reasoningField":"reasoning_content","maxTokensField":"max_tokens","streamUsage":false}`, true},
		{"cap field 1.x cannot send", `{"maxTokensField":"max_completion_tokens"}`, false},
		{"cache format", `{"cacheFormat":"anthropic"}`, false},
		{"prompt cache key", `{"supportsPromptCacheKey":true}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(twoPointX(""), `{"reasoningField": "reasoning_content", "maxTokensField": "max_tokens", "streamUsage": true}`, tc.compat, 1)
			raw = strings.Replace(raw, `"compatibility": {"requireReasoning": false}`, `"compatibility": {}`, 1)
			cfg := Config{Executable: filepath.Join(dir, "opencode"), Model: "local/Local LLM", ConfigFile: writeNative(t, dir, raw), NativeHome: dir, Timeout: time.Minute}
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "verify", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
			var one, two executor.Spec
			reply := cfg.Review(t.Context(), versionAnswering(t, "1.19.6", &one), q)
			switch {
			case tc.oneRuns && (reply.Reason != "" || one.Args == nil || one.OpenCodeServerGeneration):
				t.Fatalf("1.x: %q", reply.Reason)
			case !tc.oneRuns && (reply.Reason != ReasonCompatibilityUnsupported || one.Args != nil):
				t.Fatalf("1.x: %q, ran %v", reply.Reason, one.Args)
			}
			if reply := cfg.Review(t.Context(), versionAnswering(t, "opencode v2.4.5", &two), q); reply.Reason != "" || !two.OpenCodeServerGeneration {
				t.Fatalf("2.x: %q", reply.Reason)
			}
			if profile := executor.ManagedServerProfile(cfg.Model, two.OpenCodeProvider, time.Minute, false); strings.Contains(profile, `"providers":`) {
				t.Fatalf("the 1.x profile of the same connection carries the 2.x form: %s", profile)
			}
			if profile := executor.ManagedServerProfile(cfg.Model, two.OpenCodeProvider, time.Minute, true); !strings.Contains(profile, `"providers":{"local"`) ||
				strings.Contains(profile, `"provider":{"local"`) {
				t.Fatalf("the 2.x profile is not the 2.x form: %s", profile)
			}
		})
	}
}

func TestAnInvalidModelNameIsNotReportedAsNotConfigured(t *testing.T) {
	dir := t.TempDir()
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "verify", Instructions: "x", Input: json.RawMessage(`{}`)}
	calls := 0
	runner := runnerFunc(func(context.Context, executor.Spec) executor.Result { calls++; return successful("") })
	for _, model := range []string{"p/Two Words ", "p/two\twords", "P/model", "p/"} {
		cfg := Config{Executable: filepath.Join(dir, "opencode"), Model: model, Timeout: time.Minute}
		if reply := cfg.Review(t.Context(), runner, q); reply.Reason != ReasonModelNameInvalid || calls != 0 {
			t.Fatalf("%q: %q, %d calls", model, reply.Reason, calls)
		}
	}
	// A name with a space inside is valid; an unset model still is not configured.
	cfg := Config{Executable: filepath.Join(dir, "opencode"), Model: "", Timeout: time.Minute}
	if reply := cfg.Review(t.Context(), runner, q); reply.Reason != "model_not_configured" || calls != 0 {
		t.Fatalf("unset: %q", reply.Reason)
	}
	var seen executor.Spec
	cfg = Config{Executable: filepath.Join(dir, "opencode"), Model: "opencode/Two Words", Timeout: time.Minute}
	if reply := cfg.Review(t.Context(), captureRun(t, &seen), q); reply.Reason != "" {
		t.Fatalf("a model with a space: %q", reply.Reason)
	}
	if i := indexOf(seen.Args, "--model"); i < 0 || seen.Args[i+1] != "opencode/Two Words" {
		t.Fatalf("the model is not one argv element: %v", seen.Args)
	}
}

func indexOf(list []string, item string) int {
	for i, s := range list {
		if s == item {
			return i
		}
	}
	return -1
}

// The private files a 2.x entry names are protected whether or not the
// entry is supported, and the same on every run.
func TestPinNativeConfigFindsReferencesOfAnUnsupportedTwoPointXEntry(t *testing.T) {
	dir := t.TempDir()
	for name, raw := range map[string]string{
		"api key": `{"model":"local/m","providers":{"local":{"canonical":"openai","body":{"x":1},"bogus":1,
		  "settings":{"transport":"websocket","tls":{},"bogus":2,"apiKey":"{file:token}"},"models":{"m":{"settings":{"a":1},"bogus":3}}}}}`,
		"provider header": `{"model":"local/m","providers":{"local":{"canonical":"openai","bogus":1,"settings":{"tls":{}},
		  "headers":{"X-A":"Bearer {file:token}"},"models":{"m":{"bogus":3}}}}}`,
		"model header": `{"model":"local/m","providers":{"local":{"canonical":"openai","bogus":1,"settings":{"tls":{}},
		  "models":{"m":{"settings":{"a":1},"bogus":3,"headers":{"X-B":"{file:token}"}}}}}}`,
	} {
		path := writeNative(t, dir, raw)
		for i := 0; i < 200; i++ {
			digest, paths := PinNativeConfig(path, "", dir)
			if digest == "" || len(paths) != 1 || paths[0] != filepath.Join(dir, "token") {
				t.Fatalf("%s, run %d: %q %v", name, i, digest, paths)
			}
		}
	}
	// A field that cannot be read at all pins nothing.
	path := writeNative(t, dir, `{"model":"local/m","providers":{"local":{"settings":"x","models":{"m":{}}}}}`)
	if digest, paths := PinNativeConfig(path, "", dir); digest != "" || paths != nil {
		t.Fatalf("unreadable settings: %q %v", digest, paths)
	}
}

// Listing parses each provider once: a provider with many models, supported or
// not, is listed in linear time and the work done for a file full of
// unsupported entries is bounded, with the cut reported.
func TestListNativeModelsIsLinearAndBounded(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString(`{"providers":{"local":{"package":"@ai-sdk/openai-compatible","settings":{"baseURL":"http://127.0.0.1:9000/v1"},"headers":{"X-Test":"v"},"models":{`)
	const total = 20000
	for i := 0; i < total; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		// Every model is one the profile cannot carry (a disabled model).
		fmt.Fprintf(&b, `"m%05d":{"disabled":true}`, i)
	}
	b.WriteString(`}}}}`)
	start := time.Now()
	models, truncated, err := ListNativeModels(writeNative(t, dir, b.String()))
	if err != nil || len(models) != 0 || !truncated {
		t.Fatalf("unsupported entries: %d models, truncated %v, %v", len(models), truncated, err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("listing took %v", took)
	}

	b.Reset()
	b.WriteString(`{"providers":{"local":{"package":"@ai-sdk/openai-compatible","settings":{"baseURL":"http://127.0.0.1:9000/v1"},"models":{`)
	for i := 0; i < 700; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"m%04d":{}`, i)
	}
	b.WriteString(`}}}}`)
	start = time.Now()
	models, truncated, err = ListNativeModels(writeNative(t, dir, b.String()))
	if err != nil || len(models) != maxRegisteredModels || !truncated {
		t.Fatalf("a long list: %d models, truncated %v, %v", len(models), truncated, err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("listing 700 models took %v", took)
	}

	short, truncated, err := ListNativeModels(writeNative(t, dir, `{"providers":{"local":{"package":"@ai-sdk/openai-compatible","models":{"a":{}}}}}`))
	if err != nil || len(short) != 1 || truncated {
		t.Fatalf("a short list reported truncated: %v %v", truncated, err)
	}
}

// A byte order mark does not stop a configuration file from being read, and a
// display name loses control, format and separator characters.
func TestNativeConfigByteOrderMarkAndDisplayNames(t *testing.T) {
	dir := t.TempDir()
	raw := "\xef\xbb\xbf" + `{"model":"local/a","providers":{"local":{"name":"Lo` + "‮" + `cal","package":"@ai-sdk/openai-compatible","models":{"a":{"name":"A` + "​ " + `B"}}}}}`
	models, _, err := ListNativeModels(writeNative(t, dir, raw))
	if err != nil || len(models) != 1 || models[0].Name != "AB" || models[0].Provider != "Local" || !models[0].Default {
		t.Fatalf("%+v %v", models, err)
	}
	if got := displayName(strings.Repeat("x", 300), "f"); len([]rune(got)) != 128 {
		t.Fatalf("length %d", len([]rune(got)))
	}
	if got := displayName("‮​", "fallback"); got != "fallback" {
		t.Fatalf("%q", got)
	}
}
