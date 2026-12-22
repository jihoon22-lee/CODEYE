package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// The live tests drive a real OpenCode 2.x executable against servers on
// loopback. They are an explicit opt-in and never a paid call:
// CODEYE_TEST_OPENCODE_BIN is the executable.

// liveBin is the executable of the live tests and its release, or the test
// is skipped.
func liveBin(t *testing.T) (bin, release string) {
	t.Helper()
	bin = os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" {
		t.Skip("not requested (CODEYE_TEST_OPENCODE_BIN)")
	}
	release = liveVersion(t, bin)
	if releaseMajor(release) < serverGeneration {
		t.Skipf("OpenCode %q: sessions need %d.x", release, serverGeneration)
	}
	return bin, release
}

// liveKeyConfig is a key credential for the loopback Messages server at
// base, called through the real binary.
func liveKeyConfig(t *testing.T, bin, base string) Config {
	t.Helper()
	key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-`+"0123456789"+`","base_url":"`+base+`/v1"}`, 0o600)
	return Config{Executable: bin, Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Timeout: 2 * time.Minute}
}

// sealedLiveEnv is the whole environment of a run of the real binary in a
// live test: a temporary home, the updater off, the adapter's offline
// variables, and nothing inherited (the real home and configuration are not
// reachable, and the binary cannot update itself or write under them).
func sealedLiveEnv(home string) []string {
	return []string{"HOME=" + home, "TMPDIR=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"), "OPENCODE_DISABLE_AUTOUPDATE=1",
		// The adapter's environment for the same reasons: nothing but the
		// loopback upstream is asked.
		"DO_NOT_TRACK=1", "OPENCODE_DISABLE_DEFAULT_PLUGINS=1", "OPENCODE_DISABLE_LSP_DOWNLOAD=1", "OPENCODE_DISABLE_MODELS_FETCH=1",
		"OPENCODE_DISABLE_PROJECT_CONFIG=1", "OPENCODE_DISABLE_EXTERNAL_SKILLS=1", "OPENCODE_DISABLE_CLAUDE_CODE=1",
		"npm_config_registry=" + executor.OpenCodeNpmRegistry, "PATH=/usr/bin:/bin"}
}

// liveVersion is the release the binary answers to --version, run in the
// sealed environment.
func liveVersion(t *testing.T, bin string) string {
	t.Helper()
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Dir, cmd.Env = home, sealedLiveEnv(home)
	out, _ := cmd.Output()
	version, _ := ParseVersion(string(out))
	return version
}

// liveSource is a project of two files.
type liveSource struct{}

func (liveSource) Files() []explore.File {
	return []explore.File{{Path: "app/charge.go", Size: 64}, {Path: "app/refund.go", Size: 64}}
}

func (liveSource) Lines(p string) ([]string, string, error) {
	if p != "app/charge.go" && p != "app/refund.go" {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("// %s line %d amount", filepath.Base(p), i))
	}
	return lines, "", nil
}

// serveTools is a running server of the file tools over src, closed with
// the test.
func serveTools(t *testing.T, src explore.Source) *stagetools.Server {
	t.Helper()
	server, err := stagetools.Serve(t.Context(), stagetools.NewReadSet(src))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	return server
}

// offeredTools are the tool names of a request body in any of the three
// wire shapes (chat completions nest the name under function).
func offeredTools(body []byte) []string {
	var request struct {
		Tools []struct {
			Name     string `json:"name"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	_ = json.Unmarshal(body, &request)
	var names []string
	for _, tool := range request.Tools {
		names = append(names, tool.Name+tool.Function.Name)
	}
	return names
}
