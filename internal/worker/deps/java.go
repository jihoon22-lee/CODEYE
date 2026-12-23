package deps

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/javapack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/javaproject"
)

// Java reasons and limitations (docs/analyzers/dependencies.md#java-의존성-받기).
const (
	// A classpath dependency has no exact version here: a version range, a
	// SNAPSHOT outside the snapshot, system scope, a value left as ${...}.
	ReasonJavaVersionUnresolved = "dependency_version_unresolved"
	ReasonJavaArtifactTooLarge  = "dependency_artifact_too_large"
	ReasonJavaGraphTooLarge     = "dependency_graph_too_large"
	// A downloaded file differs from the SHA-1 the repository publishes
	// for it.
	ReasonJavaChecksumMismatch = "dependency_checksum_mismatch"
	// Profiles with a JDK, OS or file condition declare dependencies; they
	// are not evaluated.
	LimJavaProfilesNotEvaluated = "java_profiles_not_evaluated"
	// A BOM import of the module's POM chain could not be read, so
	// versions it manages are missing.
	LimJavaBOMImportUnresolved = "java_bom_import_unresolved"
)

const (
	// DefaultMavenRepository is Maven Central.
	DefaultMavenRepository = "https://repo.maven.apache.org/maven2"
	// JavaCacheKey is a Maven repository layout under the dependency cache
	// root. Every file in it was checked against the SHA-1 the repository
	// publishes before it got its name, so one directory serves every
	// project of the node.
	JavaCacheKey = "java/repository"

	javaPOMLimit = javaproject.MaxRepositoryPOMBytes
	javaJARLimit = 64 << 20
)

// JavaFetcher prepares the compile classpath of every Maven module the
// SpotBugs task compiles. It reads POMs as data (javaproject.ResolveClasspath)
// and downloads them and the JARs itself: no build tool and nothing a POM
// names is executed, so the task needs no repository-code grant.
type JavaFetcher struct{}

// Ecosystem implements Fetcher.
func (JavaFetcher) Ecosystem() string { return "java" }

// Plan lists the SpotBugs modules that have a pom.xml, with SpotBugs'
// module suffix.
func (JavaFetcher) Plan(job analysis.Job) ([]Module, error) {
	mods, err := javapack.MavenModules(context.Background(), job)
	if err != nil {
		return nil, err
	}
	out := make([]Module, 0, len(mods))
	for _, m := range mods {
		out = append(out, Module{Suffix: m.Suffix, Dir: m.Dir, Title: "의존성 받기 (Java " + m.Dir + ")"})
	}
	return out, nil
}

// javaRetryDelay is the base of the wait before a failed request is
// tried again (the wait grows with the square of the try).
var javaRetryDelay = 2 * time.Second

var (
	errJavaNotFound = errors.New("not in the repository")
	errJavaChecksum = errors.New("checksum mismatch")
	errJavaTooLarge = errors.New("file too large")
)

// mavenFiles downloads repository files into the shared cache.
type mavenFiles struct {
	ctx    context.Context
	client *http.Client
	base   string
	cache  string
	// left is the download allowance of the task.
	left int64
	// stop is the task-level reason once a download failed for a cause
	// that is not about one file.
	stop string
}

func javaClient(cfg Config) (*http.Client, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if cfg.CABundle != "" {
		pem, err := os.ReadFile(cfg.CABundle)
		if err != nil || !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("CA bundle unreadable")
		}
	}
	// Like the package managers, the download uses no proxy from the
	// environment: the repository URL is the only destination.
	transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 30 * time.Second, ResponseHeaderTimeout: 60 * time.Second, MaxIdleConnsPerHost: 4}
	return &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
			return errors.New("redirect leaves the repository")
		}
		return nil
	}}, nil
}

// get reads one repository file of at most limit bytes.
func (f *mavenFiles) get(rel string, limit int64) ([]byte, error) {
	if f.stop != "" {
		return nil, errors.New(f.stop)
	}
	var last error
	for try := 0; try < 4; try++ {
		if try > 0 {
			select {
			case <-f.ctx.Done():
			case <-time.After(time.Duration(try*try) * javaRetryDelay):
			}
		}
		if f.ctx.Err() != nil {
			break
		}
		req, err := http.NewRequestWithContext(f.ctx, http.MethodGet, f.base+"/"+rel, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "codeye-dependency-fetch")
		resp, err := f.client.Do(req)
		if err != nil {
			last = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
			return nil, errJavaNotFound
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			f.stop = ReasonRegistryAuth
			return nil, errors.New(f.stop)
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			last = fmt.Errorf("status %d", resp.StatusCode)
			continue
		case resp.StatusCode != http.StatusOK:
			f.stop = depdoc.ReasonRegistryUnreachable
			return nil, errors.New(f.stop)
		case err != nil:
			last = err
			continue
		case int64(len(body)) > limit:
			return nil, errJavaTooLarge
		}
		if f.left -= int64(len(body)); f.left < 0 {
			f.stop = depdoc.ReasonDownloadLimitExceeded
			return nil, errors.New(f.stop)
		}
		return body, nil
	}
	f.stop = depdoc.ReasonRegistryUnreachable
	if f.ctx.Err() != nil {
		f.stop = depdoc.ReasonTimeout
		if errors.Is(context.Cause(f.ctx), context.Canceled) {
			f.stop = depdoc.ReasonCancelled
		}
	}
	return nil, fmt.Errorf("%s: %v", f.stop, last)
}

