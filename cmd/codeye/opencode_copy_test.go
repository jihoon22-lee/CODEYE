package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-929: up and start take the service's copy of OpenCode once, keep it when
// the configured executable changes (and say so), take a new one only on
// --refresh-opencode, and fall back to the configured executable with the
// limitation when the copy cannot be taken.
func TestUpKeepsTheOpenCodeCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-in")
	}
	base := t.TempDir()
	state := filepath.Join(base, "state")
	source := filepath.Join(base, "bin", "opencode")
	write := func(answer string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte("#!/bin/sh\necho '"+answer+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("1.19.6")
	cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":"`+state+`","database":{"mode":"external"},"agent":{"model":{"name":"opencode/big-pickle","opencode":"`+source+`"}}}`), knownTools())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	instanceModelEnv = func() instance.ModelEnv { return instance.ModelEnv{Home: home} }
	t.Cleanup(func() { instanceModelEnv = instance.SystemModelEnv })
	layout := instance.Layout{Root: state}
	keep := func(refresh bool) string {
		t.Helper()
		var out bytes.Buffer
		keepOpenCodeCopy(t.Context(), cfg, layout, refresh, &out)
		return out.String()
	}
	resolved := func() *instance.ResolvedModel {
		t.Helper()
		m, err := instance.ResolveModel(cfg, layout, instanceModelEnv())
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	if out := keep(false); !strings.Contains(out, "the service runs its copy of "+source+" (OpenCode 1.19.6") {
		t.Fatalf("first up: %s", out)
	}
	rec, err := instance.ReadOpenCodeCopy(layout)
	if err != nil || rec == nil || rec.Status != instance.OpenCodeCopyKept {
		t.Fatalf("%+v %v", rec, err)
	}
	if m := resolved(); m.OpenCode != rec.Path || m.Caller().CopyUnused {
		t.Fatalf("%+v", m)
	}
	if args := strings.Join(resolvedModelArgs(resolved()), " "); !strings.Contains(args, "--opencode "+rec.Path) || strings.Contains(args, "--opencode-copy-unused") {
		t.Fatalf("agent args with the copy: %s", args)
	}

	// The configured executable is updated: the copy stays, the change is told.
	write("opencode v2.4.5")
	if out := keep(false); !strings.Contains(out, source+" changed") || !strings.Contains(out, "keeps its copy (OpenCode 1.19.6") {
		t.Fatalf("changed source: %s", out)
	}
	if m := resolved(); m.OpenCode != rec.Path {
		t.Fatalf("the service followed the source: %+v", m)
	}

	// The operator refreshes: the new release is copied after its check.
	if out := keep(true); !strings.Contains(out, "(OpenCode 2.4.5") {
		t.Fatalf("refresh: %s", out)
	}
	if again, _ := instance.ReadOpenCodeCopy(layout); again.Version != "2.4.5" || again.SHA256 == rec.SHA256 {
		t.Fatalf("%+v", again)
	}

	// A corrupt copy is refused and not replaced on its own.
	cur, _ := instance.ReadOpenCodeCopy(layout)
	if err := os.Chmod(cur.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cur.Path, []byte("#!/bin/sh\necho 9.9.9\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if out := keep(false); !strings.Contains(out, "the copy is not used (the copy no longer matches its recorded SHA-256)") {
		t.Fatalf("corrupt copy: %s", out)
	}
	if m := resolved(); m.OpenCode != source || !m.Caller().CopyUnused {
		t.Fatalf("%+v", m)
	}
	// The agent is told, and its workers carry the limitation.
	if args := strings.Join(resolvedModelArgs(resolved()), " "); !strings.Contains(args, "--opencode "+source+" ") || !strings.Contains(args, "--opencode-copy-unused") {
		t.Fatalf("agent args without the copy: %s", args)
	}
	if !workerModel(&workerproto.Hello{ModelExecutable: source, ModelCopyUnused: true}).CopyUnused {
		t.Fatal("the worker lost the limitation")
	}

	// A refresh from an executable that fails its version check keeps the
	// service on the configured executable with the limitation.
	write("not a release")
	if out := keep(true); !strings.Contains(out, "could not keep a copy of "+source) || !strings.Contains(out, instance.LimOpenCodeCopyUnused) {
		t.Fatalf("failed refresh: %s", out)
	}
	if m := resolved(); m.OpenCode != source || !m.Caller().CopyUnused {
		t.Fatalf("%+v", m)
	}
}
