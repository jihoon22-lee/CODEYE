package javapack

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/javaproject"
)

const (
	templatingPlugin = `<build><plugins><plugin><groupId>org.codehaus.mojo</groupId><artifactId>templating-maven-plugin</artifactId></plugin></plugins></build>`
	templatedLib     = `<project><modelVersion>4.0.0</modelVersion><parent><groupId>example</groupId><artifactId>parent</artifactId><version>1</version></parent><artifactId>lib</artifactId>` +
		templatingPlugin + `</project>`
	// managedLib only manages the plugin's version; it does not run it.
	managedLib = `<project><modelVersion>4.0.0</modelVersion><parent><groupId>example</groupId><artifactId>parent</artifactId><version>1</version></parent><artifactId>lib</artifactId>
<build><pluginManagement><plugins><plugin><groupId>org.codehaus.mojo</groupId><artifactId>templating-maven-plugin</artifactId></plugin></plugins></pluginManagement></build></project>`
)

// TC-1328: a Maven module whose own POM runs the templating plugin has its
// template sources compiled with its production sources, in its own
// SpotBugs task and where another module compiles it for its classpath;
// they are context only, and a module that does not run the plugin keeps
// them out.
func TestSpotBugsCompilesTemplateSources(t *testing.T) {
	const (
		lib      = "./lib/src/main/java/example/Lib.java"
		template = "./lib/src/main/java-templates/example/BuildConfig.java"
		app      = "./app/src/main/java/example/App.java"
	)
	for _, c := range []struct {
		name      string
		libPOM    string
		module    string
		siblings  []string
		first     []string
		last      []string
		templates int
	}{
		{name: "the module itself", libPOM: templatedLib, module: "lib", last: []string{lib, template}, templates: 1},
		{name: "compiled for another module", libPOM: templatedLib, module: "app", siblings: []string{"lib"}, first: []string{lib, template}, last: []string{app}},
		{name: "a module that does not run the plugin", libPOM: managedLib, module: "lib", last: []string{lib}},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{
				"pom.xml": multiParent, "lib/pom.xml": c.libPOM, "app/pom.xml": multiApp,
				"lib/src/main/java/example/Lib.java":                   "package example;\n\npublic class Lib { String v = BuildConfig.VERSION; }\n",
				"lib/src/main/java-templates/example/BuildConfig.java": "package example;\n\npublic final class BuildConfig { static final String VERSION = \"${project.version}\"; }\n",
				"lib/src/main/java-templates/module-info.java":         "module example.lib {}\n",
				"lib/src/test/java/example/LibTest.java":               "package example;\n\npublic class LibTest {}\n",
				"app/src/main/java/example/App.java":                   "package example;\n\npublic class App extends Lib {}\n",
			}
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
			i := slices.IndexFunc(modules, func(m javaproject.Module) bool { return m.Dir == c.module })
			l := slices.IndexFunc(modules, func(m javaproject.Module) bool { return m.Dir == "lib" })
			if i < 0 || l < 0 {
				t.Fatalf("no Maven module %s or lib in %+v", c.module, modules)
			}
			if want := c.libPOM == templatedLib; modules[l].TemplateSources != want || modules[i].TemplateSources != (want && i == l) {
				t.Fatalf("template sources: lib %v, %s %v", modules[l].TemplateSources, c.module, modules[i].TemplateSources)
			}
			if c.siblings != nil {
				writeClasspath(t, fixture.Job, analyzer.DependencyCacheRoot, modules[i], nil, c.siblings, nil)
			}
			runner := &javacScript{}
			result := packtest.RunTask(t, analyzer, fixture.Job, SpotBugs+modules[i].Suffix, runner)
			doc, body := packtest.ReadEnvelope(t, fixture.Job, result, "CODEYE_JAVA_DUMP")
			// The stand-in javac writes no classes, so the task ends here.
			if result.Status != domain.TaskUnsupported || result.Reason != "java_classes_unavailable" || len(runner.calls) == 0 {
				t.Fatalf("result %s/%s, javac runs %d\n%s", result.Status, result.Reason, len(runner.calls), body)
			}
			sorted := func(s []string) []string { s = slices.Clone(s); slices.Sort(s); return s }
			if got := sorted(runner.calls[len(runner.calls)-1].sources); !slices.Equal(got, sorted(c.last)) {
				t.Fatalf("the module's javac run compiled %v, want %v", got, c.last)
			}
			if c.first != nil {
				if got := sorted(runner.calls[0].sources); len(runner.calls) != 2 || !slices.Equal(got, sorted(c.first)) {
					t.Fatalf("javac runs %d, the first compiled %v, want %v", len(runner.calls), got, c.first)
				}
			}
			if doc.Coverage.Units["java_template_context_files"] != c.templates ||
				slices.Contains(doc.Limitations, "java_template_sources_unfiltered") != (c.templates > 0) {
				t.Fatalf("units %v limitations %v, want %d template files", doc.Coverage.Units, doc.Limitations, c.templates)
			}
			if c.templates > 0 && doc.Coverage.Units["java_compiler_context_files"] != c.templates {
				t.Fatalf("units %v: the template files are compile context", doc.Coverage.Units)
			}
		})
	}
}
