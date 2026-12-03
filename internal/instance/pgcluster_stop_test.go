//go:build linux

package instance

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
)

// stopFixture is a cluster whose pg_ctl and postmaster are shell scripts that
// behave like PostgreSQL's: `pg_ctl stop -w` asks the postmaster to stop and
// returns once postmaster.pid is gone; the postmaster removes postmaster.pid
// first and exits afterwards. No real PostgreSQL and no port is involved.
type stopFixture struct {
	cluster Cluster
	pm      *exec.Cmd
}

// newStopFixture starts a fake postmaster that, once asked, removes
// postmaster.pid and then keeps running for lingerSeconds (a decimal string
// for sleep(1)).
func newStopFixture(t *testing.T, lingerSeconds string) *stopFixture {
	t.Helper()
	root := t.TempDir()
	l := Layout{Root: root}
	data := l.PostgresData()
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	ask := filepath.Join(data, "stop.requested")
	pidFile := filepath.Join(data, "postmaster.pid")
	ctl := "#!/bin/sh\ntouch '" + ask + "'\nwhile [ -e '" + pidFile + "' ]; do sleep 0.02; done\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "pg_ctl"), []byte(ctl), 0o755); err != nil {
		t.Fatal(err)
	}
	postmaster := "while [ ! -e '" + ask + "' ]; do sleep 0.02; done; rm -f '" + pidFile + "'; exec sleep " + lingerSeconds
	pm := exec.Command("/bin/sh", "-c", postmaster)
	if err := pm.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = pm.Wait(); close(done) }()
	t.Cleanup(func() { _ = pm.Process.Kill(); <-done })
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(pm.Process.Pid)+"\n"+data+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &stopFixture{cluster: Cluster{Bin: PostgresBin{Dir: bin, Major: 17}, Layout: l}, pm: pm}
}

func shortenPostmasterWait(t *testing.T, d time.Duration) {
	t.Helper()
	saved := postmasterExitWait
	postmasterExitWait = d
	t.Cleanup(func() { postmasterExitWait = saved })
}

// TC-173: pg_ctl returns when postmaster.pid is gone, but the postmaster may
// exit a moment later; Stop reports success only after the process is gone.
func TestStopWaitsForThePostmasterProcess(t *testing.T) {
	shortenPostmasterWait(t, 10*time.Second)
	f := newStopFixture(t, "0.6")
	started := time.Now()
	if err := f.cluster.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if time.Since(started) < 500*time.Millisecond {
		t.Fatalf("stop returned after %s, before the postmaster exited", time.Since(started))
	}
	if id, err := procid.Read(f.pm.Process.Pid); err == nil && !id.Zombie {
		t.Fatalf("postmaster still present: %+v", id)
	}
}

// A postmaster that outlives the wait is not reported as stopped, and Stop
// does not signal it.
func TestStopDoesNotConfirmALivePostmaster(t *testing.T) {
	shortenPostmasterWait(t, 400*time.Millisecond)
	f := newStopFixture(t, "60")
	err := f.cluster.Stop(context.Background())
	if !errors.Is(err, ErrPostmasterRemains) {
		t.Fatalf("stop: %v", err)
	}
	id, rerr := procid.Read(f.pm.Process.Pid)
	if rerr != nil || id.Zombie {
		t.Fatalf("the postmaster was signalled: %v %+v", rerr, id)
	}
}

// A pid that now belongs to another process (other start time) is neither
// waited for nor signalled.
func TestPostmasterWaitIgnoresAReusedPID(t *testing.T) {
	other := exec.Command("/bin/sleep", "60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Process.Kill(); _ = other.Wait() })
	id, err := procid.Read(other.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	recorded := postmasterProcess{pid: other.Process.Pid, start: id.StartTime + 1}
	started := time.Now()
	if err := recorded.waitGone(context.Background(), 5*time.Second); err != nil {
		t.Fatalf("a reused pid must count as gone: %v", err)
	}
	if time.Since(started) > time.Second {
		t.Fatal("waited for a process that is not the postmaster")
	}
	if after, err := procid.Read(other.Process.Pid); err != nil || after.Zombie {
		t.Fatalf("the unrelated process was signalled: %v", err)
	}
}

// Without a postmaster.pid there is no process to confirm: pg_ctl's answer
// stands.
func TestStopWithoutPostmasterPIDTrustsPgCtl(t *testing.T) {
	f := newStopFixture(t, "60")
	if err := os.Remove(filepath.Join(f.cluster.Layout.PostgresData(), "postmaster.pid")); err != nil {
		t.Fatal(err)
	}
	if err := f.cluster.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
}
