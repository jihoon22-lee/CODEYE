package javaproject

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// snapshotOf snapshots files and returns the snapshot directory, its
// manifest and the Java modules found in it.
func snapshotOf(t *testing.T, files map[string]string) (string, source.Manifest, []Module) {
	t.Helper()
	base := t.TempDir()
	src, data := filepath.Join(base, "source"), filepath.Join(base, "data")
	for rel, body := range files {
		p := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	snap, err := source.AcquireLocal(ctx, src, ".", data, source.DefaultLimits())
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	loaded, err := source.Load(ctx, snap.Root, snap.Digest)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	modules, err := Scan(loaded.SnapshotDir, loaded.Manifest)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	return loaded.SnapshotDir, loaded.Manifest, modules
}

func moduleAt(t *testing.T, modules []Module, dir string) Module {
	t.Helper()
	for _, m := range modules {
		if m.Dir == dir {
			return m
		}
	}
	t.Fatalf("no module at %q in %+v", dir, modules)
	return Module{}
}

func pomOf(coord, body string) string {
	p := strings.Split(coord, ":")
	return `<project><modelVersion>4.0.0</modelVersion><groupId>` + p[0] + `</groupId><artifactId>` + p[1] + `</artifactId><version>` + p[2] + `</version>` + body + `</project>`
}

func dep(coord string, extra ...string) string {
	p := strings.Split(coord, ":")
	out := `<dependency><groupId>` + p[0] + `</groupId><artifactId>` + p[1] + `</artifactId>`
	if len(p) > 2 && p[2] != "" {
		out += `<version>` + p[2] + `</version>`
	}
	return out + strings.Join(extra, "") + `</dependency>`
}

// repositoryOf is a repository of POM texts by group:artifact:version; it
// records what was asked.
func repositoryOf(poms map[string]string, asked *[]string) Repository {
	return func(c Coordinate) ([]byte, error) {
		key := c.Group + ":" + c.Artifact + ":" + c.Version
		if asked != nil {
			*asked = append(*asked, key)
		}
		body, ok := poms[key]
		if !ok {
			return nil, ErrNotInRepository
		}
		return []byte(body), nil
	}
}

func names(cp Classpath) []string {
	out := make([]string, 0, len(cp.Artifacts))
	for _, a := range cp.Artifacts {
		out = append(out, a.Name())
	}
	return out
}

const javaSource = "package sample;\n\npublic class A {}\n"

// The compile classpath of a module of a multi-module build: the parent
// chain, properties, dependencyManagement, a BOM import, scopes, optional
// and excluded dependencies, the nearest declaration of a version, a
// relocation, a profile that is active by default, and a module of the
// same snapshot.
func TestResolveClasspathFollowsMavenRules(t *testing.T) {
	dir, manifest, modules := snapshotOf(t, map[string]string{
		"pom.xml": pomOf("sample:parent:1.0", `<packaging>pom</packaging><modules><module>lib</module><module>app</module></modules>
<properties><managed.version>2.0</managed.version></properties>
<dependencyManagement><dependencies>`+
			dep("ext:managed:${managed.version}")+
			dep("ext:bom:1", "<type>pom</type><scope>import</scope>")+
			`</dependencies></dependencyManagement>`),
		"lib/pom.xml": `<project><modelVersion>4.0.0</modelVersion><parent><groupId>sample</groupId><artifactId>parent</artifactId><version>1.0</version></parent>
<artifactId>lib</artifactId><dependencies>` + dep("ext:leaf:1.0") + `</dependencies></project>`,
		"lib/src/main/java/sample/L.java": "package sample;\n\npublic class L {}\n",
		"app/pom.xml": `<project><modelVersion>4.0.0</modelVersion><parent><groupId>sample</groupId><artifactId>parent</artifactId><version>1.0</version></parent>
<artifactId>app</artifactId><dependencies>` +
			dep("sample:lib:${project.version}") +
			dep("ext:managed") +
			dep("ext:frombom") +
			dep("ext:top:1.0", "<exclusions><exclusion><groupId>ext</groupId><artifactId>excluded</artifactId></exclusion></exclusions>") +
			dep("ext:prov:1.0", "<scope>provided</scope>") +
			dep("ext:tst:1.0", "<scope>test</scope>") +
			dep("ext:ranged:[1,2)") +
			dep("ext:rt:1.0", "<scope>runtime</scope>") +
			dep("ext:old:1.0") +
			`</dependencies></project>`,
		"app/src/main/java/sample/A.java": javaSource,
	})
	var asked []string
	repo := repositoryOf(map[string]string{
		"ext:bom:1":       pomOf("ext:bom:1", `<packaging>pom</packaging><dependencyManagement><dependencies>`+dep("ext:frombom:3.0")+dep("ext:deep:9.0")+`</dependencies></dependencyManagement>`),
		"ext:managed:2.0": pomOf("ext:managed:2.0", ""),
		"ext:frombom:3.0": pomOf("ext:frombom:3.0", ""),
		"ext:topparent:1": pomOf("ext:topparent:1", `<packaging>pom</packaging><properties><deep.version>1.0</deep.version></properties>`),
		"ext:top:1.0": `<project><modelVersion>4.0.0</modelVersion><parent><groupId>ext</groupId><artifactId>topparent</artifactId><version>1</version></parent><artifactId>top</artifactId><version>1.0</version><dependencies>` +
			dep("ext:excluded:1.0") + dep("ext:deep:${deep.version}") + dep("ext:optdep:1.0", "<optional>true</optional>") +
			dep("ext:testdep:1.0", "<scope>test</scope>") + dep("ext:provdep:1.0", "<scope>provided</scope>") + dep("ext:rtdep:1.0", "<scope>runtime</scope>") +
			`</dependencies></project>`,
		"ext:deep:9.0":      pomOf("ext:deep:9.0", `<dependencies>`+dep("ext:managed:1.0")+`</dependencies>`),
		"ext:prov:1.0":      pomOf("ext:prov:1.0", `<dependencies>`+dep("ext:provchild:1.0")+`</dependencies>`),
		"ext:provchild:1.0": pomOf("ext:provchild:1.0", ""),
		"ext:rt:1.0":        pomOf("ext:rt:1.0", `<dependencies>`+dep("ext:rtchild:1.0")+`</dependencies>`),
		"ext:rtchild:1.0":   pomOf("ext:rtchild:1.0", ""),
		"ext:rtdep:1.0":     pomOf("ext:rtdep:1.0", ""),
		"ext:old:1.0":       pomOf("ext:old:1.0", `<distributionManagement><relocation><artifactId>new</artifactId></relocation></distributionManagement>`),
		"ext:new:1.0":       pomOf("ext:new:1.0", ""),
		"ext:leaf:1.0": pomOf("ext:leaf:1.0", `<profiles>
<profile><id>default</id><activation><activeByDefault>true</activeByDefault></activation><dependencies>`+dep("ext:profdep:1.0")+`</dependencies></profile>
<profile><id>jdk</id><activation><jdk>[9,)</jdk></activation><dependencies>`+dep("ext:jdkdep:1.0")+`</dependencies></profile>
</profiles>`),
		"ext:profdep:1.0": pomOf("ext:profdep:1.0", ""),
	}, &asked)
	cp, err := ResolveClasspath(dir, manifest, moduleAt(t, modules, "app"), repo)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ext:leaf:1.0", "ext:profdep:1.0", "ext:managed:2.0", "ext:frombom:3.0", "ext:top:1.0", "ext:deep:9.0",
		"ext:prov:1.0", "ext:provchild:1.0", "ext:new:1.0"}
	if got := names(cp); !slices.Equal(got, want) {
		t.Errorf("classpath = %v\nwant        %v", got, want)
	}
	if !slices.Equal(cp.Siblings, []string{"lib"}) {
		t.Errorf("siblings = %v, want lib", cp.Siblings)
	}
	if !slices.Equal(cp.Unresolved, []string{"ext:ranged:[1,2)"}) {
		t.Errorf("unresolved = %v, want the version range", cp.Unresolved)
	}
	if cp.UnresolvedImports != 0 {
		t.Errorf("unresolved imports = %d", cp.UnresolvedImports)
	}
	// What cannot reach the classpath is not read: the excluded, optional
	// and test dependencies of a dependency, a version that lost, profiles
	// that are not active, and the modules of the snapshot. (The module's
	// own test dependencies are read: they take part in choosing versions.)
	for _, never := range []string{"ext:excluded:1.0", "ext:optdep:1.0", "ext:testdep:1.0", "ext:jdkdep:1.0", "sample:lib:1.0", "sample:parent:1.0", "ext:managed:1.0"} {
		if slices.Contains(asked, never) {
			t.Errorf("the repository was asked for %s", never)
		}
	}
}

