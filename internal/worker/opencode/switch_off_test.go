package opencode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// switchOffConfigs are the provider branches of a model call: the relay,
// an OpenCode configuration file (native, in both of its forms and for each
// package), a key file with and without its endpoint, an OpenAI-compatible
// key file and a keyless model.
func switchOffConfigs(t *testing.T) map[string]Config {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	exe := filepath.Join(dir, "opencode")
	relay := write("relay.json", `{"base_url":"http://127.0.0.1:4567/v1","token":"tok-0123456789abcdef0123456789abcdef","model":"claude-opus-5-5"}`)
	// The same relay's ready file with the fields a relay started without
	// --messages-front writes besides the descriptor: nothing changes.
	fields := write("fields.json", `{"base_url":"http://127.0.0.1:4567/v1","token":"tok-0123456789abcdef0123456789abcdef","model":"claude-opus-5-5","pid":7,"max_output_tokens":16384,"max_input_bytes":278528,"upstream_deadline_s":600.0,"script_sha256":"`+strings.Repeat("a", 64)+`"}`)
	native := write("opencode.json", `{"model":"corp/m","provider":{"corp":{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"fixture-secret"},"models":{"m":{"id":"upstream/model"}}}}}`)
	// OpenCode 2.x form entries: without compatibility settings the managed
	// profile writes the legacy provider block, with them the providers block.
	plain2 := write("plain2.json", `{"model":"local/m","providers":{"local":{"package":"@ai-sdk/openai-compatible","settings":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"fixture-secret"},"models":{"m":{"name":"M"}}}}}`)
	compat2 := write("compat2.json", `{"model":"local/Local LLM","providers":{"local":{"package":"@ai-sdk/openai-compatible","settings":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"fixture-secret"},"compatibility":{"maxTokensField":"max_tokens","streamUsage":true},"models":{"Local LLM":{"name":"Local LLM","limit":{"context":131072,"output":8192}}}}}}`)
	nativeOpenAI := write("native-openai.json", `{"model":"corp/m","provider":{"corp":{"npm":"@ai-sdk/openai","options":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"fixture-secret"},"models":{"m":{"id":"gpt-6.2-sol"}}}}}`)
	nativeAnthropic := write("native-anthropic.json", `{"model":"corp/m","provider":{"corp":{"npm":"@ai-sdk/anthropic","options":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"fixture-secret"},"models":{"m":{"id":"claude-sonnet-5-5"}}}}}`)
	withBase := write("openai.json", `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`)
	noBase := write("anthropic.json", `{"schema_version":"0.1","provider":"anthropic","api_key":"sk-ant-one"}`)
	compat := write("compat.json", `{"schema_version":"0.1","provider":"local","api_key":"k-one","base_url":"http://127.0.0.1:9/v1","openai_compatible":true}`)
	return map[string]Config{
		"relay":            {Executable: exe, Model: "codeye-gateway/claude-opus-5-5", RelayFile: relay, Timeout: time.Minute},
		"relay-fields":     {Executable: exe, Model: "codeye-gateway/claude-opus-5-5", RelayFile: fields, Timeout: time.Minute},
		"native":           {Executable: exe, Model: "corp/m", ConfigFile: native, Timeout: time.Minute},
		"native-plain2":    {Executable: exe, Model: "local/m", ConfigFile: plain2, Timeout: time.Minute},
		"native-compat2":   {Executable: exe, Model: "local/Local LLM", ConfigFile: compat2, Timeout: time.Minute},
		"native-openai":    {Executable: exe, Model: "corp/m", ConfigFile: nativeOpenAI, Timeout: time.Minute},
		"native-anthropic": {Executable: exe, Model: "corp/m", ConfigFile: nativeAnthropic, Timeout: time.Minute},
		"credential":       {Executable: exe, Model: "openai/gpt-6.2-sol", CredentialFile: withBase, Timeout: time.Minute},
		"no-endpoint":      {Executable: exe, Model: "anthropic/claude-sonnet-5-5", CredentialFile: noBase, Timeout: time.Minute},
		"compatible":       {Executable: exe, Model: "local/qwen", CredentialFile: compat, Timeout: time.Minute},
		"keyless":          {Executable: exe, Model: "opencode/big-pickle", Timeout: time.Minute},
	}
}

// callDigest is callDigestOn for the release the scripted fixtures name.
func callDigest(t *testing.T, cfg Config, role string) string {
	t.Helper()
	return callDigestOn(t, cfg, role, Version)
}

