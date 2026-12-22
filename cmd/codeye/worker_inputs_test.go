package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The node facts of an attempt (A97): per-worker values do not count, tool
// versions and identities, the effective model settings and the worker
// build do, and no credential is read into them.
func TestAttemptEnvironmentFacts(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "staticcheck")
	if err := os.WriteFile(tool, []byte("v1"), 0o700); err != nil {
		t.Fatal(err)
	}
	cred := filepath.Join(dir, "credential")
	if err := os.WriteFile(cred, []byte("secret-model-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(workerID string, versions map[string]string, cfg opencode.Config) string {
		t.Helper()
		model := &instanceModelCaller{static: cfg}
		paths := &workerRuntimePaths{caller: model}
		h := &workerproto.Hello{WorkerID: workerID, ScratchRoot: filepath.Join(dir, workerID), DataRoot: filepath.Join(dir, "data", workerID),
			TestTempRoot: filepath.Join(dir, "t", workerID), AnalyzerTools: map[string]string{"staticcheck": tool}}
		paths.setFacts(h, versions, []string{"ruff:not_configured"})
		scratch := filepath.Join(dir, "scratch-"+workerID)
		model.prepareAttempt(scratch)
		doc, err := paths.attemptEnvironment(scratch)
		if err != nil {
			t.Fatal(err)
		}
		return string(doc)
	}
	cfg := opencode.Config{Model: "anthropic/claude-sonnet-5-5", Effort: "high", CredentialFile: cred}
	v1 := map[string]string{"staticcheck": "2026.1"}
	base := env("w1", v1, cfg)
	if strings.Contains(base, "secret-model-key") || !strings.Contains(base, `"credential_present":true`) {
		t.Fatalf("credential: %s", base)
	}
	if got := env("w2", v1, cfg); got != base {
		t.Fatalf("per-worker values counted:\n%s\n%s", base, got)
	}
	if got := env("w1", map[string]string{"staticcheck": "2026.2"}, cfg); got == base {
		t.Fatal("a new tool version is a new environment")
	}
	other := cfg
	other.Effort = "medium"
	if got := env("w1", v1, other); got == base {
		t.Fatal("a new model effort is a new environment")
	}
	if err := os.WriteFile(tool, []byte("v2 binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := env("w1", v1, cfg); got == base {
		t.Fatal("a replaced tool file is a new environment")
	}
	// The credential's routing decides which server answers; its key never
	// enters. Re-pointing the endpoint is a new environment.
	routed := filepath.Join(dir, "routed")
	writeCred := func(baseURL string) {
		body := `{"schema_version":"` + opencode.CredentialSchema + `","provider":"anthropic","api_key":"secret-model-key-routed","base_url":"` + baseURL + `"}`
		if err := os.WriteFile(routed, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeCred("https://one.example")
	rc := cfg
	rc.CredentialFile = routed
	first := env("w1", v1, rc)
	if strings.Contains(first, "secret-model-key-routed") || !strings.Contains(first, `"base_url":"https://one.example"`) {
		t.Fatalf("routing: %s", first)
	}
	writeCred("https://two.example")
	if got := env("w1", v1, rc); got == first {
		t.Fatal("a re-pointed credential is a new environment")
	}
	// The Java classpath catalog and the CA bundle count by content.
	catalog := filepath.Join(dir, "catalog.json")
	if err := os.WriteFile(catalog, []byte(`{"jars":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	withCatalog := func() string {
		t.Helper()
		model := &instanceModelCaller{static: cfg}
		paths := &workerRuntimePaths{caller: model}
		h := &workerproto.Hello{WorkerID: "w1", JavaClasspathCatalog: catalog, AnalyzerTools: map[string]string{"staticcheck": tool}}
		paths.setFacts(h, v1, nil)
		model.prepareAttempt(filepath.Join(dir, "s"))
		doc, err := paths.attemptEnvironment(filepath.Join(dir, "s"))
		if err != nil {
			t.Fatal(err)
		}
		return string(doc)
	}
	before := withCatalog()
	if err := os.WriteFile(catalog, []byte(`{"jars":["lib.jar"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if withCatalog() == before {
		t.Fatal("a changed classpath catalog is a new environment")
	}
	if (&workerRuntimePaths{}).facts != nil {
		t.Fatal("unexpected facts")
	}
	if _, err := (&workerRuntimePaths{}).attemptEnvironment(dir); err == nil {
		t.Fatal("no handlers built: no facts")
	}
}

// The operator's browser counts by the program that lies there, not by its
// path alone.
func TestAttemptEnvironmentKeysTheBrowserByItsFile(t *testing.T) {
	dir := t.TempDir()
	browser := filepath.Join(dir, "chrome")
	env := func(body string) string {
		t.Helper()
		if err := os.WriteFile(browser, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		paths := &workerRuntimePaths{}
		paths.setFacts(&workerproto.Hello{BrowserExecutable: browser}, nil, nil)
		doc, err := paths.attemptEnvironment(dir)
		if err != nil {
			t.Fatal(err)
		}
		return string(doc)
	}
	if first := env("one build"); env("another build of it") == first {
		t.Fatal("a replaced browser is a new environment")
	}
}

// The service's OpenCode copy counts by its release and SHA-256: taking the
// same bytes again under another path and time (a refresh, or the move to a
// digest-named folder) is the same environment, other bytes are not.
func TestAttemptEnvironmentKeysTheOpenCodeCopyByDigest(t *testing.T) {
	dir := t.TempDir()
	scratch := filepath.Join(dir, "scratch")
	env := func(copyFile, version, sum string) string {
		t.Helper()
		rec := &instance.OpenCodeCopy{Status: instance.OpenCodeCopyKept, Path: copyFile, Version: version, SHA256: sum}
		model := &instanceModelCaller{scratch: scratch, caller: opencode.Config{Executable: copyFile, Model: "anthropic/m"}, copy: rec}
		paths := &workerRuntimePaths{caller: model}
		paths.setFacts(&workerproto.Hello{ModelExecutable: copyFile}, nil, nil)
		doc, err := paths.attemptEnvironment(scratch)
		if err != nil {
			t.Fatal(err)
		}
		return string(doc)
	}
	write := func(name, body string, mod time.Time) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o500); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
		return path
	}
	first := write("bin/aaaa/opencode", "release bytes", time.Unix(1_700_000_000, 0))
	again := write("bin/bbbb/opencode", "release bytes padded", time.Unix(1_800_000_000, 0))
	base := env(first, "2.4.5", "sum-a")
	if strings.Contains(base, first) || !strings.Contains(base, `"sha256":"sum-a"`) {
		t.Fatalf("the copy's path is in the facts: %s", base)
	}
	if got := env(again, "2.4.5", "sum-a"); got != base {
		t.Fatalf("the same release under another path and time is a new environment:\n%s\n%s", base, got)
	}
	if got := env(again, "2.4.5", "sum-b"); got == base {
		t.Fatal("other bytes are a new environment")
	}
	if got := env(again, "2.4.6", "sum-a"); got == base {
		t.Fatal("another release is a new environment")
	}
}

// Every hello and model configuration field is decided for the analysis
// input key: a new field fails here until it is listed with how it counts.
func TestHelloFieldsDecided(t *testing.T) {
	decided(t, reflect.TypeFor[workerproto.Hello](), helloFields)
}

func TestModelConfigFieldsDecided(t *testing.T) {
	decided(t, reflect.TypeFor[opencode.Config](), modelConfigFields)
}

func decided(t *testing.T, typ reflect.Type, fields map[string]string) {
	t.Helper()
	seen := map[string]bool{}
	for i := range typ.NumField() {
		f := typ.Field(i)
		seen[f.Name] = true
		if fields[f.Name] == "" {
			t.Errorf("%s.%s is not decided for the analysis input key", typ.Name(), f.Name)
		}
	}
	for name := range fields {
		if !seen[name] {
			t.Errorf("%s has no field %s any more", typ.Name(), name)
		}
	}
}

// The build hash is of the running image, read at start.
func TestWorkerBuildIsTheRunningImage(t *testing.T) {
	path, err := buildImage()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" && path != "/proc/self/exe" {
		t.Fatalf("image %s", path)
	}
	primeWorkerBuild()
	if d, err := workerBuild(); err != nil || len(d) != 64 {
		t.Fatalf("%q %v", d, err)
	}
}