// A POM that cannot be read ends its branch; the module's own POM chain
// must be readable.
func TestResolveClasspathReportsWhatItCannotResolve(t *testing.T) {
	files := map[string]string{
		"pom.xml": pomOf("sample:app:1.0", `<dependencyManagement><dependencies>`+dep("ext:bom:1", "<type>pom</type><scope>import</scope>")+`</dependencies></dependencyManagement>
<dependencies>`+dep("ext:known:1.0")+dep("ext:unversioned")+dep("ext:snap:1.0-SNAPSHOT")+`</dependencies>
<profiles><profile><id>jdk</id><activation><jdk>[9,)</jdk></activation><dependencies>`+dep("ext:jdkdep:1.0")+`</dependencies></profile></profiles>`),
		"src/main/java/sample/A.java": javaSource,
	}
	dir, manifest, modules := snapshotOf(t, files)
	cp, err := ResolveClasspath(dir, manifest, moduleAt(t, modules, "."), repositoryOf(map[string]string{
		"ext:known:1.0": pomOf("ext:known:1.0", `<dependencies>`+dep("ext:gone:1.0")+`</dependencies>`),
	}, nil))
	if err != nil {
		t.Fatal(err)
	}
	// ext:gone has no POM: it stays on the classpath (its JAR may exist),
	// without dependencies of its own.
	if got, want := names(cp), []string{"ext:known:1.0", "ext:gone:1.0"}; !slices.Equal(got, want) {
		t.Errorf("classpath = %v, want %v", got, want)
	}
	if len(cp.Unresolved) != 2 || cp.UnresolvedImports != 1 || !cp.Profiles {
		t.Errorf("unresolved = %v, imports = %d, profiles = %v; want two unresolved, one import and the profile flag", cp.Unresolved, cp.UnresolvedImports, cp.Profiles)
	}

	// A parent that is neither in the snapshot nor in the repository.
	dir, manifest, modules = snapshotOf(t, map[string]string{
		"pom.xml": `<project><modelVersion>4.0.0</modelVersion><parent><groupId>ext</groupId><artifactId>missing</artifactId><version>1</version></parent>
<artifactId>app</artifactId><dependencies>` + dep("ext:known:1.0") + `</dependencies></project>`,
		"src/main/java/sample/A.java": javaSource,
	})
	if _, err := ResolveClasspath(dir, manifest, moduleAt(t, modules, "."), repositoryOf(nil, nil)); err != ErrNoPOM {
		t.Errorf("a module whose parent is missing: err = %v, want ErrNoPOM", err)
	}
}

