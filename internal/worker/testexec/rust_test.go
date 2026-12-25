package testexec

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/rustpack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

const sourcePackage = "[package]\nname='outer'\nversion='0.1.0'\nedition='2021'\n"
const subPackage = "[package]\nname='nested'\nversion='0.1.0'\nedition='2021'\n"

func TestNestedLibraryDoesNotAddOuterDocTests(t *testing.T) {
	fx := packtest.NewFixture(t, "", map[string]string{
		"Cargo.toml": sourcePackage, "src/main.rs": "fn main() {}",
		".config/nextest.toml": "[profile.default]\n",
		"demo/Cargo.toml":      subPackage, "demo/src/lib.rs": "pub fn sample() {}",
		"demo/.config/nextest.toml": "[profile.default]\n",
	}, domain.Scope{Kind: "full"})
	got, err := plans(fx.Job)
	if err != nil || len(got) != 3 || got[0].spec.Key != nextestKey || got[1].spec.Key != nextestKey+".m01" || got[2].spec.Key != rustKey+".m01" || !slices.Equal(got[2].args, []string{"--doc"}) {
		t.Fatalf("unexpected targets %+v %v", got, err)
	}
}

// Both projects run with Cargo offline, including the fetch command.
// The second has a private file-based registry with a single local crate.
func TestNestedApplicationUsesItsGeneratedLock(t *testing.T) {
	cargo := os.Getenv("CODEYE_TEST_CARGO")
	if cargo == "" || runtime.GOOS != "linux" {
		t.Skip("needs a real cargo and Linux isolation")
	}
	for _, local := range []bool{false, true} {
		t.Run(map[bool]string{false: "no registry", true: "local registry"}[local], func(t *testing.T) { checkNestedApplication(t, cargo, local) })
	}
}

func checkNestedApplication(t *testing.T, cargo string, local bool) {
	files := map[string]string{
		"Cargo.toml": sourcePackage, "src/main.rs": "fn main() {}",
		"demo/Cargo.toml": subPackage,
		"demo/src/lib.rs": "#[test]\nfn from_inner() { assert_eq!(1,1); }\n",
	}
	if local {
		addLocalRegistry(t, files)
	}
	fx := packtest.NewFixture(t, "", files, domain.Scope{Kind: "full"})
	job := fx.Job
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	job.AllowRepositoryCode, job.AllowDependencyFetch = true, true
	before, snap := packtest.TreeHash(t, job.Snapshot.WorkspaceDir), packtest.TreeHash(t, job.Snapshot.SnapshotDir)
	cache := t.TempDir()
	tests := New(nil, Config{Cargo: cargo, ToolPath: "/usr/bin:/bin", DependencyCacheRoot: cache})
	run, err := deps.Wrap(tests, deps.Config{CargoExecutable: cargo, RustConsumer: true, CacheRoot: cache}, deps.RustFetcher{})
	if err != nil {
		t.Fatal(err)
	}
	actual := &executor.Executor{}
	placed := filepath.Join(job.Snapshot.WorkspaceDir, "demo", "Cargo.lock")
	seen := map[string]int{}
	runner := fakeGoTestRunner(func(ctx context.Context, spec executor.Spec) executor.Result {
		spec.Env["CARGO_NET_OFFLINE"] = "true"
		for _, command := range []string{"check", "test"} {
			if slices.Contains(spec.Args, command) {
				lock, err := os.ReadFile(placed)
				if err != nil || !strings.Contains(string(lock), "nested") || strings.Contains(string(lock), "outer") ||
					!slices.Contains(spec.Args, "--locked") || !slices.Contains(spec.Args, "--offline") {
					t.Fatalf("%s: wrong or missing lock, %v", command, err)
				}
				if local != (spec.Env["CARGO_HOME"] == filepath.Join(cache, "rust", "cargo")) {
					t.Fatalf("%s used the wrong cache", command)
				}
				seen[command]++
			}
		}
		return actual.Run(ctx, spec)
	})
	ctx := t.Context()
	for _, key := range []string{"deps.rust", "deps.rust.m01"} {
		ready := run.Run(ctx, job, analysis.TaskSpec{Key: key}, runner)
		if local && key == "deps.rust.m01" {
			if ready.Status != domain.TaskSucceeded {
				t.Fatalf("%s %s %s", key, ready.Status, ready.Reason)
			}
			continue
		}
		if ready.Status != domain.TaskSkippedPolicy || ready.Reason != depdoc.ReasonNoDependencies {
			t.Fatalf("%s %s %s", key, ready.Status, ready.Reason)
		}
	}
	a, err := rustpack.New(rustpack.KindCheck, rustpack.Config{Cargo: cargo, ToolPath: "/usr/bin:/bin", DependencyCacheRoot: cache})
	if err != nil {
		t.Fatal(err)
	}
	result := packtest.RunTask(t, a, job, "cargo-check.m01", runner)
	if result.Status != domain.TaskSucceeded || seen["check"] != 1 {
		t.Fatalf("check %s/%s seen %v", result.Status, result.Reason, seen)
	}
	if _, err := os.Lstat(placed); !os.IsNotExist(err) {
		t.Fatalf("check left a lock: %v", err)
	}
	result = run.Run(ctx, job, analysis.TaskSpec{Key: "test.rust.m01"}, runner)
	if result.Status == domain.TaskUnsupported && result.Reason == isolationUnavailable {
		assertNoTestRun(t, result)
		t.Skip("test isolation unavailable")
	}
	if result.Status != domain.TaskSucceeded || seen["test"] != 1 {
		t.Fatalf("test %s/%s seen %v", result.Status, result.Reason, seen)
	}
	if packtest.TreeHash(t, job.Snapshot.WorkspaceDir) != before || packtest.TreeHash(t, job.Snapshot.SnapshotDir) != snap {
		t.Error("workspace or snapshot changed")
	}
	// A later command must never overwrite a file another step created.
	if err := os.WriteFile(placed, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	home, _, release, err := a.PrepareModule(job, "test.rust.m01", rustKey, "demo")
	b, _ := os.ReadFile(placed)
	if err == nil || home != "" || release != nil || string(b) != "keep" {
		t.Fatal("overwrote a workspace lock")
	}
}

func addLocalRegistry(t *testing.T, files map[string]string) {
	t.Helper()
	files["demo/Cargo.toml"] += `[dependencies]
codeye_fixture_dep="1.0.0"
`
	files["demo/src/lib.rs"] = "#[test]\nfn from_registry() { assert_eq!(codeye_fixture_dep::value(),42); }\n"
	files["demo/.cargo/config.toml"] = `[source.crates-io]
replace-with="local"
[source.local]
local-registry="registry"
`
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	const id = "codeye_fixture_dep-1.0.0"
	for _, entry := range []struct{ name, body string }{
		{"Cargo.toml", `[package]
name="codeye_fixture_dep"
version="1.0.0"
edition="2021"
`},
		{"src/lib.rs", "pub fn value() -> u32 {42}\n"},
	} {
		if err := tw.WriteHeader(&tar.Header{Name: id + "/" + entry.name, Mode: 0644, Size: int64(len(entry.body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	files["demo/registry/"+id+".crate"] = b.String()
	files["demo/registry/index/co/de/codeye_fixture_dep"] = fmt.Sprintf(`{"name":"codeye_fixture_dep","vers":"1.0.0","cksum":"%s","features":{},"deps":[],"yanked":false}
`, domain.Digest(b.Bytes()))
}
