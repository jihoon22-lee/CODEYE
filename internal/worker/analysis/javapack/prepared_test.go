package javapack

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/javaproject"
)

// javacCall is one javac run read from its argument file.
type javacCall struct {
	classpath []string
	out       string
	sources   []string
}

// javacScript answers javac with the exit codes given in order (0 once
// they run out) and keeps what each run was asked to compile; it runs
// nothing.
type javacScript struct {
	exits []int
	calls []javacCall
}

func (r *javacScript) Run(_ context.Context, spec executor.Spec) executor.Result {
	code := 0
	res := executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Containment: executor.ContainmentNone,
		Command: executor.CommandRecord{Executable: spec.Executable, Argv: []string{filepath.Base(spec.Executable)}, Dir: analysis.RedactedMarker}}
	if strings.TrimSuffix(filepath.Base(spec.Executable), ".exe") != "javac" {
		return res
	}
	if n := len(r.calls); n < len(r.exits) {
		code = r.exits[n]
	}
	var call javacCall
	for _, a := range spec.Args {
		file, ok := strings.CutPrefix(a, "@")
		if !ok {
			continue
		}
		b, _ := os.ReadFile(file)
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		for i := range lines {
			lines[i] = strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(strings.Trim(lines[i], `"`))
		}
		for i, line := range lines {
			switch {
			case line == "-classpath" && i+1 < len(lines):
				call.classpath = filepath.SplitList(lines[i+1])
			case line == "-d" && i+1 < len(lines):
				call.out = lines[i+1]
			case strings.HasSuffix(line, ".java"):
				call.sources = append(call.sources, line)
			}
		}
	}
	r.calls = append(r.calls, call)
	return res
}

func jarOf(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type preparedJar struct {
	name, path string
	body       []byte
	// recorded is the content the dependency task recorded when it is
	// not body.
	recorded []byte
}

// writeClasspath stores JARs in the shared repository cache, and the
// record and classpath document of the module's deps.java task the way the
// dependency task leaves them.
func writeClasspath(t *testing.T, job analysis.Job, cacheRoot string, module javaproject.Module, jars []preparedJar, siblings, unresolved []string) {
	t.Helper()
	key := depdoc.TaskKey(Ecosystem, module.Suffix)
	cacheKey := "java/repository"
	doc := javaproject.PreparedClasspath{SchemaVersion: javaproject.ClasspathSchemaVersion, Module: module.Dir,
		Artifacts: []javaproject.PreparedArtifact{}, Siblings: append([]string{}, siblings...), Unresolved: append([]string{}, unresolved...)}
	for _, j := range jars {
		p := filepath.Join(cacheRoot, filepath.FromSlash(cacheKey), filepath.FromSlash(j.path))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, j.body, 0o600); err != nil {
			t.Fatal(err)
		}
		recorded := j.recorded
		if recorded == nil {
			recorded = j.body
		}
		doc.Artifacts = append(doc.Artifacts, javaproject.PreparedArtifact{Name: j.name, Path: j.path, SHA256: obsdoc.SHA256Hex(recorded), Size: int64(len(recorded))})
	}
	declared := len(jars) + len(unresolved)
	state, status, reason := depdoc.StatePrepared, string(domain.TaskSucceeded), (*string)(nil)
	failed := []depdoc.Failed{}
	if len(unresolved) > 0 {
		r := "dependency_version_unresolved"
		state, status, reason = depdoc.StatePartial, string(domain.TaskFailed), &r
		for _, name := range unresolved {
			failed = append(failed, depdoc.Failed{Name: name, Reason: r})
		}
	}
	id := "java:" + module.Dir
	rec := depdoc.Record{SchemaVersion: depdoc.SchemaVersion, Kind: depdoc.Kind, Snapshot: job.Snapshot.Digest, RunID: job.RunID, AttemptID: job.AttemptID,
		TaskKey: key, Module: depdoc.Module{ID: id, Ecosystem: Ecosystem, Path: module.Dir}, Manager: depdoc.Manager{Name: "codeye_pom_resolver"},
		State: state, Reason: reason, TaskStatus: status, Counts: depdoc.Counts{Declared: &declared, Prepared: len(jars), Failed: len(failed)},
		Cache: depdoc.Cache{Kind: depdoc.CacheShared, Key: &cacheKey}, DroppedInputs: []depdoc.Dropped{}, FailedItems: failed, Limitations: []string{}}
	b, err := depdoc.Marshal(rec, depdoc.Expect{Snapshot: job.Snapshot.Digest, RunID: job.RunID, AttemptID: job.AttemptID, TaskKey: key})
	if err != nil {
		t.Fatal(err)
	}
	p := depdoc.Path(job.Scratch, key)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), javaproject.ClasspathFile), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

