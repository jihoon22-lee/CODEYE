package deps

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/javaproject"
)

// mavenRepo is a Maven repository over HTTP: files by path, each with the
// .sha1 beside it unless sums names another one.
type mavenRepo struct {
	mu     sync.Mutex
	files  map[string]string
	sums   map[string]string
	status map[string]int
	asked  []string
	srv    *httptest.Server
}

func newMavenRepo(t *testing.T, files map[string]string) *mavenRepo {
	t.Helper()
	r := &mavenRepo{files: files, sums: map[string]string{}, status: map[string]int{}}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		p := strings.TrimPrefix(req.URL.Path, "/maven2/")
		r.asked = append(r.asked, p)
		if code := r.status[p]; code != 0 {
			w.WriteHeader(code)
			return
		}
		if base, ok := strings.CutSuffix(p, ".sha1"); ok {
			if sum, ok := r.sums[base]; ok {
				_, _ = w.Write([]byte(sum))
				return
			}
			if body, ok := r.files[base]; ok {
				sum := sha1.Sum([]byte(body))
				_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + "  " + filepath.Base(base) + "\n"))
				return
			}
		}
		body, ok := r.files[p]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *mavenRepo) url() string { return r.srv.URL + "/maven2/" }

func mavenPOM(coord, deps string) string {
	p := strings.Split(coord, ":")
	return `<project><modelVersion>4.0.0</modelVersion><groupId>` + p[0] + `</groupId><artifactId>` + p[1] + `</artifactId><version>` + p[2] + `</version><dependencies>` + deps + `</dependencies></project>`
}

func mavenDep(coord string) string {
	p := strings.Split(coord, ":")
	return `<dependency><groupId>` + p[0] + `</groupId><artifactId>` + p[1] + `</artifactId><version>` + p[2] + `</version></dependency>`
}