// file returns the cached path of a repository file, downloading and
// checking it against the repository's SHA-1 first when the cache lacks it.
func (f *mavenFiles) file(rel string, limit int64) (string, error) {
	dst := filepath.Join(f.cache, filepath.FromSlash(rel))
	if st, err := os.Lstat(dst); err == nil {
		if st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= limit {
			return dst, nil
		}
		return "", errJavaChecksum
	}
	body, err := f.get(rel, limit)
	if err != nil {
		return "", err
	}
	sum, err := f.get(rel+".sha1", 1024)
	if err != nil {
		return "", err
	}
	want := strings.ToLower(string(sum))
	if i := strings.IndexAny(want, " \t\r\n"); i >= 0 {
		want = want[:i]
	}
	got := sha1.Sum(body)
	if len(body) == 0 || want != hex.EncodeToString(got[:]) {
		return "", errJavaChecksum
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".download-*")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(body)
	if cerr := tmp.Close(); werr != nil || cerr != nil || os.Chmod(tmp.Name(), 0o600) != nil || os.Rename(tmp.Name(), dst) != nil {
		os.Remove(tmp.Name())
		return "", errors.New("cache write failed")
	}
	return dst, nil
}

func javaItemReason(err error) string {
	switch {
	case errors.Is(err, errJavaNotFound):
		return ReasonDependencyNotFound
	case errors.Is(err, errJavaChecksum):
		return ReasonJavaChecksumMismatch
	case errors.Is(err, errJavaTooLarge):
		return ReasonJavaArtifactTooLarge
	}
	return depdoc.ReasonFetchFailed
}

