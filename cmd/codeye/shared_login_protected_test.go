package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// A project folder may not be or contain the OpenCode credential store in any
// mode, and a shared login adds the directories its calls read and write:
// for store the OpenCode directory of the data home, for home also the
// account's OpenCode configuration, state and installation directories. This
// list is the source protection of an attempt, not the executor's protected
// roots of a call.
func TestSharedLoginDirectoriesAreNeverAnalysisSources(t *testing.T) {
	for _, c := range []struct {
		login     string
		protected []string
		free      []string
	}{
		{"", []string{".local/share/opencode"}, []string{".config/opencode", ".local/state/opencode", ".cache/opencode", ".opencode"}},
		{"store", []string{".local/share/opencode"}, []string{".config/opencode", ".local/state/opencode", ".cache/opencode", ".opencode"}},
		{"home", []string{".local/share/opencode", ".config/opencode", ".local/state/opencode", ".cache/opencode", ".opencode"}, nil},
	} {
		root := t.TempDir()
		home := filepath.Join(root, "home")
		for _, dir := range []string{".local/share/opencode", ".config/opencode", ".local/state/opencode", ".cache/opencode", ".opencode"} {
			if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		state, service := filepath.Join(root, "state"), filepath.Join(root, "service.json")
		login := ""
		if c.login != "" {
			login = fmt.Sprintf(`,"opencode_login":%q`, c.login)
		}
		body := fmt.Sprintf(`{"schema_version":"0.1","database":{"mode":"external"},"agent":{"model":{"opencode":%q,"name":"openai/gpt-6.2-sol"%s}}}`,
			filepath.Join(root, "opencode"), login)
		if err := os.WriteFile(service, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		env := instance.ModelEnv{Home: home, Getenv: func(string) string { return "" }}
		worker := &instanceModelCaller{settings: localModelSettings(service, state, env)}
		protected := worker.prepareAttempt(filepath.Join(root, "attempt"))
		// The project path of a local folder is slash-separated on every OS
		// (ResolveLocal refuses any other form), so the names go in as written.
		for _, dir := range c.protected {
			if err := source.CheckProtected(home, dir, protected); !errors.Is(err, source.ErrHoldsProtected) {
				t.Errorf("%q: %s is not protected: %v", c.login, dir, err)
			}
		}
		for _, dir := range c.free {
			if err := source.CheckProtected(home, dir, protected); err != nil {
				t.Errorf("%q: %s is protected without need: %v", c.login, dir, err)
			}
		}
	}
	// The flags path (no service configuration) protects them the same way.
	store := filepath.Join(t.TempDir(), "data")
	if got := sharedLoginPaths("store", store, "", "", ""); len(got) != 1 || got[0] != filepath.Join(store, "opencode") {
		t.Fatalf("%v", got)
	}
	if got := sharedLoginPaths("", store, "/home/x", store, ""); len(got) != 0 {
		t.Fatalf("a managed call protects shared directories: %v", got)
	}
}

// A service configuration that cannot be loaded does not say which login mode
// is set, so everything any shared mode reads is protected.
func TestUnreadableServiceConfigProtectsEverySharedDirectory(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	for _, dir := range []string{".local/share/opencode", ".config/opencode", ".local/state/opencode", ".cache/opencode", ".opencode"} {
		if err := os.MkdirAll(filepath.Join(home, filepath.FromSlash(dir)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	service := filepath.Join(root, "service.json")
	if err := os.WriteFile(service, []byte(`{"schema_version":`), 0o600); err != nil {
		t.Fatal(err)
	}
	env := instance.ModelEnv{Home: home, Getenv: func(string) string { return "" }}
	worker := &instanceModelCaller{settings: localModelSettings(service, filepath.Join(root, "state"), env)}
	protected := worker.prepareAttempt(filepath.Join(root, "attempt"))
	for _, dir := range []string{".local/share/opencode", ".config/opencode", ".local/state/opencode", ".cache/opencode", ".opencode"} {
		if err := source.CheckProtected(home, dir, protected); !errors.Is(err, source.ErrHoldsProtected) {
			t.Errorf("%s is not protected: %v", dir, err)
		}
	}
}
