//go:build linux

package source

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// wrapGit is an executable that runs the real git, except that a fetch
// whose arguments contain marker first runs action (in the git
// directory, in the same process group).
func wrapGit(t *testing.T, marker, action string) string {
	t.Helper()
	return fakeGit(t, "case \"$*\" in\n*"+marker+"*) "+action+";;\nesac\nexec "+strconv.Quote(gitBin(t))+" \"$@\"\n")
}

// changeOptions are the options of a pull-request acquisition of changeRepo.
func changeOptions(t *testing.T, exe, root, base, head string) GitOptions {
	return GitOptions{Executable: exe, AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: base, ChangeHistoryDepths: []int{4}}
}

// movedBase moves main past the fork so the merge base needs a deepen step.
func movedBase(t *testing.T, root string) string {
	for i := range 6 {
		put(t, root, "more.go", string(rune('a'+i)))
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "more")
	}
	return git(t, root, "rev-parse", "HEAD")
}

// A change step that runs past its own size budget is stopped, its process
// group killed and reaped: the context is history_too_large and the
// acquisition keeps its snapshot, not recovery_required.
func TestChangeHistoryPastItsSizeBudgetKeepsTheSnapshot(t *testing.T) {
	root, data, _, head, _ := changeRepo(t)
	base := movedBase(t, root)
	exe := wrapGit(t, "--deepen", `i=0; while [ $i -lt 300 ]; do head -c 1048576 /dev/zero >> tmp_pack_runaway; sleep 0.1; i=$((i+1)); done`)
	o := changeOptions(t, exe, root, base, head)
	o.ChangeHistoryBytes = 2 << 20
	start := time.Now()
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), o)
	if err != nil {
		t.Fatalf("acquisition failed: %v", err)
	}
	cleanupSnapshot(t, s)
	if s.Change == nil || s.Change.Unavailable != ChangeHistoryTooLarge || find(s, "added.go").SHA256 == "" {
		t.Fatalf("context %+v", s.Change)
	}
	if _, err := os.Stat(filepath.Join(s.Root, "recovery-required")); err == nil {
		t.Fatal("recovery marker on a completed acquisition")
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Fatalf("size stop too slow: %v", took)
	}
}

// The reviewer's reproduction: real base-side history of large blobs and
// small limits. Before the change steps had their own budget, the deepen
// overran the acquisition's fetch limit and the acquisition ended
// source_limit_exceeded with recovery_required after the snapshot was
// extracted.
func TestLargeBaseSideHistoryKeepsTheSnapshot(t *testing.T) {
	root, data, _, head, _ := changeRepo(t)
	blob := make([]byte, 1<<20)
	for range 12 {
		_, _ = rand.Read(blob)
		if err := os.WriteFile(filepath.Join(root, "large.bin"), blob, 0o600); err != nil {
			t.Fatal(err)
		}
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "large")
	}
	base := git(t, root, "rev-parse", "HEAD")
	limits := DefaultLimits()
	limits.MaxFileBytes, limits.MaxTotalBytes = 1<<20, 1<<20
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, limits, GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute,
		PullRequest: 7, ExpectSHA: head, BaseSHA: base, ChangeHistoryDepths: []int{32}})
	if err != nil {
		t.Fatalf("acquisition failed: %v", err)
	}
	cleanupSnapshot(t, s)
	if s.Change == nil || s.Change.Unavailable != ChangeHistoryTooLarge || find(s, "added.go").SHA256 == "" {
		t.Fatalf("context %+v", s.Change)
	}
}

// A change step that runs past its own time budget is stopped, its process
// group killed and reaped: time_budget, and the acquisition completes well
// before its own deadline.
func TestSlowChangeStepEndsAsTimeBudget(t *testing.T) {
	root, data, _, head, _ := changeRepo(t)
	base := movedBase(t, root)
	mark := filepath.Join(t.TempDir(), "deepen-started")
	exe := wrapGit(t, "--deepen", "touch "+mark+"; sleep 30")
	o := changeOptions(t, exe, root, base, head)
	o.ChangeTimeout = 2 * time.Second
	start := time.Now()
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), o)
	if err != nil {
		t.Fatalf("acquisition failed: %v", err)
	}
	cleanupSnapshot(t, s)
	if s.Change == nil || s.Change.Unavailable != ChangeTimeBudget {
		t.Fatalf("context %+v", s.Change)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Fatal("the deepen step never started")
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Fatalf("time budget not kept: %v", took)
	}
}

// A stopped change step whose process group cannot be confirmed gone
// leaves the acquisition uncertain, as any other subprocess would.
func TestUnconfirmedChangeStepCleanupIsRecoveryRequired(t *testing.T) {
	root, data, _, head, _ := changeRepo(t)
	base := movedBase(t, root)
	exe := wrapGit(t, "--deepen", "sleep 30")
	saved := processGroupGone
	processGroupGone = func(int) bool { return false }
	t.Cleanup(func() { processGroupGone = saved })
	o := changeOptions(t, exe, root, base, head)
	o.ChangeTimeout = 2 * time.Second
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), o)
	if !errors.Is(err, ErrRecoveryRequired) || s.Root == "" {
		t.Fatalf("want recovery_required, got %v", err)
	}
	cleanupSnapshot(t, s)
	if _, err := os.Stat(filepath.Join(s.Root, "recovery-required")); err != nil {
		t.Fatal("missing recovery marker")
	}
}

// processGroupGone sees a live group (a child that outlives its leader) as
// present and a killed, reaped one as gone.
func TestProcessGroupGone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 30 & wait")
	configureGitProcess(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if processGroupGone(pid) {
		t.Fatal("a running group is gone")
	}
	cancel()
	_ = cmd.Wait()
	if !processGroupGone(pid) {
		t.Fatal("a killed group is present")
	}
	if processGroupGone(0) {
		t.Fatal("no process is confirmed gone")
	}
}