// callDigestOn is the SHA-256 of what a model call through the OpenCode
// release (its --version answer) hands the executor, the per-call paths
// left out: arguments, prompt, environment, limits, the managed profile of
// that release's generation and the redacted values.
func callDigestOn(t *testing.T, cfg Config, role, release string) string {
	t.Helper()
	var seen executor.Spec
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: role, Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`)}
	capture := captureRun(t, &seen)
	run := runnerFunc(func(ctx context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful(release + "\n")
		}
		return capture(ctx, s)
	})
	if reply := cfg.Review(t.Context(), run, q); reply.Reason != "" {
		t.Fatalf("%s: %s", cfg.Model, reply.Reason)
	}
	args := append([]string{}, seen.Args...)
	for i, a := range args {
		if a == seen.Dir || (i > 0 && args[i-1] == "--file") {
			args[i] = "<path>"
		}
	}
	profile := ""
	if seen.OpenCodeModel != "" {
		profile = executor.ManagedServerProfile(seen.OpenCodeModel, seen.OpenCodeProvider, seen.Timeout, seen.OpenCodeServerGeneration)
	}
	b, _ := json.Marshal(map[string]any{"args": args, "stdin": string(seen.Stdin), "env": seen.Env, "timeout": seen.Timeout, "stdout": seen.StdoutLimit,
		"stderr": seen.StderrLimit, "model": seen.OpenCodeModel, "profile": profile, "redact": seen.Redact})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// With the read switch off, every provider branch hands the executor what
// it did before the switch existed, through either OpenCode generation: the
// digests were computed with the code before it (the merge base of this
// change), on the same fixtures.
func TestSwitchOffCallsUnchanged(t *testing.T) {
	want := map[string]map[string]string{
		Version: {
			"relay":            "c329d658fd8183476ae785ba2454340d6f06afbcd15579bccf76f969cb557fc7",
			"relay-fields":     "c329d658fd8183476ae785ba2454340d6f06afbcd15579bccf76f969cb557fc7",
			"native":           "be2cc0fa186a5e3a56a8c88aeabd2be21fa894ae51fb5d0cf68bd868cefebdb2",
			"native-plain2":    "76406813e632232a531cd9e1c2f4ea00d52a2f9ed08cfbe3e140af6e24040c3a",
			"native-compat2":   "dba81e1540b20bd34cfd8db800ef27f76c5a0d92b88847fc450b4910aba1442f",
			"native-openai":    "fe9822b788bd7a5dd2392e63d31b14311a6d4a14eac94c92e8aab9d4ebb4c780",
			"native-anthropic": "12ff3d70a4f17288217b0fd2cc8921a87fad75db2d423f529a848a2b0b0a6a19",
			"credential":       "fcf9e740cfe1c82e9c2671d3602ebf91bab870145d71e9d6205da1f0d6f07239",
			"no-endpoint":      "da1fac95b37d5e473fcb1ae268b526b65085d37d10f51d729e9ef30e5f598994",
			"compatible":       "b1cd14e453adb0a8128d0c53911bba8e72c486a986c70c6c26101bf9193ac399",
			"keyless":          "25dc67d1852087a1a2e6f5dcc4bbbbb18d0dbcfa517af04cc3b3315de84c3349",
		},
		"opencode v2.4.5": {
			"relay":            "c3682df9e1c1a78c93077b1291e0eaccdb609f4e7d9b7b4723612618bccf5937",
			"relay-fields":     "c3682df9e1c1a78c93077b1291e0eaccdb609f4e7d9b7b4723612618bccf5937",
			"native":           "f058998a8d8cc2cc9d4f47a28ef52b147a9b02901c85a905100ba288a12db42a",
			"native-plain2":    "3cc4971ddfa92a74b073b2b83385cd4b1b44f126950863bdce37e1db233d803b",
			"native-compat2":   "b1296a6b9c6ea57ef546872a8547fa320edbd0c6cb387935e7243a79d9e4efa4",
			"native-openai":    "6a947598286e10b17250ce0523148f77b3a267bd22aa7baedaa1c6f377799c24",
			"native-anthropic": "5413130f45ff4a93cca3592ab738eaeca8732318b90b2d8e4782ccc647e6cef8",
			"credential":       "74a734a5b75e077ce313eb7ac299be87053f3f56e582ad2f9b54e4040fd4fbe9",
			"no-endpoint":      "f84d1c9b1c2abbb2416b4a4964248b940bef4170c8f8d17e6144dc7af5fe3a05",
			"compatible":       "0c96609207d649010dcb4e449d9964cddb72ac19175039daa8981c7a92e8d87c",
			"keyless":          "72b997b67b68d93f778406f3dc40a5ddb9625d9d6117e1e469fce34815e135a5",
		},
	}
	for release, digests := range want {
		for name, cfg := range switchOffConfigs(t) {
			if got := callDigestOn(t, cfg, "investigate", release); got != digests[name] {
				t.Errorf("%q %s: %s", release, name, got)
			}
		}
	}
}