const (
	multiParent = `<project><modelVersion>4.0.0</modelVersion><groupId>example</groupId><artifactId>parent</artifactId><version>1</version><packaging>pom</packaging>
<modules><module>lib</module><module>app</module></modules><properties><maven.compiler.release>17</maven.compiler.release></properties></project>`
	multiLib = `<project><modelVersion>4.0.0</modelVersion><parent><groupId>example</groupId><artifactId>parent</artifactId><version>1</version></parent><artifactId>lib</artifactId></project>`
	multiApp = `<project><modelVersion>4.0.0</modelVersion><parent><groupId>example</groupId><artifactId>parent</artifactId><version>1</version></parent><artifactId>app</artifactId>
<dependencies><dependency><groupId>example</groupId><artifactId>lib</artifactId><version>1</version></dependency>
<dependency><groupId>ext</groupId><artifactId>client</artifactId><version>1.0</version></dependency></dependencies></project>`
)

// TC-1325: SpotBugs compiles against the classpath its dependency task
// prepared: the JARs are checked against the recorded digest and staged,
// and the modules of the same snapshot are compiled first from their
// production sources.
func TestSpotBugsUsesThePreparedClasspath(t *testing.T) {
	files := map[string]string{
		"pom.xml": multiParent, "lib/pom.xml": multiLib, "app/pom.xml": multiApp,
		"lib/src/main/java/example/Lib.java":     "package example;\n\npublic class Lib {}\n",
		"lib/src/test/java/example/LibTest.java": "package example;\n\npublic class LibTest {}\n",
		"app/src/main/java/example/App.java":     "package example;\n\npublic class App extends Lib {}\n",
	}
	good := jarOf(t, map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nClass-Path: helper.jar\r\n", "ext/Client.class": "\xca\xfe\xba\xbe"})
	client := preparedJar{name: "ext:client:1.0", path: "ext/client/1.0/client-1.0.jar", body: good}
	for _, c := range []struct {
		name       string
		record     bool
		jar        preparedJar
		siblings   []string
		unresolved []string
		exits      []int
		status     domain.TaskStatus
		reason     string
		calls      int
		staged     int
		missing    int
	}{
		{name: "jars and a module of the snapshot", record: true, jar: client, siblings: []string{"lib"}, unresolved: []string{"ext:ranged:[1,2)"},
			status: domain.TaskUnsupported, reason: "java_classes_unavailable", calls: 2, staged: 1, missing: 1},
		{name: "the module of the snapshot does not compile", record: true, jar: client, siblings: []string{"lib"}, exits: []int{1},
			status: domain.TaskFailed, reason: "java_sibling_compilation_failed", calls: 1, staged: 1},
		{name: "a cached JAR that changed", record: true, jar: preparedJar{name: client.name, path: client.path, body: []byte("other bytes"), recorded: good},
			status: domain.TaskUnsupported, reason: "java_classes_unavailable", calls: 1, missing: 1},
		{name: "a manifest that points outside", record: true, jar: preparedJar{name: client.name, path: client.path,
			body: jarOf(t, map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nClass-Path: ../other.jar\r\n"})},
			status: domain.TaskUnsupported, reason: "java_classes_unavailable", calls: 1, missing: 1},
		{name: "no record", status: domain.TaskUnsupported, reason: "java_classes_unavailable", calls: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			java, jar := fakeJDK(t)
			analyzer, err := New(SpotBugs, jar, pack.Toolchain{Executable: java, Version: "21"})
			if err != nil {
				t.Fatal(err)
			}
			analyzer.version = "4.10.5"
			analyzer.DependencyCacheRoot = filepath.Join(t.TempDir(), "cache", "deps")
			fixture := packtest.NewFixture(t, "", files, domain.Scope{})
			modules, err := MavenModules(context.Background(), fixture.Job)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(modules, func(m javaproject.Module) bool { return m.Dir == "app" })
			if i < 0 {
				t.Fatalf("no Maven module app in %+v", modules)
			}
			if c.record {
				writeClasspath(t, fixture.Job, analyzer.DependencyCacheRoot, modules[i], []preparedJar{c.jar}, c.siblings, c.unresolved)
			}
			runner := &javacScript{exits: c.exits}
			result := packtest.RunTask(t, analyzer, fixture.Job, SpotBugs+modules[i].Suffix, runner)
			doc, body := packtest.ReadEnvelope(t, fixture.Job, result, "CODEYE_JAVA_DUMP")
			if result.Status != c.status || result.Reason != c.reason || len(runner.calls) != c.calls {
				t.Fatalf("result %s/%s, javac runs %d\n%s", result.Status, result.Reason, len(runner.calls), body)
			}
			if c.record != slices.Contains(doc.Limitations, "java_classpath_resolved_from_poms") {
				t.Fatalf("limitations %v", doc.Limitations)
			}
			if doc.Coverage.Units["java_classpath_resolved"] != c.staged || doc.Coverage.Units["java_classpath_unresolved"] != c.missing && c.record {
				t.Fatalf("units %v, want %d staged and %d unresolved", doc.Coverage.Units, c.staged, c.missing)
			}
			last := runner.calls[len(runner.calls)-1]
			if len(c.siblings) == 0 {
				if !slices.Equal(last.sources, []string{"./app/src/main/java/example/App.java"}) || len(last.classpath) != max(c.staged, 1) {
					t.Fatalf("javac compiled %v against %v", last.sources, last.classpath)
				}
				return
			}
			first := runner.calls[0]
			// The module of the snapshot: its production sources only,
			// against the staged JAR.
			if !slices.Equal(first.sources, []string{"./lib/src/main/java/example/Lib.java"}) || len(first.classpath) != 1 ||
				filepath.Base(first.classpath[0]) != "auxiliary-001.jar" || filepath.Base(first.out) != "sibling-classes" {
				t.Fatalf("the first javac run compiled %v against %v into %s", first.sources, first.classpath, first.out)
			}
			if b, err := os.ReadFile(first.classpath[0]); err != nil || !bytes.Equal(b, good) {
				t.Fatalf("the staged JAR is not the checked one: %v", err)
			}
			if c.calls == 1 {
				return
			}
			// The module itself: the other module's classes come first.
			if !slices.Equal(last.sources, []string{"./app/src/main/java/example/App.java"}) || len(last.classpath) != 2 ||
				last.classpath[0] != first.out || last.classpath[1] != first.classpath[0] {
				t.Fatalf("the second javac run compiled %v against %v", last.sources, last.classpath)
			}
			if doc.Coverage.Units["java_sibling_modules"] != 1 || doc.Coverage.Units["java_sibling_context_files"] != 1 ||
				doc.Coverage.Units["java_classpath_dependencies"] != 2 || !slices.Contains(doc.Limitations, "java_sibling_modules_compiled_from_source") ||
				!slices.Contains(doc.Limitations, "java_classpath_unresolved") {
				t.Fatalf("units %v limitations %v", doc.Coverage.Units, doc.Limitations)
			}
		})
	}
}

func TestManifestClassPathEntries(t *testing.T) {
	for manifest, leaves := range map[string]bool{
		"Manifest-Version: 1.0\r\n":                                       false,
		"Class-Path: a.jar b-1.0.jar\r\n":                                 false,
		"Class-Path: a.jar\r\n  b.jar\r\n":                                false,
		"class-path: lib/a.jar\n":                                         true,
		"Class-Path: ../a.jar\n":                                          true,
		"Class-Path: file:///tmp/a.jar\n":                                 true,
		"Manifest-Version: 1.0\rClass-Path: a.jar http://example/a.jar\r": true,
	} {
		if got := manifestLeavesDirectory([]byte(manifest)); got != leaves {
			t.Errorf("%q: leaves = %v, want %v", manifest, got, leaves)
		}
	}
}
