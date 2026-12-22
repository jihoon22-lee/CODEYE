package main

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

// TestMain points the per-user state and configuration directories at a
// temporary directory, so a command under test that falls back to its
// defaults never creates files in the home directory of whoever runs the
// tests. Tests that need specific directories still set their own.
func TestMain(m *testing.M) {
	// The worker's isolated space starts its own executable again.
	if len(os.Args) > 1 && (os.Args[1] == space.InitCommand || os.Args[1] == space.LoadCommand) {
		os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
	}
	dir, err := os.MkdirTemp("", "codeye-cmd-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, name := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME"} {
		os.Setenv(name, dir)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
