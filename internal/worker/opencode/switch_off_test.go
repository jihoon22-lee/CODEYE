package opencode

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// switchOffConfigs are the provider branches of a model call: the relay,
// an OpenCode configuration file (native), a key file with and without its
// endpoint, an OpenAI-compatible key file and a keyless model.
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
	withBase := write("openai.json", `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`)
	noBase := write("anthropic.json", `{"schema_version":"0.1","provider":"anthropic","api_key":"sk-ant-one"}`)
	compat := write("compat.json", `{"schema_version":"0.1","provider":"local","api_key":"k-one","base_url":"http://127.0.0.1:9/v1","openai_compatible":true}`)
	return map[string]Config{
		"relay":        {Executable: exe, Model: "codeye-gateway/claude-opus-5-5", RelayFile: relay, Timeout: time.Minute},
		"relay-fields": {Executable: exe, Model: "codeye-gateway/claude-opus-5-5", RelayFile: fields, Timeout: time.Minute},
		"native":       {Executable: exe, Model: "corp/m", ConfigFile: native, Timeout: time.Minute},
		"credential":   {Executable: exe, Model: "openai/gpt-6.2-sol", CredentialFile: withBase, Timeout: time.Minute},
		"no-endpoint":  {Executable: exe, Model: "anthropic/claude-sonnet-5-5", CredentialFile: noBase, Timeout: time.Minute},
		"compatible":   {Executable: exe, Model: "local/qwen", CredentialFile: compat, Timeout: time.Minute},
		"keyless":      {Executable: exe, Model: "opencode/big-pickle", Timeout: time.Minute},
	}
}

// callDigest is the SHA-256 of what a model call hands the executor, the
// per-call paths left out: arguments, prompt, environment, limits, the
// managed profile and the redacted values.
func callDigest(t *testing.T, cfg Config, role string) string {
	t.Helper()
	var seen executor.Spec
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: role, Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`)}
	if reply := cfg.Review(t.Context(), captureRun(t, &seen), q); reply.Reason != "" {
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
		profile = executor.ManagedProfile(seen.OpenCodeModel, seen.OpenCodeProvider, seen.Timeout)
	}
	b, _ := json.Marshal(map[string]any{"args": args, "stdin": string(seen.Stdin), "env": seen.Env, "timeout": seen.Timeout, "stdout": seen.StdoutLimit,
		"stderr": seen.StderrLimit, "model": seen.OpenCodeModel, "profile": profile, "redact": seen.Redact})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// With the read switch off, every provider branch hands the executor what
// it did before the switch existed: the digests were computed with the code
// before it (the merge base of this change), on the same fixtures.
func TestSwitchOffCallsUnchanged(t *testing.T) {
	want := map[string]string{
		"relay":        "c329d658fd8183476ae785ba2454340d6f06afbcd15579bccf76f969cb557fc7",
		"relay-fields": "c329d658fd8183476ae785ba2454340d6f06afbcd15579bccf76f969cb557fc7",
		"native":       "be2cc0fa186a5e3a56a8c88aeabd2be21fa894ae51fb5d0cf68bd868cefebdb2",
		"credential":   "fcf9e740cfe1c82e9c2671d3602ebf91bab870145d71e9d6205da1f0d6f07239",
		"no-endpoint":  "da1fac95b37d5e473fcb1ae268b526b65085d37d10f51d729e9ef30e5f598994",
		"compatible":   "b1cd14e453adb0a8128d0c53911bba8e72c486a986c70c6c26101bf9193ac399",
		"keyless":      "25dc67d1852087a1a2e6f5dcc4bbbbb18d0dbcfa517af04cc3b3315de84c3349",
	}
	for name, cfg := range switchOffConfigs(t) {
		if got := callDigest(t, cfg, "investigate"); got != want[name] {
			t.Errorf("%s: %s", name, got)
		}
	}
}
