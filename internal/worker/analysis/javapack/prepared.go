package javapack

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/nativepath"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/javaproject"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Ecosystem is the dependency task ecosystem of the Java analyzers.
const Ecosystem = "java"

// preparedClasspathLimit bounds the JARs of a classpath the dependency
// task prepared (a Spring Boot web application is about 100 MiB).
const preparedClasspathLimit = 512 << 20

// preparedClasspath is the classpath the module's deps.java task resolved
// from the POMs and downloaded.
type preparedClasspath struct {
	doc   javaproject.PreparedClasspath
	cache string
}

// prepared reads the record and classpath of the module's deps.java task.
// nil (no record, an invalid one, one that prepared nothing) leaves the
// task on the operator's classpath catalog.
func (a *Analyzer) prepared(run *anypack.Run, module javaproject.Module) *preparedClasspath {
	job := run.Job
	if a.DependencyCacheRoot == "" || !filepath.IsAbs(a.DependencyCacheRoot) {
		return nil
	}
	index := map[string]string{}
	for _, e := range job.Snapshot.Manifest.Entries {
		if e.Kind == "file" && e.ExcludedReason == "" && e.SHA256 != "" {
			index[e.Path] = e.SHA256
		}
	}
	key := depdoc.TaskKey(Ecosystem, module.Suffix)
	want := depdoc.Expect{Snapshot: job.Snapshot.Digest, RunID: job.RunID, AttemptID: job.AttemptID, Lookup: func(p string) (string, bool) { s, ok := index[p]; return s, ok }}
	rec, ok := depdoc.ReadForModule(job.Scratch, key, Ecosystem, module.Dir, want)
	if !ok || !rec.Usable() || rec.Cache.Kind != depdoc.CacheShared || rec.Cache.Key == nil {
		return nil
	}
	body, err := readRegular(filepath.Join(filepath.Dir(depdoc.Path(job.Scratch, key)), javaproject.ClasspathFile), catalogLimit)
	if err != nil {
		return nil
	}
	doc, ok := javaproject.ParsePreparedClasspath(body, module.Dir)
	if !ok {
		return nil
	}
	return &preparedClasspath{doc: doc, cache: filepath.Join(a.DependencyCacheRoot, filepath.FromSlash(*rec.Cache.Key))}
}

