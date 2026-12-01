package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// TC-371: --config is removed from the operator command's arguments, with
// both spellings and without touching a value that follows "--".
func TestSplitConfigFlag(t *testing.T) {
	for _, c := range []struct {
		in       []string
		path     string
		rest     []string
		wantFail bool
	}{
		{[]string{"--name", "A", "--config", "/c.json"}, "/c.json", []string{"--name", "A"}, false},
		{[]string{"--config=/c.json", "--admin"}, "/c.json", []string{"--admin"}, false},
		{[]string{"-config", "/c.json"}, "/c.json", nil, false},
		{[]string{"--name", "--config"}, "", nil, true},
		{[]string{"--config="}, "", nil, true},
		{[]string{"--name", "x", "--", "--config"}, "", []string{"--name", "x", "--", "--config"}, false},
		{[]string{"--configure", "x"}, "", []string{"--configure", "x"}, false},
	} {
		path, rest, err := splitConfigFlag(c.in)
		if (err != nil) != c.wantFail || path != c.path || !slices.Equal(rest, c.rest) {
			t.Errorf("%v: path %q rest %v err %v", c.in, path, rest, err)
		}
	}
}

// TC-371: without CODEYE_DATABASE_URL the operator commands use the service
// installation's database. A missing default configuration and a stopped
// managed database are reported with what to do; nothing is started.
func TestOperatorCommandsUseServiceDatabase(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths and service processes")
	}
	t.Setenv("CODEYE_DATABASE_URL", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	opened := false
	prev := openStore
	openStore = func(context.Context) (*postgres.Store, error) {
		opened = true
		return nil, os.ErrInvalid
	}
	t.Cleanup(func() { openStore = prev })

	code, _, stderr := cli(t, "user", "list")
	if code != 2 || !strings.Contains(stderr, "run codeye up first") || !strings.Contains(stderr, filepath.Join("codeye", "config.json")) || !strings.Contains(stderr, "CODEYE_DATABASE_URL") {
		t.Fatalf("no configuration: code %d %q", code, stderr)
	}

	base := t.TempDir()
	state := filepath.Join(base, "state")
	cfg := filepath.Join(base, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"schema_version":"0.1","state_dir":"`+state+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"user", "list", "--config", cfg},
		{"user", "create", "--name", "A", "--config", cfg},
		{"login-link", "--user", "u", "--config", cfg},
		{"pool", "list", "--config", cfg},
		{"node", "list", "--config", cfg},
	} {
		code, _, stderr := cli(t, args...)
		if code != 1 || !strings.Contains(stderr, "the service's database is not running") || !strings.Contains(stderr, "codeye start") {
			t.Fatalf("%v: code %d %q", args, code, stderr)
		}
	}
	if opened {
		t.Fatal("a store was opened although the service's database is not running")
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("the failed command created the state directory: %v", err)
	}
	// An external-mode installation names the variable it needs.
	ext := filepath.Join(base, "external.json")
	if err := os.WriteFile(ext, []byte(`{"schema_version":"0.1","state_dir":"`+state+`","database":{"mode":"external"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := cli(t, "user", "list", "--config", ext); code != 1 || !strings.Contains(stderr, "CODEYE_DATABASE_URL") {
		t.Fatalf("external: code %d %q", code, stderr)
	}
	// A bad flag value is a usage error, not a database error.
	if code, _, stderr := cli(t, "user", "list", "--config"); code != 2 || !strings.Contains(stderr, "--config needs a path") {
		t.Fatalf("bare --config: code %d %q", code, stderr)
	}
	// With CODEYE_DATABASE_URL set and no --config the variable still decides.
	t.Setenv("CODEYE_DATABASE_URL", "postgres://example.invalid/codeye")
	if code, _, _ := cli(t, "user", "list"); code != 1 || !opened {
		t.Fatalf("the URL was not used: code %d opened %v", code, opened)
	}
}
