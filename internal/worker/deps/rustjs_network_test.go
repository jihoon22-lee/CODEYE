package deps

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts/jststest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/rustpack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/tsc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The real fetches need the network and the operator's tools, so they run
// only with CODEYE_TEST_DEPS_NETWORK=1 and the tool variables.

// cargo fetch from crates.io, then the real cargo check reading the
// fetched CARGO_HOME offline.
func TestRealRustFetchThenCheck(t *testing.T) {
	if os.Getenv("CODEYE_TEST_DEPS_NETWORK") != "1" {
		t.Skip("set CODEYE_TEST_DEPS_NETWORK=1 to fetch from crates.io")
	}
	cargo := os.Getenv("CODEYE_TEST_CARGO")
	if cargo == "" {
		t.Skip("set CODEYE_TEST_CARGO to the toolchain's cargo")
	}
	files := map[string]string{"Cargo.toml": cargoToml, "Cargo.lock": cargoLock,
		"src/lib.rs": "pub fn show(n: u32) -> String {\n    itoa::Buffer::new().format(n).to_owned()\n}\n"}
	job, src := rustJob(t, files)
	cacheRoot := filepath.Join(t.TempDir(), "cache", "deps")
	check, err := rustpack.New(rustpack.KindCheck, rustpack.Config{Cargo: cargo, ToolPath: "/usr/bin:/bin", DependencyCacheRoot: cacheRoot})
	if err != nil {
		t.Fatal(err)
	}
	c, err := pack.NewComposite(check)
	if err != nil {
		t.Fatal(err)
	}
	h, err := Wrap(c, Config{CacheRoot: cacheRoot, CargoExecutable: cargo, RustConsumer: true}, Fetchers()...)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tasks, err := h.Plan(ctx, job)
	if err != nil || len(tasks) != 2 || tasks[0].Key != "deps.rust" || tasks[1].Key != rustpack.CheckName {
		t.Fatalf("plan %v %v", tasks, err)
	}
	for _, task := range tasks {
		if res := h.Run(ctx, job, task, &executor.Executor{}); res.Status != domain.TaskSucceeded {
			t.Fatalf("%s: %s/%s", task.Key, res.Status, res.Reason)
		}
	}
	if rec := readRecord(t, job, "deps.rust"); rec.Counts.Prepared != 1 || !rec.Usable() {
		t.Fatalf("record %+v", rec)
	}
	if m, _ := filepath.Glob(filepath.Join(cacheRoot, "rust", "cargo", "registry", "src", "*", "itoa-1.0.15", "src", "lib.rs")); len(m) != 1 {
		t.Fatal("itoa is not in the fetched CARGO_HOME")
	}
	for rel, body := range files {
		if got, err := os.ReadFile(filepath.Join(src, rel)); err != nil || string(got) != body {
			t.Fatalf("source %s changed", rel)
		}
	}
	if err := os.RemoveAll(cacheRoot); err != nil {
		t.Fatalf("cache not removable: %v", err)
	}
}

