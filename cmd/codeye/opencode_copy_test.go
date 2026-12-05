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

// TC-929: a worker of the service checks the copy before every call, not
// only when its attempt starts: a copy replaced or written in place during
// the attempt (even with its size and modification time kept) is not run;
// that call and the later ones run the source with the limitation.
func TestWorkerChecksTheCopyBeforeEachCall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-in")
	}
	instance.CopyLauncherScripts = true
	t.Cleanup(func() { instance.CopyLauncherScripts = false })
	base := t.TempDir()
	state, service := filepath.Join(base, "state"), filepath.Join(base, "service.json")
	source := filepath.Join(base, "bin", "opencode")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("#!/bin/sh\necho '1.19.6'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(service, []byte(`{"schema_version":"0.1","state_dir":"`+state+`","database":{"mode":"external"},"agent":{"model":{"name":"opencode/big-pickle","opencode":"`+source+`"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	layout := instance.Layout{Root: state}
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	rec, err := instance.TakeOpenCodeCopy(t.Context(), layout, source)
	if err != nil {
		t.Fatal(err)
	}
	worker := &instanceModelCaller{settings: localModelSettings(service, state, instance.ModelEnv{Home: filepath.Join(base, "home")})}
	scratch := filepath.Join(base, "attempt")
	worker.prepareAttempt(scratch)
	for range 3 {
		if got := worker.checked(scratch); got.Executable != rec.Path || got.CopyUnused {
			t.Fatalf("intact copy: %+v", got)
		}
	}
	// Written in place, same size, modification time set back.
	info, err := os.Stat(rec.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(rec.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rec.Path, []byte("#!/bin/sh\necho '9.9.99'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(rec.Path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got := worker.checked(scratch); got.Executable != source || !got.CopyUnused {
			t.Fatalf("changed copy: %+v", got)
		}
	}
	// The next attempt resolves again and still does not run it.
	worker.prepareAttempt(filepath.Join(base, "attempt-2"))
	if got := worker.checked(filepath.Join(base, "attempt-2")); got.Executable != source || !got.CopyUnused {
		t.Fatalf("next attempt: %+v", got)
	}
}

// TC-929: up and start take the service's copy of OpenCode once, keep it when
// the configured executable changes (and say so), take a new one only on
// --refresh-opencode, and fall back to the configured executable with the
// limitation when the copy cannot be taken.
func TestUpKeepsTheOpenCodeCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-in")
	}
	instance.CopyLauncherScripts = true
	t.Cleanup(func() { instance.CopyLauncherScripts = false })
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
	keepErr := func(refresh bool) (string, error) {
		t.Helper()
		var out bytes.Buffer
		err := keepOpenCodeCopy(t.Context(), cfg, layout, refresh, &out)
		return out.String(), err
	}
	keep := func(refresh bool) string {
		t.Helper()
		out, err := keepErr(refresh)
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return out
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
	again, _ := instance.ReadOpenCodeCopy(layout)
	if again.Version != "2.4.5" || again.SHA256 == rec.SHA256 {
		t.Fatalf("%+v", again)
	}

	// A refresh whose source fails the version check is an error and keeps
	// the copy in use and its record.
	write("not a release")
	if out, err := keepErr(true); err == nil || !strings.Contains(out, "no new copy of "+source+" was taken") || !strings.Contains(out, "keeps its copy (OpenCode 2.4.5") {
		t.Fatalf("failed refresh: %v %s", err, out)
	}
	if kept, _ := instance.ReadOpenCodeCopy(layout); *kept != *again {
		t.Fatalf("record changed: %+v", kept)
	}
	if m := resolved(); m.OpenCode != again.Path || m.Caller().CopyUnused {
		t.Fatalf("%+v", m)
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

	// A refresh that fails with the corrupt copy is an error; calls stay on
	// the configured executable with the limitation.
	if out, err := keepErr(true); err == nil || !strings.Contains(out, "no new copy") || !strings.Contains(out, "the copy is not used") {
		t.Fatalf("failed refresh: %v %s", err, out)
	}
	if m := resolved(); m.OpenCode != source || !m.Caller().CopyUnused {
		t.Fatalf("%+v", m)
	}

	// A first copy that fails is not an error of up or start: calls run the
	// configured executable with the limitation, and the next start tries
	// again.
	layout = instance.Layout{Root: filepath.Join(base, "state-2")}
	if out := keep(false); !strings.Contains(out, "could not keep a copy of "+source) || !strings.Contains(out, instance.LimOpenCodeCopyUnused) {
		t.Fatalf("first copy failed: %s", out)
	}
	write("1.19.6")
	if out := keep(false); !strings.Contains(out, "the service runs its copy of "+source) {
		t.Fatalf("retry: %s", out)
	}
}