func javaHandler(t *testing.T, cfg Config) *Handler {
	t.Helper()
	if cfg.CacheRoot == "" {
		cfg.CacheRoot = filepath.Join(t.TempDir(), "cache", "deps")
	}
	inner := innerHandler{planned: []analysis.TaskSpec{{Key: "spotbugs", Stage: domain.StageStaticAnalysis}}}
	h, err := Wrap(inner, cfg, JavaFetcher{})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// noRunner fails the test when the fetch starts a process: the Java task
// downloads by itself.
func noRunner(t *testing.T) *fakeRunner {
	return &fakeRunner{fn: func(_ context.Context, s executor.Spec) executor.Result {
		t.Errorf("the Java dependency task started %s %v", s.Executable, s.Args)
		return exited(2, "", "")
	}}
}

var javaProject = map[string]string{
	"pom.xml":                     mavenPOM("sample:app:1.0", mavenDep("ext:client:1.0")),
	"src/main/java/sample/A.java": "package sample;\n\npublic class A {}\n",
}

var javaRepoFiles = map[string]string{
	"ext/client/1.0/client-1.0.pom": mavenPOM("ext:client:1.0", mavenDep("ext:core:2.0")),
	"ext/client/1.0/client-1.0.jar": "client jar bytes",
	"ext/core/2.0/core-2.0.pom":     mavenPOM("ext:core:2.0", ""),
	"ext/core/2.0/core-2.0.jar":     "core jar bytes",
}

func cloneFiles(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func readClasspath(t *testing.T, job analysis.Job, key, module string) javaproject.PreparedClasspath {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(job.Scratch, "deps", key, javaproject.ClasspathFile))
	if err != nil {
		t.Fatalf("classpath document: %v", err)
	}
	doc, ok := javaproject.ParsePreparedClasspath(b, module)
	if !ok {
		t.Fatalf("classpath document is invalid: %s", b)
	}
	return doc
}

// The task follows SpotBugs' modules, resolves the POMs and leaves the
// verified JARs in the shared repository cache with a classpath document; a
// second run reads the cache and asks the repository for nothing.
func TestJavaFetchPreparesTheClasspath(t *testing.T) {
	job, _ := jobOf(t, javaProject)
	repo := newMavenRepo(t, cloneFiles(javaRepoFiles))
	h := javaHandler(t, Config{MavenRepositoryURL: repo.url(), JavaConsumer: true})
	specs, err := h.Plan(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(specs, func(s analysis.TaskSpec) bool { return s.Key == "deps.java" && s.Stage == domain.StageEnvironment }) {
		t.Fatalf("plan %+v has no deps.java", specs)
	}
	res := h.Run(context.Background(), job, analysis.TaskSpec{Key: "deps.java"}, noRunner(t))
	if res.Status != domain.TaskSucceeded {
		t.Fatalf("status %s reason %s", res.Status, res.Reason)
	}
	rec := readRecord(t, job, "deps.java")
	if rec.State != depdoc.StatePrepared || rec.Counts.Declared == nil || *rec.Counts.Declared != 2 || rec.Counts.Prepared != 2 || rec.Counts.Failed != 0 ||
		rec.Cache.Kind != depdoc.CacheShared || rec.Cache.Key == nil || *rec.Cache.Key != JavaCacheKey || !slices.Contains(rec.Limitations, depdoc.LimVersionsNotPinned) || !rec.Usable() {
		t.Fatalf("record %+v", rec)
	}
	doc := readClasspath(t, job, "deps.java", ".")
	if len(doc.Artifacts) != 2 || doc.Artifacts[0].Name != "ext:client:1.0" || doc.Artifacts[1].Name != "ext:core:2.0" || len(doc.Unresolved) != 0 {
		t.Fatalf("classpath %+v", doc)
	}
	for _, a := range doc.Artifacts {
		body, err := os.ReadFile(filepath.Join(h.cfg.CacheRoot, filepath.FromSlash(JavaCacheKey), filepath.FromSlash(a.Path)))
		sum := sha256.Sum256(body)
		if err != nil || hex.EncodeToString(sum[:]) != a.SHA256 || int64(len(body)) != a.Size {
			t.Fatalf("cached %s: %v, digest or size differs", a.Path, err)
		}
	}

	asked := len(repo.asked)
	job2, _ := jobOf(t, javaProject)
	if res := h.Run(context.Background(), job2, analysis.TaskSpec{Key: "deps.java"}, noRunner(t)); res.Status != domain.TaskSucceeded {
		t.Fatalf("second run: status %s reason %s", res.Status, res.Reason)
	}
	if len(repo.asked) != asked {
		t.Fatalf("the second run asked the repository for %v", repo.asked[asked:])
	}
	if doc2 := readClasspath(t, job2, "deps.java", "."); !slices.Equal(doc2.Artifacts, doc.Artifacts) {
		t.Fatalf("the second run's classpath differs: %+v", doc2)
	}
}

// What is wrong with one file leaves the rest prepared; what is wrong with
// the repository fails the task.
func TestJavaFetchFailures(t *testing.T) {
	old := javaRetryDelay
	javaRetryDelay = time.Millisecond
	t.Cleanup(func() { javaRetryDelay = old })
	cases := map[string]struct {
		change func(r *mavenRepo)
		state  string
		reason string
		ready  int
	}{
		"jar missing": {func(r *mavenRepo) { delete(r.files, "ext/core/2.0/core-2.0.jar") }, depdoc.StatePartial, ReasonDependencyNotFound, 1},
		"jar checksum": {func(r *mavenRepo) { r.sums["ext/core/2.0/core-2.0.jar"] = strings.Repeat("0", 40) }, depdoc.StatePartial,
			ReasonJavaChecksumMismatch, 1},
		"no checksum file": {func(r *mavenRepo) { r.status["ext/core/2.0/core-2.0.jar.sha1"] = http.StatusNotFound }, depdoc.StatePartial,
			ReasonDependencyNotFound, 1},
		"authentication": {func(r *mavenRepo) { r.status["ext/client/1.0/client-1.0.pom"] = http.StatusUnauthorized }, depdoc.StateFailed,
			ReasonRegistryAuth, 0},
		"server error": {func(r *mavenRepo) { r.status["ext/client/1.0/client-1.0.jar"] = http.StatusBadGateway }, depdoc.StateFailed,
			depdoc.ReasonRegistryUnreachable, 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			job, _ := jobOf(t, javaProject)
			repo := newMavenRepo(t, cloneFiles(javaRepoFiles))
			tc.change(repo)
			h := javaHandler(t, Config{MavenRepositoryURL: repo.url(), JavaConsumer: true})
			res := h.Run(context.Background(), job, analysis.TaskSpec{Key: "deps.java"}, noRunner(t))
			if res.Status != domain.TaskFailed || res.Reason != tc.reason {
				t.Fatalf("status %s reason %s, want failed %s", res.Status, res.Reason, tc.reason)
			}
			rec := readRecord(t, job, "deps.java")
			if rec.State != tc.state || rec.Counts.Prepared != tc.ready {
				t.Fatalf("record state %s prepared %d, want %s %d", rec.State, rec.Counts.Prepared, tc.state, tc.ready)
			}
			if tc.state == depdoc.StatePartial {
				doc := readClasspath(t, job, "deps.java", ".")
				if len(doc.Artifacts) != 1 || !slices.Equal(doc.Unresolved, []string{"ext:core:2.0"}) || !rec.Usable() {
					t.Fatalf("classpath %+v, usable %v", doc, rec.Usable())
				}
			}
		})
	}
}

func TestJavaFetchSkips(t *testing.T) {
	cases := map[string]struct {
		files  map[string]string
		cfg    Config
		reason string
	}{
		"no consumer":   {javaProject, Config{}, depdoc.ReasonNoDependencyConsumer},
		"offline":       {javaProject, Config{JavaConsumer: true, Offline: true}, depdoc.ReasonOfflineNoRegistry},
		"nothing to do": {map[string]string{"pom.xml": mavenPOM("sample:app:1.0", ""), "src/main/java/sample/A.java": javaProject["src/main/java/sample/A.java"]}, Config{JavaConsumer: true, MavenRepositoryURL: "http://127.0.0.1:1/"}, depdoc.ReasonNoDependencies},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			job, _ := jobOf(t, tc.files)
			h := javaHandler(t, tc.cfg)
			res := h.Run(context.Background(), job, analysis.TaskSpec{Key: "deps.java"}, noRunner(t))
			if res.Status != domain.TaskSkippedPolicy || res.Reason != tc.reason {
				t.Fatalf("status %s reason %s, want skipped %s", res.Status, res.Reason, tc.reason)
			}
		})
	}
	// A Gradle-only module has no POM to read: no task is planned for it.
	job, _ := jobOf(t, map[string]string{"build.gradle": "plugins { id 'java' }\n", "src/main/java/sample/A.java": javaProject["src/main/java/sample/A.java"]})
	specs, err := javaHandler(t, Config{JavaConsumer: true}).Plan(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(specs, func(s analysis.TaskSpec) bool { return strings.HasPrefix(s.Key, "deps.java") }) {
		t.Fatalf("plan %+v has a Java dependency task for a Gradle module", specs)
	}
}
