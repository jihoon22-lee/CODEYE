package builtin

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gitleaks"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jscpd"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/lizard"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/opengrep"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// anyMissing are the any-ecosystem analyzers a node without their tool flags
// reports, in catalog order (docs/ANALYZERS.md).
var anyMissing = []string{"lizard:not_configured", "jscpd:not_configured", "gitleaks:not_configured", "opengrep:not_configured"}

func anyTask(key string) bool {
	return pack.Owns(lizard.Name, key) || pack.Owns(jscpd.Name, key) || pack.Owns(gitleaks.Name, key) || pack.Owns(opengrep.Name, key)
}

func withoutAny(in []pack.ToolProbe) []pack.ToolProbe {
	var out []pack.ToolProbe
	for _, p := range in {
		if p.Tool != lizard.Tool && p.Tool != jscpd.Tool && p.Tool != gitleaks.Tool && p.Tool != opengrep.Tool {
			out = append(out, p)
		}
	}
	return out
}

// The any-ecosystem entries follow the Go section, are extra depth of ecosystem
// "any", and jscpd is the only one that needs the node toolchain.
func TestAnyEcosystemCatalogEntries(t *testing.T) {
	var ids []string
	for _, e := range catalog() {
		ids = append(ids, e.desc.ID)
		if anyTask(e.desc.Name) {
			if e.desc.Required || e.desc.Ecosystem != "any" || e.desc.Validate() != nil {
				t.Fatalf("any-ecosystem descriptor %+v", e.desc)
			}
		}
	}
	if !slices.Equal(ids[len(ids)-4:], []string{"any.lizard", "any.jscpd", "any.gitleaks", "any.opengrep"}) {
		t.Fatalf("catalog order %v", ids)
	}
	if d := jscpd.Descriptor(); !slices.Equal(d.Toolchains, []string{"node"}) || d.Interpreter != "node" {
		t.Fatalf("jscpd toolchains %+v", d)
	}
	if lizard.Descriptor().Toolchains != nil || gitleaks.Descriptor().Toolchains != nil {
		t.Fatal("lizard and gitleaks run directly")
	}
	probes := Probes(Config{Tools: map[string]string{"jscpd": "/opt/jscpd/run-jscpd.js", "node": "/opt/node/bin/node"}})
	for _, p := range probes {
		if p.Tool == jscpd.Tool && (p.Interpreter != "node" || p.InterpreterExecutable != "/opt/node/bin/node" || !slices.Equal(p.Ecosystems, []string{"any"})) {
			t.Fatalf("jscpd probe %+v", p)
		}
		if p.Tool == gitleaks.Tool && (!slices.Equal(p.Args, []string{"version"}) || p.Interpreter != "") {
			t.Fatalf("gitleaks probe %+v", p)
		}
	}
}

// Reasons of the any-ecosystem build functions: no path, a toolchain jscpd needs,
// an invalid path and a failing startup probe.
func TestAnyEcosystemBuildReasons(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	script := filepath.Join(dir, "run-jscpd.js")
	if err := os.WriteFile(script, []byte("// not run\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "tool")
	if err := os.WriteFile(exe, []byte("#!/bin/false\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		tools map[string]string
		want  []string
	}{
		{"jscpd without node", map[string]string{"jscpd": script}, []string{"lizard:not_configured", "jscpd:toolchain_not_configured", "gitleaks:not_configured", "opengrep:not_configured"}},
		{"relative paths", map[string]string{"lizard": "bin/lizard", "gitleaks": "gitleaks", "opengrep": "opengrep"}, []string{"lizard:invalid_config", "jscpd:not_configured", "gitleaks:invalid_config", "opengrep:invalid_config"}},
		{"probe fails", map[string]string{"lizard": exe, "gitleaks": exe, "opengrep": exe}, []string{"lizard:probe_failed", "jscpd:not_configured", "gitleaks:probe_failed", "opengrep:probe_failed"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, e := range catalog() {
				if !anyTask(e.desc.Name) {
					continue
				}
				b, handles := gateToolchains(e.desc, Config{Tools: c.tools}, map[string]toolchainState{})
				if b == nil {
					r := e.build(ctx, Config{Tools: c.tools, ProbeDir: t.TempDir()}, failingRunner{}, nil, handles)
					b = &r
				}
				if b.analyzer != nil || b.missing == nil {
					t.Fatalf("%s built without a probe: %+v", e.desc.Name, b)
				}
				got = append(got, b.missing.Name+":"+b.missing.Reason)
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("reasons %v, want %v", got, c.want)
			}
		})
	}
	// The jscpd tool path must be the JavaScript entry script, never a shim.
	if _, err := jscpd.New(jscpd.Config{Executable: exe, Node: pack.Toolchain{Name: "node", Executable: exe, Dir: dir, Version: "24.18.0"}}); err == nil {
		t.Fatal("non-script jscpd path accepted")
	}
}

// These three analyzers are optional. Probe them on a node without a
// language baseline. No Opengrep path is supplied here.
func TestAnyEcosystemHandlersProbeRealTools(t *testing.T) {
	tools := map[string]string{
		"lizard":   os.Getenv("CODEYE_TEST_LIZARD"),
		"jscpd":    os.Getenv("CODEYE_TEST_JSCPD"),
		"node":     os.Getenv("CODEYE_TEST_NODE"),
		"gitleaks": os.Getenv("CODEYE_TEST_GITLEAKS"),
	}
	for k, v := range tools {
		if v == "" {
			t.Skipf("set CODEYE_TEST_LIZARD, CODEYE_TEST_JSCPD, CODEYE_TEST_NODE and CODEYE_TEST_GITLEAKS to probe the real any-ecosystem tools (%s missing)", k)
		}
	}
	cfg := Config{ProbeDir: t.TempDir(), Tools: tools, AdvertiseWithoutBaseline: true}
	hs, missing, versions := HandlersWithVersions(t.Context(), cfg, &executor.Executor{})
	want := unconfiguredExcept(lizard.Name, jscpd.Name, gitleaks.Name)
	if len(hs) != 1 || hs[0].Info().Name != pack.CompositeName || !slices.Equal(reasons(missing), want) {
		t.Fatalf("optional tools: %d handlers, missing %v, want %v", len(hs), reasons(missing), want)
	}
	if len(versions) != len(tools) {
		t.Fatalf("got %d versions for %d configured tools", len(versions), len(tools))
	}
	for name := range tools {
		if versions[name] == "" {
			t.Errorf("missing version for %s", name)
		}
	}
}
