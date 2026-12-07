package instance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The default OpenCode configuration is one file chosen one way (opencode.json
// before opencode.jsonc) and read one way (JSONC, byte order mark, either
// format): the model default and the model listing agree.
func TestDefaultOpenCodeConfigIsOneFileOneReader(t *testing.T) {
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, "opencode"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "opencode", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := func(dir string) ModelEnv {
		return ModelEnv{Getenv: func(k string) string {
			if k == "XDG_CONFIG_HOME" {
				return dir
			}
			return ""
		}, Home: dir}
	}
	const jsonc = "\xef\xbb\xbf" + `{// the model
	  "model": "local/Local LLM", "provider": {"local": {"models": {"Local LLM": {}}}}}`

	// Only opencode.jsonc: read as JSONC, with a byte order mark and a space in the name.
	only := t.TempDir()
	write(only, "opencode.jsonc", jsonc)
	e := env(only)
	if got := e.OpenCodeConfigFile(); filepath.Base(got) != "opencode.jsonc" {
		t.Fatalf("file %q", got)
	}
	if got, err := openCodeConfigModel(e.OpenCodeConfigFile(), "local"); err != nil || got != "Local LLM" {
		t.Fatalf("jsonc default %q %v", got, err)
	}
	// A variant after # is dropped, as in the listing.
	write(only, "opencode.jsonc", `{"model":"local/m#fast"}`)
	if got, _ := openCodeConfigModel(e.OpenCodeConfigFile(), "local"); got != "m" {
		t.Fatalf("variant %q", got)
	}

	// Both files: opencode.json wins, whatever opencode.jsonc says.
	both := t.TempDir()
	write(both, "opencode.json", `{"model":"local/from-json"}`)
	write(both, "opencode.jsonc", `{"model":"local/from-jsonc"}`)
	e = env(both)
	if got, _ := openCodeConfigModel(e.OpenCodeConfigFile(), "local"); got != "from-json" {
		t.Fatalf("both files: %q", got)
	}

	// opencode.json exists but cannot be read: an error naming that file, no fall to opencode.jsonc.
	broken := t.TempDir()
	write(broken, "opencode.json", `{"model": [`)
	write(broken, "opencode.jsonc", `{"model":"local/from-jsonc"}`)
	e = env(broken)
	got, err := openCodeConfigModel(e.OpenCodeConfigFile(), "local")
	if got != "" || err == nil || !strings.Contains(err.Error(), "opencode.json ") || strings.Contains(err.Error(), broken) {
		t.Fatalf("unreadable file: %q %v", got, err)
	}

	// Neither exists: nothing, no error.
	if got, err := openCodeConfigModel(env(t.TempDir()).OpenCodeConfigFile(), "local"); got != "" || err != nil {
		t.Fatalf("no file: %q %v", got, err)
	}
}
