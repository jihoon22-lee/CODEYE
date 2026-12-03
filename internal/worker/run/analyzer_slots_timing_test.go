//go:build linux

package run

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/cpp"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// slotsRun is one attempt of the production composition run through the
// real worker with a given analyzer slot count.
type slotsRun struct {
	manifest analysis.ResultManifest
	report   report.Report
	wall     time.Duration
	// envelopes are the observations artifact bodies by task key; stdout
	// the stored stdout streams by task key and execution index.
	envelopes, stdout map[string][]byte
}

// runWithSlots runs the production deep-review composition (discovery →
// compile DB generation → the analyzer composite → review roles without a
// model) on a copy of src with tools, through the real worker whose hello
// carries slots.
func runWithSlots(t *testing.T, src string, tools map[string]string, goModCache string, slots int, repoCode bool) slotsRun {
	t.Helper()
	return runWith(t, src, tools, goModCache, slots, repoCode, runCache{})
}

// runCache is the Go build cache of a run: the hello's root and the job's
// project (empty: none sent).
type runCache struct{ root, project, refused string }

// runWith is runWithSlots with the Go build cache of cache.
func runWith(t *testing.T, src string, tools map[string]string, goModCache string, slots int, repoCode bool, cache runCache) slotsRun {
	t.Helper()
	goExe := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goExe); err != nil {
		t.Skip("go toolchain not found at GOROOT/bin")
	}
	e := newEnv(t)
	if err := os.Remove(filepath.Join(e.src, "main.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(e.src, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	cfg := builtin.Config{GoExecutable: goExe, GoModCache: goModCache, Tools: tools, ProbeDir: t.TempDir(), AdvertiseWithoutBaseline: true}
	c, _, err := builtin.Composite(context.Background(), cfg, &executor.Executor{})
	if err != nil {
		t.Fatal(err)
	}
	gen, err := cpp.WrapGeneration(review.Handler{Static: c}, cpp.GenerationHandlerConfig{Consumer: tools[cpp.CppcheckName] != "" || tools[cpp.ClangTidyName] != ""})
	if err != nil {
		t.Fatal(err)
	}
	h, err := discovery.Wrap(gen, discovery.Config{Observer: discovery.ProbeObserver{GoExecutable: goExe, Analyzers: builtin.Probes(cfg), Toolchains: builtin.ToolchainProbes(cfg)}})
	if err != nil {
		t.Fatal(err)
	}
	fa, in, done, _ := startWorker(t, h)
	defer func() {
		in.Close()
		if code := <-done; code != 0 {
			t.Errorf("worker exit %d", code)
		}
	}()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-fa.started:
			case <-stop:
				return
			}
		}
	}()
	if err := fa.conn.Send(&workerproto.Hello{Protocol: workerproto.Protocol, WorkerID: domain.NewID(), DataRoot: e.data, ScratchRoot: e.scratch, AnalyzerSlots: slots, GoExecutable: goExe, AnalyzerTools: tools, GoBuildCacheRoot: cache.root}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fa.ready:
	case <-time.After(60 * time.Second):
		t.Fatal("no ready")
	}
	job := localJob(e)
	job.AllowRepositoryCode = repoCode
	job.ProjectID, job.GoBuildCacheRefused = cache.project, cache.refused
	began := time.Now()
	if err := fa.conn.Send(job); err != nil {
		t.Fatal(err)
	}
	var out slotsRun
	var complete *workerproto.Complete
	select {
	case complete = <-fa.complete:
	case <-time.After(60 * time.Minute):
		t.Fatalf("no complete; messages %v", fa.kinds())
	}
	out.wall = time.Since(began)
	if complete.ResultManifestClientArtifact == nil || complete.CleanupState != "confirmed" {
		t.Fatalf("completion: %+v", complete)
	}
	fa.mu.Lock()
	defer fa.mu.Unlock()
	if err := json.Unmarshal(fa.artifacts[*complete.ResultManifestClientArtifact], &out.manifest); err != nil {
		t.Fatal(err)
	}
	if out.report, err = report.Build(reportInput(t, fa, out.manifest, *complete.ResultManifestClientArtifact), report.DefaultRegistry()); err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateReport(out.report); err != nil {
		t.Fatal(err)
	}
	out.envelopes, out.stdout = map[string][]byte{}, map[string][]byte{}
	for _, task := range out.manifest.Tasks {
		for _, a := range task.Artifacts {
			if a.Role == analysis.RoleObservations {
				out.envelopes[task.Key] = fa.artifacts[clientID(fa, a.ArtifactID)]
			}
		}
		for i, e := range task.Executions {
			if e.StdoutArtifactID != nil {
				out.stdout[task.Key+"."+strconv.Itoa(i)+".stdout"] = fa.artifacts[clientID(fa, *e.StdoutArtifactID)]
			}
		}
	}
	return out
}