var classPathEntry = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]*$`)

// manifestLeavesDirectory reports a Class-Path header with an entry that
// is not a plain file name. javac and SpotBugs follow the header relative
// to the JAR; a staged JAR sits alone with the other staged JARs, so a
// plain name can reach nothing else.
func manifestLeavesDirectory(body []byte) bool {
	text := strings.ReplaceAll(strings.ReplaceAll(string(body), "\r\n", "\n"), "\r", "\n")
	text = strings.ReplaceAll(text, "\n ", "")
	for _, line := range strings.Split(text, "\n") {
		key, value, found := strings.Cut(line, ":")
		if !found || !strings.EqualFold(strings.TrimSpace(key), "Class-Path") {
			continue
		}
		for _, entry := range strings.Fields(value) {
			if !classPathEntry.MatchString(entry) {
				return true
			}
		}
	}
	return false
}

// usableJar checks a downloaded JAR before the compiler reads it: a
// readable archive whose manifest cannot direct the compiler elsewhere.
func usableJar(body []byte) bool {
	container, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(container.File) > 65535 {
		return false
	}
	for _, f := range container.File {
		if strings.EqualFold(f.Name, "META-INF/MANIFEST.MF") {
			b, ok := readZipEntry(f, 1<<20)
			if !ok || manifestLeavesDirectory(b) {
				return false
			}
		}
	}
	return true
}

// preparedJars stages the prepared JARs in classpath order. Each one is
// read once, checked against the SHA-256 the dependency task recorded and
// copied into the task's scratch, so the compiler reads the checked bytes.
func (a *Analyzer) preparedJars(run *anypack.Run, p *preparedClasspath, doc *obsdoc.Document) ([]string, string) {
	doc.Limitations = append(doc.Limitations, "java_classpath_resolved_from_poms")
	unresolved := len(p.doc.Unresolved)
	defer func() {
		if unresolved > 0 {
			doc.Coverage.Units["java_classpath_unresolved"] = unresolved
			doc.Limitations = append(doc.Limitations, "java_classpath_unresolved")
		}
	}()
	doc.Coverage.Units["java_classpath_dependencies"] = len(p.doc.Artifacts) + len(p.doc.Unresolved)
	cache, err := nativepath.Resolve(p.cache)
	if err != nil {
		unresolved += len(p.doc.Artifacts)
		return nil, ""
	}
	var jars, bindings []string
	var size int64
	for _, artifact := range p.doc.Artifacts {
		resolved, safe := safeArtifact(run, filepath.Join(cache, filepath.FromSlash(artifact.Path)))
		if !safe || !within(cache, resolved) || artifact.Size > jarLimit || size+artifact.Size > preparedClasspathLimit {
			unresolved++
			continue
		}
		body, err := readRegular(resolved, jarLimit)
		if err != nil || int64(len(body)) != artifact.Size || obsdoc.SHA256Hex(body) != artifact.SHA256 || !usableJar(body) {
			unresolved++
			continue
		}
		staged, err := run.WriteFile(fmt.Sprintf("auxiliary-%03d.jar", len(jars)+1), body)
		if err != nil {
			return nil, "scratch_unavailable"
		}
		jars = append(jars, staged)
		bindings = append(bindings, artifact.Name+"="+artifact.SHA256)
		size += artifact.Size
	}
	if len(jars) > 0 {
		doc.Coverage.Units["java_classpath_resolved"] = len(jars)
		digest := obsdoc.SHA256Hex([]byte(strings.Join(bindings, "\n")))
		doc.Target.Properties["java_classpath_digest"] = digest
		doc.RulePack.Selection = append(doc.RulePack.Selection, "java-classpath-sha256="+digest)
	}
	return jars, ""
}

// reasonSiblingSources: a snapshot module the classpath names has no
// production sources to compile.
const reasonSiblingSources = "java_sibling_sources_unavailable"

// siblingSources are the production sources of the snapshot's own modules
// on the classpath: they are compiled in place of the JAR a build would
// publish. reason is set when they cannot all be given to the compiler.
func siblingSources(run *anypack.Run, dirs []string) (files []source.Entry, reason string) {
	if len(dirs) == 0 {
		return nil, ""
	}
	modules, err := javaproject.Scan(run.Job.Snapshot.SnapshotDir, run.Job.Snapshot.Manifest)
	if err != nil {
		return nil, "snapshot_integrity_failed"
	}
	var all []source.Entry
	for _, dir := range dirs {
		i := slices.IndexFunc(modules, func(m javaproject.Module) bool { return m.Dir == dir })
		if i < 0 {
			return nil, reasonSiblingSources
		}
		production := productionSources(modules[i])
		if len(production) == 0 {
			return nil, reasonSiblingSources
		}
		all = append(all, production...)
	}
	files = selectFiles(run.Job.Snapshot.SnapshotDir, all)
	if len(files) != len(all) {
		return nil, "java_compile_input_limit"
	}
	if !anypack.LinkFreeFiles(run.Workspace, files) || len(anypack.Drift(run.Workspace, files)) > 0 {
		return nil, anypack.ReasonWorkspaceDrift
	}
	return files, ""
}

// productionSources are a module's sources under src/main/java with its
// template sources, or all of them for a module without that layout;
// module descriptors are left out (they are not compiled, see runSpotBugs).
func productionSources(module javaproject.Module) []source.Entry {
	mainDir := path.Join(module.Dir, "src/main/java")
	conventional := slices.ContainsFunc(module.Files, func(f source.Entry) bool { return pack.UnderDir(f.Path, mainDir) })
	var out []source.Entry
	for _, f := range module.Files {
		if path.Base(f.Path) != "module-info.java" && (!conventional || pack.UnderDir(f.Path, mainDir)) {
			out = append(out, f)
		}
	}
	if conventional {
		out = append(out, templateSources(module)...)
	}
	return out
}

// templateSources are the sources under the templating plugin's directory
// of a module whose POM runs that plugin. The build compiles a copy with
// ${...} replaced; here they are compiled as they are.
func templateSources(module javaproject.Module) []source.Entry {
	if !module.TemplateSources {
		return nil
	}
	dir := path.Join(module.Dir, javaproject.TemplateSourceDir)
	var out []source.Entry
	for _, f := range module.Files {
		if pack.UnderDir(f.Path, dir) && path.Base(f.Path) != "module-info.java" {
			out = append(out, f)
		}
	}
	return out
}

func classpathText(entries []string) (string, bool) {
	if slices.ContainsFunc(entries, func(p string) bool {
		return strings.ContainsRune(p, os.PathListSeparator) || strings.ContainsAny(p, "\r\n")
	}) {
		return "", false
	}
	return strings.Join(entries, string(os.PathListSeparator)), true
}
