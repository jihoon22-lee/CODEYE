//go:build !windows

package run

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The worker's part of the merge-base secrets scan (A116): it finds the
// secrets analyzer of the job's handler, runs it through its own runner
// during a pull request's acquisition, and a pinned retry reads the stored
// scan back. The analyzer here is a fake that runs a shell script on the
// executor and shows it read every file of the tree.

// fakeTreeScanner is a secrets analyzer that runs script in the tree.
type fakeTreeScanner struct {
	script string
	mu     sync.Mutex
	runs   int
}

func (f *fakeTreeScanner) Reads(string) bool { return true }

func (f *fakeTreeScanner) MaxFileBytes() int64 { return 1 << 20 }

func (f *fakeTreeScanner) ScanTree(ctx context.Context, runner executor.Runner, work, tree string, timeout time.Duration) source.BaseScanRun {
	f.mu.Lock()
	f.runs++
	f.mu.Unlock()
	out := source.BaseScanRun{Analyzer: "fake", Version: "1"}
	res := runner.Run(ctx, executor.Spec{Executable: "/bin/sh", Args: []string{"-c", f.script}, WorkspaceRoot: work, Dir: tree, Env: map[string]string{"PATH": "/usr/bin:/bin"}, Timeout: timeout})
	switch {
	case res.Cleanup == executor.CleanupUncertain:
		out.Uncertain = true
		return out
	case res.Status == executor.StatusTimedOut:
		out.Failed = source.BaseTimeBudget
		return out
	case res.Status != executor.StatusExited || res.ExitCode == nil || *res.ExitCode != 0:
		out.Failed = source.BaseScanFailed
		return out
	}
	_ = filepath.WalkDir(tree, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			rel, _ := filepath.Rel(tree, p)
			out.Read = append(out.Read, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

func (f *fakeTreeScanner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runs
}

// scanningHandler is testHandler holding a secrets analyzer (nil: none);
// it keeps the scan each attempt's job carried.
type scanningHandler struct {
	testHandler
	scanner analysis.TreeScanner
	mu      sync.Mutex
	jobs    []analysis.Job
}

func (h *scanningHandler) TreeScanner() analysis.TreeScanner { return h.scanner }

func (h *scanningHandler) Plan(ctx context.Context, job analysis.Job) ([]analysis.TaskSpec, error) {
	h.mu.Lock()
	h.jobs = append(h.jobs, job)
	h.mu.Unlock()
	return h.testHandler.Plan(ctx, job)
}

func (h *scanningHandler) last() analysis.Job {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.jobs[len(h.jobs)-1]
}

// prRepo is a repository whose pull request 7 removes lines of keep.go.
func prRepo(t *testing.T, root string) (base, head string) {
	t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git unavailable")
	}
	git := func(args ...string) string {
		cmd := exec.Command(bin, append([]string{"-c", "user.name=CODEYE Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}, args...)...)
		cmd.Dir = root
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(p, text string) {
		if err := os.WriteFile(filepath.Join(root, p), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", "main")
	write("keep.go", "package p\n\nfunc A(x *int) int {\n\tif x == nil {\n\t\treturn 0\n\t}\n\treturn *x\n}\n")
	git("add", ".")
	git("commit", "-m", "base")
	base = git("rev-parse", "HEAD")
	write("keep.go", "package p\n\nfunc A(x *int) int {\n\treturn *x\n}\n")
	git("commit", "-am", "change")
	head = git("rev-parse", "HEAD")
	git("update-ref", "refs/pull/7/head", head)
	git("checkout", "-q", base)
	return base, head
}

func gitHello(t *testing.T, fa *fakeAgent, e env) {
	t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git unavailable")
	}
	if err := fa.conn.Send(&workerproto.Hello{Protocol: workerproto.Protocol, WorkerID: domain.NewID(), DataRoot: e.data, ScratchRoot: e.scratch, GitExecutable: bin}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fa.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("no ready")
	}
}

// TC-819: a pull request's acquisition on the worker scans the merge-base
// text with the handler's secrets analyzer through the worker's runner
// (cleanup confirmed), and a pinned retry reads the stored scan back
// without scanning again. A handler without a secrets analyzer leaves
// every file not scanned (tool_not_configured), never clean.
func TestWorkerScansThePullRequestBase(t *testing.T) {
	e := newEnv(t)
	base, head := prRepo(t, e.src)
	scanner := &fakeTreeScanner{script: "ls -R . >/dev/null"}
	h := &scanningHandler{testHandler: testHandler{script: "true"}, scanner: scanner}
	fa, in, done, _ := startWorker(t, h)
	gitHello(t, fa, e)
	pr := &domain.PullRequestJob{Number: 7, BaseSHA: base, HeadSHA: head, ChangeContext: true, RemovedScan: true}
	job := func() *workerproto.Job {
		return &workerproto.Job{Attempt: workerproto.AttemptRef{ID: domain.NewID(), RunID: domain.NewID(), Epoch: 1}, Profile: "deep-review", Scope: []byte(`{"kind":"full"}`),
			Source:      workerproto.JobSource{Kind: "git", RepositoryURL: "file://" + e.src, AllowedHost: "git.example.invalid", AllowedLocalRoot: e.src},
			PullRequest: pr}
	}
	if err := fa.conn.Send(job()); err != nil {
		t.Fatal(err)
	}
	if c := waitComplete(t, fa); c.Outcome != "succeeded" || c.CleanupState != "confirmed" {
		t.Fatalf("complete %+v", c)
	}
	first := h.last()
	if scanner.count() != 1 {
		t.Fatalf("scans %d", scanner.count())
	}
	if state, why := first.Snapshot.BaseScan.Verdict("keep.go"); state != source.BaseClean {
		t.Fatalf("keep.go %s %s", state, why)
	}
	if _, err := os.Stat(filepath.Join(first.Snapshot.Root, source.BaseScanFile)); err != nil {
		t.Fatal(err)
	}
	// A pinned retry reads the scan its acquisition stored. It runs on a
	// new worker over the same data root: a worker ignores a job until it
	// has let the previous attempt go, which may be after complete.
	in.Close()
	<-done
	fa, in, done, _ = startWorker(t, h)
	gitHello(t, fa, e)
	retry := job()
	retry.Snapshot = &workerproto.JobSnapshot{ID: domain.NewID(), ManifestDigest: first.Snapshot.Digest, Root: first.Snapshot.Root}
	if err := fa.conn.Send(retry); err != nil {
		t.Fatal(err)
	}
	if c := waitComplete(t, fa); c.Outcome != "succeeded" {
		t.Fatalf("retry %+v", c)
	}
	if state, _ := h.last().Snapshot.BaseScan.Verdict("keep.go"); state != source.BaseClean || scanner.count() != 1 {
		t.Fatalf("the retry did not read the stored scan (%s, %d scans)", state, scanner.count())
	}
	in.Close()
	<-done

	// No secrets analyzer on the handler: nothing is clean.
	e = newEnv(t)
	base, head = prRepo(t, e.src)
	pr = &domain.PullRequestJob{Number: 7, BaseSHA: base, HeadSHA: head, ChangeContext: true, RemovedScan: true}
	bare := &scanningHandler{testHandler: testHandler{script: "true"}}
	fa, in, done, _ = startWorker(t, bare)
	defer func() { in.Close(); <-done }()
	gitHello(t, fa, e)
	if err := fa.conn.Send(job()); err != nil {
		t.Fatal(err)
	}
	if c := waitComplete(t, fa); c.Outcome != "succeeded" {
		t.Fatalf("complete %+v", c)
	}
	if state, why := bare.last().Snapshot.BaseScan.Verdict("keep.go"); state != source.BaseNotScanned || why != source.BaseScannerMissing {
		t.Fatalf("keep.go without an analyzer: %s %s", state, why)
	}
}
