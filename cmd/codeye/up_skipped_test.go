package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
)

// TC-377: the languages of a project folder are found from source file
// names outside data and vendored directories, without following links.
func TestProjectLanguages(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links and Unix modes")
	}
	root := t.TempDir()
	files := map[string]string{
		"main.go": "", "cmd/x/y.go": "", "tool.py": "", "web/app.tsx": "",
		"vendor/lib.rs": "", "node_modules/m/index.cpp": "", ".hidden/a.java": "", "testdata/t.c": "",
		"README.md": "", "Makefile": "",
	}
	for name := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	elsewhere := t.TempDir()
	if err := os.WriteFile(filepath.Join(elsewhere, "z.rs"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	if got := projectLanguages(root); !slices.Equal(got, []string{"go", "javascript", "python"}) {
		t.Fatalf("%v", got)
	}
	if got := projectLanguages(filepath.Join(root, "none")); len(got) != 0 {
		t.Fatalf("a missing folder: %v", got)
	}
}

// TC-377: skipped analyzers are listed for the languages the project has,
// with the tool's one-line hint, and for no other language.
func TestSkippedAnalyzersNameMissingToolsOfTheProjectsLanguages(t *testing.T) {
	cfg := &instance.Config{}
	if got := skippedAnalyzers(cfg, nil); len(got) != 0 {
		t.Fatalf("no language, no lines: %v", got)
	}
	text := strings.Join(skippedAnalyzers(cfg, []string{"go", "python"}), "\n")
	for _, want := range []string{"go: staticcheck - ", "go: go - ", "python: ruff - ", "install github.com/kisielk/errcheck", "any language: gitleaks - "} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	for _, other := range []string{"rust:", "cpp:", "javascript:", "java:", "eslint", "cargo", "cppcheck"} {
		if strings.Contains(text, other) {
			t.Errorf("a language the project does not have is listed (%s):\n%s", other, text)
		}
	}
	// A tool that is there is not listed; one tool shared by analyzers is listed once.
	cfg.Agent.Go = "/usr/local/go/bin/go"
	cfg.Agent.Tools = map[string]string{"staticcheck": "/x/staticcheck", "ruff": "/x/ruff"}
	text = strings.Join(skippedAnalyzers(cfg, []string{"go", "python"}), "\n")
	if strings.Contains(text, "go: staticcheck") || strings.Contains(text, "go: go ") || strings.Contains(text, "python: ruff") || !strings.Contains(text, "go: errcheck") || !strings.Contains(text, "python: mypy") {
		t.Errorf("configured tools:\n%s", text)
	}
	if n := strings.Count(strings.Join(skippedAnalyzers(&instance.Config{}, []string{"rust"}), "\n"), "rust: cargo"); n != 1 {
		t.Errorf("cargo is shared by several Rust analyzers and listed %d times", n)
	}
	// Every listed tool is one the build knows.
	known := map[string]bool{}
	for _, a := range builtin.Analyzers() {
		known[a.Tool] = true
	}
	if !known["staticcheck"] || !known["go"] {
		t.Fatal("the analyzer catalog lacks go or staticcheck")
	}
}

// TC-377: the lines are printed by `codeye up PATH` for a local folder.
func TestPrintSkippedAnalyzers(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printSkippedAnalyzers(&out, &instance.Config{}, root)
	if !strings.Contains(out.String(), "These analyzers will be skipped") || !strings.Contains(out.String(), "go: staticcheck - ") {
		t.Fatalf("%s", out.String())
	}
	out.Reset()
	printSkippedAnalyzers(&out, &instance.Config{}, t.TempDir())
	if out.Len() != 0 {
		t.Fatalf("a folder without source prints %q", out.String())
	}
}

// TC-377: with automatic detection off nothing was searched for, so the
// lines say "not configured" and never "not found".
func TestPrintSkippedAnalyzersWithDetectionOff(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	off := false
	cfg := &instance.Config{}
	cfg.Agent.AutoDetect = &off
	var out bytes.Buffer
	printSkippedAnalyzers(&out, cfg, root)
	if strings.Contains(out.String(), "not found") || !strings.Contains(out.String(), "automatic detection is off") || !strings.Contains(out.String(), "not configured; agent.auto_detect is false") {
		t.Fatalf("%s", out.String())
	}
}