// npm install from the public registry into the workspace copy, then the
// real tsc resolving the installed types.
func TestRealJSFetchThenTsc(t *testing.T) {
	if os.Getenv("CODEYE_TEST_DEPS_NETWORK") != "1" {
		t.Skip("set CODEYE_TEST_DEPS_NETWORK=1 to fetch from the npm registry")
	}
	npm := os.Getenv("CODEYE_TEST_NPM")
	if npm == "" {
		t.Skip("set CODEYE_TEST_NPM to npm's bin/npm-cli.js")
	}
	node := jststest.Node(t)
	script := jststest.Tsc(t)
	files := map[string]string{
		"package.json":  `{"name":"app","private":true,"dependencies":{"type-fest":"4.26.1"}}` + "\n",
		"tsconfig.json": `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler","strict":true,"lib":["ES2022"]},"include":["src"]}` + "\n",
		"src/a.ts":      "import type { Simplify } from \"type-fest\";\n\nexport const n: Simplify<{ a: number }> = { a: \"x\" };\n",
	}
	job, src := jsJob(t, files)
	cacheRoot := filepath.Join(t.TempDir(), "cache", "deps")
	a, err := tsc.New(tsc.Config{Script: script, Node: node})
	if err != nil {
		t.Fatal(err)
	}
	c, err := pack.NewComposite(a)
	if err != nil {
		t.Fatal(err)
	}
	h, err := Wrap(c, Config{CacheRoot: cacheRoot, NodeExecutable: node.Executable, NpmScript: npm, JSConsumer: true}, Fetchers()...)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tasks, err := h.Plan(ctx, job)
	if err != nil || len(tasks) != 2 || tasks[0].Key != "deps.javascript" || tasks[1].Key != "tsc" {
		t.Fatalf("plan %v %v", tasks, err)
	}
	var last analysis.TaskResult
	for _, task := range tasks {
		if last = h.Run(ctx, job, task, &executor.Executor{}); last.Status != domain.TaskSucceeded {
			t.Fatalf("%s: %s/%s", task.Key, last.Status, last.Reason)
		}
	}
	// tsc resolved type-fest and reports the real type error.
	doc, _ := jststest.ReadEnvelope(t, job, last)
	if len(doc.Observations) != 1 || doc.Observations[0].RuleID != "TS2322" {
		t.Fatalf("observations %+v errors %+v", doc.Observations, doc.ToolErrors)
	}
	if rec := readRecord(t, job, "deps.javascript"); !slices.Equal(rec.InstalledDirs, []string{"node_modules"}) || !rec.TreeUsable() {
		t.Fatalf("record %+v", rec)
	}
	if _, err := os.Stat(filepath.Join(src, "node_modules")); err == nil {
		t.Fatal("node_modules written into the source")
	}
}

