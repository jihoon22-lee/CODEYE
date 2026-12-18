package executor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TC-1527: a managed OpenCode call's data home (OpenCodeDataHome) is set as
// XDG_DATA_HOME only when it is an existing directory inside the workspace
// root, below it, outside every protected path, for a managed call; a
// shared login, a command that is not an OpenCode call, a relative path, the
// workspace root itself and a directory outside it are refused before
// anything runs.
func TestOpenCodeDataHome(t *testing.T) {
	key := &ModelProvider{ID: "anthropic", APIKey: strings.Repeat("k", 24)}
	ws := newWorkspace(t)
	data := filepath.Join(ws, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	spec := helperSpec(t, ws, "env")
	spec.OpenCodeModel, spec.OpenCodeProvider, spec.OpenCodeDataHome = "anthropic/claude-sonnet-5-5", key, data
	p, err := prepare(spec)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if got, want := p.env["XDG_DATA_HOME"], data; got != want {
		resolved, _ := filepath.EvalSymlinks(want)
		if got != resolved {
			t.Fatalf("XDG_DATA_HOME=%q, want %q", got, want)
		}
	}
	// Without it a managed call keeps OpenCode's default under its home.
	spec.OpenCodeDataHome = ""
	if p, err := prepare(spec); err != nil || p.env["XDG_DATA_HOME"] != "" {
		t.Fatalf("%+v %q", err, p.env["XDG_DATA_HOME"])
	}
	outside := t.TempDir()
	protected := filepath.Join(ws, "snapshot")
	if err := os.Mkdir(protected, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		edit func(*Spec)
	}{
		{"relative", func(s *Spec) { s.OpenCodeDataHome = "data" }},
		{"outside the workspace", func(s *Spec) { s.OpenCodeDataHome = outside }},
		{"the workspace root", func(s *Spec) { s.OpenCodeDataHome = ws }},
		{"missing", func(s *Spec) { s.OpenCodeDataHome = filepath.Join(ws, "missing") }},
		{"not an OpenCode call", func(s *Spec) { s.OpenCodeModel, s.OpenCodeProvider = "", nil }},
		{"protected", func(s *Spec) {
			s.OpenCodeDataHome = protected
			s.WorkspaceRoot, s.Dir = data, data
			s.ProtectedRoots = []string{protected}
		}},
		{"shared login", func(s *Spec) {
			s.OpenCodeProvider = nil
			s.OpenCodeShare = &OpenCodeShare{Mode: LoginHome, Home: t.TempDir()}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := helperSpec(t, ws, "env")
			s.OpenCodeModel, s.OpenCodeProvider, s.OpenCodeDataHome = "anthropic/claude-sonnet-5-5", key, data
			c.edit(&s)
			if _, err := prepare(s); err == nil || (err.code != "invalid_opencode_data_home" && c.name != "protected") {
				t.Fatalf("accepted or refused for another reason: %+v", err)
			}
		})
	}
}