func TestRepositoryPathAndPreparedClasspath(t *testing.T) {
	if got := RepositoryPath(Coordinate{"org.sample", "client", "1.0"}, "client-1.0.jar"); got != "org/sample/client/1.0/client-1.0.jar" {
		t.Errorf("path = %q", got)
	}
	for _, c := range []Coordinate{{"..", "a", "1"}, {"g", "a/b", "1"}, {"g", "a", ""}, {"g", "a", "1/../2"}} {
		if got := RepositoryPath(c, "a.jar"); got != "" {
			t.Errorf("path of %+v = %q, want none", c, got)
		}
	}
	sum := strings.Repeat("ab", 32)
	good := `{"schema_version":"1","module":"app","artifacts":[{"name":"g:a:1","path":"g/a/1/a-1.jar","sha256":"` + sum + `","size_bytes":3}],"siblings":["lib"],"unresolved":[]}`
	if doc, ok := ParsePreparedClasspath([]byte(good), "app"); !ok || len(doc.Artifacts) != 1 || doc.Siblings[0] != "lib" {
		t.Errorf("a valid document was rejected: %+v", doc)
	}
	for name, bad := range map[string]string{
		"another module": strings.Replace(good, `"module":"app"`, `"module":"other"`, 1),
		"path escape":    strings.Replace(good, `g/a/1/a-1.jar`, `../a-1.jar`, 1),
		"absolute path":  strings.Replace(good, `g/a/1/a-1.jar`, `/g/a-1.jar`, 1),
		"short digest":   strings.Replace(good, sum, "abcd", 1),
		"no size":        strings.Replace(good, `"size_bytes":3`, `"size_bytes":0`, 1),
		"sibling escape": strings.Replace(good, `["lib"]`, `["../lib"]`, 1),
		"version":        strings.Replace(good, `"schema_version":"1"`, `"schema_version":"2"`, 1),
	} {
		if _, ok := ParsePreparedClasspath([]byte(bad), "app"); ok {
			t.Errorf("%s: the document was accepted", name)
		}
	}
}