// TC-1472: with the real npm and yarn 1, packages inside the snapshot
// (file: dependencies, so nothing is downloaded) get their executables
// linked into node_modules/.bin, a scoped package's too, and a workspace
// member gets its own (yarn 1). A bin name that climbs out of the package
// is cut to its last element inside .bin, a target that climbs out or that
// the package never shipped gets no link, and the linked targets are
// executable. With CODEYE_TEST_TSC the real tsc then checks the module on
// that tree. It needs CODEYE_TEST_NODE and CODEYE_TEST_NPM, and
// CODEYE_TEST_YARN for yarn 1.
func TestRealJSExecutableLinksStayInTheTree(t *testing.T) {
	npm := os.Getenv("CODEYE_TEST_NPM")
	if npm == "" {
		t.Skip("set CODEYE_TEST_NPM to npm's bin/npm-cli.js")
	}
	node := jststest.Node(t)
	files := map[string]string{
		"package.json":            `{"name":"mono","private":true,"workspaces":["packages/*"],"devDependencies":{"tool":"file:./local/tool"}}` + "\n",
		"tsconfig.json":           "{}\n",
		"src/r.ts":                "export const r = 1;\n",
		"packages/a/package.json": `{"name":"a","version":"1.0.0","devDependencies":{"tool":"file:../../local/tool","@scope/sc":"file:../../local/sc"}}` + "\n",
		"packages/a/a.ts":         "export const a = 1;\n",
		"local/tool/package.json": `{"name":"tool","version":"1.0.0","bin":{"tool":"cli.js","../../../climb":"cli.js","out":"../../../../outside.js","gone":"missing.js"}}` + "\n",
		"local/tool/cli.js":       "#!/usr/bin/env node\nconsole.log(\"tool\");\n",
		"local/sc/package.json":   `{"name":"@scope/sc","version":"1.0.0","bin":"bin/sc.js"}` + "\n",
		"local/sc/bin/sc.js":      "#!/usr/bin/env node\nconsole.log(\"sc\");\n",
	}
	for _, manager := range []string{ManagerNpm, ManagerYarn} {
		t.Run(manager, func(t *testing.T) {
			cfg := Config{NodeExecutable: node.Executable, JSConsumer: true}
			fx := maps.Clone(files)
			switch manager {
			case ManagerNpm:
				cfg.NpmScript = npm
			case ManagerYarn:
				cfg.YarnScript = os.Getenv("CODEYE_TEST_YARN")
				if cfg.YarnScript == "" {
					t.Skip("set CODEYE_TEST_YARN to yarn's bin/yarn.js")
				}
				fx["yarn.lock"] = "# THIS IS AN AUTOGENERATED FILE. DO NOT EDIT THIS FILE DIRECTLY.\n# yarn lockfile v1\n\n\n" +
					"\"@scope/sc@file:local/sc\":\n  version \"1.0.0\"\n\n" +
					"\"tool@file:./local/tool\", \"tool@file:local/tool\":\n  version \"1.0.0\"\n"
			}
			job, src := jsJob(t, fx)
			cfg.CacheRoot = filepath.Join(t.TempDir(), "cache", "deps")
			// With the real tsc, it type-checks on the tree as before.
			var inner analysis.Handler = noInner{}
			if os.Getenv(jststest.EnvTsc) != "" {
				a, err := tsc.New(tsc.Config{Script: jststest.Tsc(t), Node: node})
				if err != nil {
					t.Fatal(err)
				}
				if inner, err = pack.NewComposite(a); err != nil {
					t.Fatal(err)
				}
			}
			h, err := Wrap(inner, cfg, JSFetcher{})
			if err != nil {
				t.Fatal(err)
			}
			tasks, err := h.Plan(context.Background(), job)
			if err != nil || len(tasks) == 0 || tasks[0].Key != "deps.javascript" {
				t.Fatalf("plan %v %v", tasks, err)
			}
			for _, task := range tasks {
				res := h.Run(context.Background(), job, task, &executor.Executor{})
				if res.Status != domain.TaskSucceeded {
					t.Fatalf("%s: %s/%s", task.Key, res.Status, res.Reason)
				}
				if task.Key == "tsc" {
					if doc, _ := jststest.ReadEnvelope(t, job, res); !slices.Contains(doc.Limitations, "dependencies_prepared") {
						t.Fatalf("tsc limitations %v", doc.Limitations)
					}
					t.Logf("%s: tsc succeeded on the tree", manager)
				}
			}
			rec := readRecord(t, job, "deps.javascript")
			if !rec.TreeUsable() || len(rec.DroppedInputs) != 0 {
				t.Fatalf("record %+v", rec)
			}
			ws := job.Snapshot.WorkspaceDir
			bins := map[string]bool{}
			err = filepath.WalkDir(filepath.Dir(ws), func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				rel, _ := filepath.Rel(ws, p)
				rel = filepath.ToSlash(rel)
				inBin := filepath.Base(filepath.Dir(p)) == ".bin"
				switch base := d.Name(); {
				case !inBin && (base == "climb" || base == "outside.js"):
					t.Errorf("a bin entry escaped the package: %s", rel)
				case inBin:
					target, err := filepath.EvalSymlinks(p)
					if err != nil {
						t.Errorf("%s does not resolve: %v", rel, err)
						return nil
					}
					if r, err := filepath.Rel(ws, target); err != nil || strings.HasPrefix(r, "..") {
						t.Errorf("%s leaves the workspace copy: %s", rel, target)
					}
					if info, err := os.Stat(target); err != nil || info.Mode().Perm()&0o100 == 0 {
						t.Errorf("%s: target %s is not executable", rel, target)
					}
					bins[rel] = true
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"node_modules/.bin/sc", "node_modules/.bin/tool"} {
				if !bins[want] {
					t.Errorf("no executable link %s in %v", want, bins)
				}
			}
			for rel := range bins {
				if path.Base(rel) == "gone" || path.Base(rel) == "out" {
					t.Errorf("link to a file outside or not shipped: %s", rel)
				}
				if dir := path.Dir(path.Dir(rel)); !slices.Contains(rec.InstalledDirs, dir) {
					t.Errorf("%s is in an unrecorded tree %v", rel, rec.InstalledDirs)
				}
			}
			t.Logf("%s: installed_dirs %v, executable links %v", manager, rec.InstalledDirs, slices.Sorted(maps.Keys(bins)))
			if _, err := os.Stat(filepath.Join(src, "node_modules")); err == nil {
				t.Fatal("node_modules written into the source")
			}
		})
	}
}

// noInner is a wrapped handler without analyzers.
type noInner struct{}

func (noInner) Info() analysis.HandlerInfo { return analysis.HandlerInfo{Name: "none", Version: "1"} }
func (noInner) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	return nil, nil
}
func (noInner) Run(context.Context, analysis.Job, analysis.TaskSpec, executor.Runner) analysis.TaskResult {
	return analysis.TaskResult{Status: domain.TaskFailed, Reason: "unknown_task"}
}