// taskSpans are each task's first execution start and last execution end.
func taskSpans(m analysis.ResultManifest) map[string][2]time.Time {
	out := map[string][2]time.Time{}
	for _, task := range m.Tasks {
		var span [2]time.Time
		for _, e := range task.Executions {
			s, err1 := time.Parse(time.RFC3339Nano, e.StartedAt)
			f, err2 := time.Parse(time.RFC3339Nano, e.EndedAt)
			if err1 != nil || err2 != nil {
				continue
			}
			if span[0].IsZero() || s.Before(span[0]) {
				span[0] = s
			}
			if f.After(span[1]) {
				span[1] = f
			}
		}
		if !span[0].IsZero() {
			out[task.Key] = span
		}
	}
	return out
}

// The measurement of analyzer slots on real tools (not run in CI): the
// source directory CODEYE_TEST_SLOTS_SOURCE is analyzed
// CODEYE_TEST_SLOTS_REPEAT times (default 3) serially (1 slot) and with
// the slots of CODEYE_TEST_SLOTS (default 4), with the tools of the JSON
// object CODEYE_TEST_SLOTS_TOOLS (agent flag name → absolute path) and
// the offline module cache CODEYE_TEST_SLOTS_GOMODCACHE. Every report
// must equal the first serial one after normalization; the wall-clock
// times and each task's span are logged.
func TestAnalyzerSlotsTimingOnRealTools(t *testing.T) {
	src := os.Getenv("CODEYE_TEST_SLOTS_SOURCE")
	if src == "" {
		t.Skip("set CODEYE_TEST_SLOTS_SOURCE to a source directory")
	}
	tools := map[string]string{}
	if s := os.Getenv("CODEYE_TEST_SLOTS_TOOLS"); s != "" {
		if err := json.Unmarshal([]byte(s), &tools); err != nil {
			t.Fatal(err)
		}
	}
	repeat := 3
	if n, err := strconv.Atoi(os.Getenv("CODEYE_TEST_SLOTS_REPEAT")); err == nil && n > 0 {
		repeat = n
	}
	// CODEYE_TEST_SLOTS is a comma-separated list of slot counts run after
	// the serial run of each repetition.
	modes := []int{1}
	for _, f := range strings.Split(cmp.Or(os.Getenv("CODEYE_TEST_SLOTS"), "4"), ",") {
		if n, err := strconv.Atoi(f); err == nil && n > 1 {
			modes = append(modes, n)
		}
	}
	repoCode := os.Getenv("CODEYE_TEST_SLOTS_REPO_CODE") != ""
	if os.Getenv("CODEYE_TEST_SLOTS_ONLY_SERIAL") != "" {
		modes = []int{1}
	}
	var want []byte
	var first slotsRun
	for i := range repeat {
		for _, n := range modes {
			r := runWithSlots(t, src, tools, os.Getenv("CODEYE_TEST_SLOTS_GOMODCACHE"), n, repoCode)
			got := normalizedReport(t, r)
			if want == nil {
				want, first = got, r
				logTasks(t, r)
			} else {
				if string(got) != string(want) {
					t.Errorf("repetition %d with %d slots: report differs from the first serial one\n%s", i+1, n, firstDifference(want, got))
				}
				sameEnvelopes(t, first, r)
			}
			if dir := os.Getenv("CODEYE_TEST_SLOTS_DUMP"); dir != "" {
				run := filepath.Join(dir, strconv.Itoa(i+1)+"-"+strconv.Itoa(n))
				if err := os.MkdirAll(run, 0o700); err != nil {
					t.Fatal(err)
				}
				for k, b := range r.envelopes {
					if err := os.WriteFile(filepath.Join(run, k+".json"), b, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				for k, b := range r.stdout {
					if err := os.WriteFile(filepath.Join(run, k), b, 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			t.Logf("repetition %d slots %d wall %.1fs", i+1, n, r.wall.Seconds())
			logSpans(t, r)
		}
	}
}

// sameEnvelopes compares every observations envelope of r with first's,
// each run's snapshot digest replaced by a placeholder.
func sameEnvelopes(t *testing.T, first, r slotsRun) {
	t.Helper()
	if len(first.envelopes) != len(r.envelopes) {
		t.Errorf("%d envelopes, first run %d", len(r.envelopes), len(first.envelopes))
	}
	for k, b := range first.envelopes {
		a, c := comparableEnvelope(first, k, b), comparableEnvelope(r, k, r.envelopes[k])
		if !bytes.Equal(a, c) {
			t.Errorf("envelope %s differs from the first serial run\n%s", k, firstDifference(a, c))
		}
	}
}

// varyingStreams are the analyzers whose stored streams differ between two
// sequential runs of the same input (measured on dumped envelopes): pyright
// and jscpd print durations, gitleaks its elapsed time and its findings in
// an order that changes between runs.
var varyingStreams = map[string]bool{"gitleaks": true, "jscpd": true, "pyright": true}

// comparableEnvelope is the envelope of task key with the run's snapshot
// digest and every stream's total_bytes replaced (the raw size counts the
// unmasked scratch path, whose length differs between test directories;
// the stored, masked bytes do not) and, for varyingStreams only, the
// digests and stored sizes of the streams and (gitleaks) the offsets into
// them. Every other value, the order of the tool errors included, must be
// the same.
func comparableEnvelope(r slotsRun, key string, b []byte) []byte {
	b = bytes.ReplaceAll(b, []byte(r.manifest.Snapshot.ManifestDigest), []byte("<snapshot digest>"))
	name, _, _ := strings.Cut(key, ".")
	var v any
	if json.Unmarshal(b, &v) != nil {
		return b
	}
	var walk func(parent string, v any)
	walk = func(parent string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				switch {
				case k == "total_bytes" && (parent == "stdout" || parent == "stderr"):
					x[k] = "<raw size>"
				case varyingStreams[name] && (k == "stream_sha256" || (k == "sha256" || k == "captured_bytes") && (parent == "stdout" || parent == "stderr")):
					x[k] = "<stream>"
				case name == "gitleaks" && (k == "byte_start" || k == "byte_end" || k == "record_index"):
					x[k] = "<offset>"
				default:
					walk(k, e)
				}
			}
		case []any:
			for _, e := range x {
				walk(parent, e)
			}
		}
	}
	walk("", v)
	out, err := json.Marshal(v)
	if err != nil {
		return b
	}
	return out
}

func logTasks(t *testing.T, r slotsRun) {
	for _, task := range r.manifest.Tasks {
		reason := ""
		if task.Reason != nil {
			reason = *task.Reason
		}
		t.Logf("task %s %s %s limitations %v", task.Key, task.Status, reason, task.Limitations)
	}
}

func logSpans(t *testing.T, r slotsRun) {
	spans := taskSpans(r.manifest)
	keys := make([]string, 0, len(spans))
	for k := range spans {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool { return spans[keys[a]][0].Before(spans[keys[b]][0]) })
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+strconv.FormatFloat(spans[k][1].Sub(spans[k][0]).Seconds(), 'f', 1, 64))
	}
	t.Logf("  spans: %s", strings.Join(parts, " "))
}

var uuidPattern = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// normalizedReport is the report JSON with the values that differ between
// two runs of the same input whatever the order: identifiers become names
// derived from the task keys (or the order of first appearance) and
// timestamps and durations become placeholders.
func normalizedReport(t *testing.T, r slotsRun) []byte {
	t.Helper()
	names := map[string]string{}
	for _, task := range r.manifest.Tasks {
		names[task.TaskID] = "task:" + task.Key
		for i, a := range task.Artifacts {
			names[a.ArtifactID] = "artifact:" + task.Key + ":" + a.Role + ":" + strconv.Itoa(i)
		}
		for i, e := range task.Executions {
			if e.StdoutArtifactID != nil {
				names[*e.StdoutArtifactID] = "stdout:" + task.Key + ":" + strconv.Itoa(i)
			}
			if e.StderrArtifactID != nil {
				names[*e.StderrArtifactID] = "stderr:" + task.Key + ":" + strconv.Itoa(i)
			}
		}
	}
	// Artifact digests and sizes differ between any two runs of the same
	// input, sequential ones too: the source and result manifests record
	// when the snapshot was taken and each execution ran, every envelope
	// binds the snapshot's manifest digest, and several tools print times
	// into their streams (gitleaks' elapsed time, jscpd's and pyright's
	// durations). Their contents are compared apart: envelopes with the
	// snapshot digest and the stream digests replaced (sameEnvelopes), the
	// parsed observations, findings and statuses in the report itself.
	names[r.manifest.Snapshot.ManifestDigest] = "<snapshot digest>"
	for _, a := range r.report.Artifacts {
		names[a.SHA256] = "<sha256>"
	}
	b, err := json.Marshal(r.report)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	next := 0
	// gitleaksRef marks the raw reference being walked as one into gitleaks'
	// stdout, the only stream whose positions change between runs.
	gitleaksRef := false
	var walk func(key string, v any) any
	walk = func(key string, v any) any {
		switch x := v.(type) {
		case map[string]any:
			// Sorted keys: identifiers are numbered in a fixed order.
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if _, ok := x["role"].(string); ok {
				x["size_bytes"] = "<size>"
			}
			outer := gitleaksRef
			if id, ok := x["artifact_id"].(string); ok {
				gitleaksRef = strings.HasPrefix(names[id], "stdout:gitleaks:")
			}
			for _, k := range keys {
				x[k] = walk(k, x[k])
			}
			gitleaksRef = outer
			return x
		case []any:
			for i, e := range x {
				x[i] = walk(key, e)
			}
			if key == "artifacts" {
				// The builder orders the artifacts of one role by their
				// identifier, which the service draws at random for every
				// upload: order them by the names given above instead.
				sort.SliceStable(x, func(a, b int) bool {
					ma, _ := x[a].(map[string]any)
					mb, _ := x[b].(map[string]any)
					ra, _ := ma["role"].(string)
					rb, _ := mb["role"].(string)
					if ra != rb {
						return ra < rb
					}
					ia, _ := ma["id"].(string)
					ib, _ := mb["id"].(string)
					return ia < ib
				})
			}
			return x
		case string:
			if key == "input_digest" {
				// A digest over the inputs, identifiers and times included.
				return "<input digest>"
			}
			if n, ok := names[x]; ok {
				return n
			}
			if _, err := time.Parse(time.RFC3339Nano, x); err == nil {
				return "<time>"
			}
			// Identifiers, alone or inside composite values.
			return uuidPattern.ReplaceAllStringFunc(x, func(id string) string {
				if n, ok := names[id]; ok {
					return n
				}
				next++
				names[id] = "id:" + strconv.Itoa(next)
				return names[id]
			})
		case float64:
			if strings.HasSuffix(key, "_ms") || strings.HasSuffix(key, "_seconds") || strings.HasSuffix(key, "duration") {
				return "<duration>"
			}
			// Offsets into gitleaks' stdout: it prints its findings in an
			// order that changes between any two runs, sequential ones too.
			if gitleaksRef && (key == "byte_start" || key == "byte_end" || key == "record_index" || key == "stream_index") {
				return "<offset>"
			}
		}
		return v
	}
	out, err := json.MarshalIndent(walk("", v), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// firstDifference shows the lines around the first differing line.
func firstDifference(a, b []byte) string {
	la, lb := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	for i := range min(len(la), len(lb)) {
		if la[i] != lb[i] {
			lo := max(0, i-8)
			return "want:\n" + strings.Join(la[lo:min(len(la), i+4)], "\n") + "\ngot:\n" + strings.Join(lb[lo:min(len(lb), i+4)], "\n")
		}
	}
	return "lengths " + strconv.Itoa(len(la)) + " and " + strconv.Itoa(len(lb))
}