// Fetch implements Fetcher.
func (JavaFetcher) Fetch(ctx context.Context, env *Env, m Module) Outcome {
	out := Outcome{Manager: depdoc.Manager{Name: "codeye_pom_resolver"}}
	fail := func(status domain.TaskStatus, state, reason string) Outcome {
		out.Status, out.State, out.Reason = status, state, reason
		return out
	}
	job, cfg := env.Job, env.Config
	if !cfg.JavaConsumer {
		return fail(domain.TaskSkippedPolicy, depdoc.StateSkipped, depdoc.ReasonNoDependencyConsumer)
	}
	modules, err := javaproject.Scan(job.Snapshot.SnapshotDir, job.Snapshot.Manifest)
	if err != nil {
		return fail(domain.TaskFailed, depdoc.StateFailed, ReasonSnapshotIntegrity)
	}
	var module *javaproject.Module
	for i := range modules {
		if modules[i].Dir == m.Dir && javaproject.MavenModule(modules[i]) {
			module = &modules[i]
		}
	}
	if module == nil {
		return fail(domain.TaskFailed, depdoc.StateFailed, ReasonManifestInvalid)
	}
	base := strings.TrimRight(cfg.MavenRepositoryURL, "/")
	if base == "" {
		if cfg.Offline {
			return fail(domain.TaskSkippedPolicy, depdoc.StateSkipped, depdoc.ReasonOfflineNoRegistry)
		}
		base = DefaultMavenRepository
	}
	client, err := javaClient(cfg)
	if err != nil {
		return fail(domain.TaskFailed, depdoc.StateFailed, depdoc.ReasonRegistryUnreachable)
	}
	defer client.CloseIdleConnections()
	cache := env.CacheDir(JavaCacheKey)
	if os.MkdirAll(cache, 0o700) != nil {
		return fail(domain.TaskFailed, depdoc.StateFailed, depdoc.ReasonCacheQuotaExceeded)
	}
	deadline := env.deadline
	if limit := time.Now().Add(cfg.ModuleTimeout); limit.Before(deadline) {
		deadline = limit
	}
	fctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	files := &mavenFiles{ctx: fctx, client: client, base: base, cache: cache, left: env.downloadLeft}
	stopped := func() Outcome {
		reason := files.stop
		switch {
		case ctx.Err() != nil:
			reason = depdoc.ReasonCancelled
		case reason == depdoc.ReasonTimeout && env.budgetBound:
			reason = depdoc.ReasonBudgetExhausted
		case reason == depdoc.ReasonDownloadLimitExceeded && env.quotaBound:
			reason = depdoc.ReasonCacheQuotaExceeded
		case reason == depdoc.ReasonRegistryUnreachable, reason == ReasonRegistryAuth:
			return fail(domain.TaskFailed, depdoc.StateFailed, reason)
		}
		status, reason := StopOutcome(reason)
		return fail(status, depdoc.StateFailed, reason)
	}
	cp, err := javaproject.ResolveClasspath(job.Snapshot.SnapshotDir, job.Snapshot.Manifest, *module, func(c javaproject.Coordinate) ([]byte, error) {
		rel := javaproject.RepositoryPath(c, c.Artifact+"-"+c.Version+".pom")
		if rel == "" {
			return nil, javaproject.ErrNotInRepository
		}
		p, err := files.file(rel, javaPOMLimit)
		if err != nil {
			if files.stop != "" {
				return nil, err
			}
			// A POM that is missing or fails its checksum only ends that
			// branch of the graph, as in Maven.
			return nil, javaproject.ErrNotInRepository
		}
		return os.ReadFile(p)
	})
	switch {
	case files.stop != "" || ctx.Err() != nil:
		return stopped()
	case errors.Is(err, javaproject.ErrNoPOM):
		return fail(domain.TaskFailed, depdoc.StateFailed, ReasonManifestInvalid)
	case errors.Is(err, javaproject.ErrGraphTooLarge):
		return fail(domain.TaskFailed, depdoc.StateFailed, ReasonJavaGraphTooLarge)
	case err != nil:
		return fail(domain.TaskFailed, depdoc.StateFailed, ReasonSnapshotIntegrity)
	}
	declared := len(cp.Artifacts) + len(cp.Unresolved)
	out.Counts.Declared = &declared
	if declared == 0 && len(cp.Siblings) == 0 {
		return fail(domain.TaskSkippedPolicy, depdoc.StateSkipped, depdoc.ReasonNoDependencies)
	}
	// The POMs name versions, not content: what a version holds is whatever
	// the repository serves, checked only against its own checksum.
	out.Limitations = append(out.Limitations, depdoc.LimVersionsNotPinned)
	if cp.Profiles {
		out.Limitations = append(out.Limitations, LimJavaProfilesNotEvaluated)
	}
	if cp.UnresolvedImports > 0 {
		out.Limitations = append(out.Limitations, LimJavaBOMImportUnresolved)
	}
	doc := javaproject.PreparedClasspath{SchemaVersion: javaproject.ClasspathSchemaVersion, Module: m.Dir,
		Artifacts: []javaproject.PreparedArtifact{}, Siblings: nonNil(cp.Siblings), Unresolved: []string{}}
	for _, name := range cp.Unresolved {
		doc.Unresolved = append(doc.Unresolved, name)
		out.FailedItems = append(out.FailedItems, depdoc.Failed{Name: name, Reason: ReasonJavaVersionUnresolved})
	}
	for _, a := range cp.Artifacts {
		rel := javaproject.RepositoryPath(a.Coordinate, a.FileName())
		var p string
		err := errJavaNotFound
		if rel != "" {
			p, err = files.file(rel, javaJARLimit)
		}
		if files.stop != "" || ctx.Err() != nil {
			return stopped()
		}
		var body []byte
		if err == nil {
			body, err = os.ReadFile(p)
		}
		if err != nil {
			doc.Unresolved = append(doc.Unresolved, a.Name())
			out.FailedItems = append(out.FailedItems, depdoc.Failed{Name: a.Name(), Reason: javaItemReason(err)})
			continue
		}
		sum := sha256.Sum256(body)
		doc.Artifacts = append(doc.Artifacts, javaproject.PreparedArtifact{Name: a.Name(), Path: rel, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))})
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil || analysis.WriteFileExclusive(filepath.Join(env.TaskDir, javaproject.ClasspathFile), append(b, '\n')) != nil {
		return fail(domain.TaskFailed, depdoc.StateFailed, analysis.ReasonHandlerError)
	}
	out.CacheKind, out.CacheKey = depdoc.CacheShared, JavaCacheKey
	out.Counts.Prepared, out.Counts.Failed = len(doc.Artifacts), len(out.FailedItems)
	if len(out.FailedItems) > 0 {
		// The SpotBugs task still gets the JARs that were prepared.
		return fail(domain.TaskFailed, depdoc.StatePartial, out.FailedItems[0].Reason)
	}
	out.Status, out.State = domain.TaskSucceeded, depdoc.StatePrepared
	return out
}
