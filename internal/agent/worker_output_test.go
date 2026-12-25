//go:build linux

package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The final line is written only after the previous one has reached the
// reader. It must still be in the OS pipe when the agent reaps this process.
func workerWithTail() int {
	var hello workerproto.Hello
	if json.NewDecoder(os.Stdin).Decode(&hello) != nil {
		return 1
	}
	c := workerproto.NewConn(os.Stdin, os.Stdout)
	if c.Send(&workerproto.Ready{Protocol: workerproto.Protocol}) != nil || c.Send(&workerproto.Log{Code: "before_eof"}) != nil {
		return 1
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		return 1
	}
	if c.Send(&workerproto.Log{Code: "final_line"}) != nil {
		return 1
	}
	return 0
}

type delayedTranscript struct {
	paused, resume chan struct{}
}

func (d *delayedTranscript) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte("before_eof")) {
		close(d.paused)
		<-d.resume
	}
	return len(line), nil
}

func TestWorkerOutputSurvivesExit(t *testing.T) {
	state := t.TempDir()
	journal, err := OpenJournal(filepath.Join(state, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	logs := &lockedBuf{}
	d := &delayedTranscript{make(chan struct{}), make(chan struct{})}
	resume := sync.OnceFunc(func() { close(d.resume) })
	cfg := Config{StateDir: state, WorkerCommand: []string{os.Args[0], "worker-tail"}, Log: logs, Transcript: d}
	ag := &Agent{cfg: cfg, journal: journal, spawner: newSpawner()}
	defer ag.spawner.close()
	w, why := ag.startWorker(t.Context(), domain.NewID())
	if why != "" {
		t.Fatal(why)
	}
	defer ag.killWorker(w)
	defer resume()
	waitFor(t, d.paused, 30*time.Second, "first line")
	_ = w.stdin.Close()
	waitFor(t, w.exited, 30*time.Second, "worker exit")
	resume()
	waitFor(t, w.outputDone, 10*time.Second, "output completion")
	if !w.cmd.ProcessState.Success() || w.conn.Err() != nil || !strings.Contains(logs.String(), "final_line") || strings.Contains(logs.String(), "worker_protocol_error") {
		t.Fatalf("exit %v, read %v, logs %s", w.cmd.ProcessState, w.conn.Err(), logs.String())
	}
}

func TestOutputHeldOpenAfterExit(t *testing.T) {
	r, hold, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer hold.Close()
	w := &workerProc{conn: workerproto.NewConn(r, io.Discard), exited: make(chan struct{})}
	w.conn.Start()
	go w.closeOutput(r)
	close(w.exited)
	waitFor(t, w.conn.Done(), workerExitGrace+5*time.Second, "inherited pipe to close")
	if w.conn.Err() == nil {
		t.Fatal("unexpected clean EOF without closing the writer")
	}
}

// Force the worker to exit after the agent has started publishing its
// completion, and delay the answer beyond the local pipe grace period.
func TestWorkerExitDuringCompletion(t *testing.T) {
	h := newHarness(t, "succeed")
	h.fc.leaseFor = time.Minute
	h.fc.addJob(h.job())
	posting, allow := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(allow) })
	var completions atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/complete") && completions.Add(1) == 1 {
			close(posting)
			select {
			case <-allow:
			case <-r.Context().Done():
				return
			}
		}
		h.fc.srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(gateway.Close)
	logs := &lockedBuf{}
	cfg := testConfig(gateway.URL, h.state, h.token, h.rootID, h.src, "worker")
	cfg.Log = logs
	cfg.LeaseDuration = time.Minute
	ag, cancel, done := startAgent(t, cfg)
	defer release()
	waitFor(t, posting, time.Minute, "worker completion")
	ag.mu.Lock()
	var worker *workerProc
	for _, w := range ag.workers {
		if w.att != nil {
			worker = w
		}
	}
	ag.mu.Unlock()
	if worker == nil {
		t.Fatal("no active worker")
	}
	if err := worker.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, worker.exited, 15*time.Second, "worker exit")
	select {
	case early := <-h.fc.completeCh:
		t.Fatalf("competing completion: %s", early.Outcome)
	case <-time.After(workerExitGrace + 200*time.Millisecond):
	}
	release()
	ack := waitFor(t, h.fc.completeCh, 15*time.Second, "held completion")
	if ack.Outcome != nodeproto.OutcomeSucceeded || ack.CleanupState != nodeproto.CleanupConfirmed {
		t.Fatal(ack.Outcome, ack.CleanupState)
	}
	waitFor(t, worker.outputDone, 15*time.Second, "final answer")
	cancel()
	err := waitFor(t, done, 30*time.Second, "shutdown")
	done <- nil
	if err != nil || completions.Load() != 1 || strings.Contains(logs.String(), "attempt_worker_lost") {
		t.Fatalf("shutdown %v, completion requests %d, logs %s", err, completions.Load(), logs.String())
	}
}

// A recorded assignment without its terminal entry must survive a stop as
// work to reconcile, even if the worker process itself exited cleanly.
func TestShutdownWithUnsettledAssignment(t *testing.T) {
	h := newHarness(t, "succeed")
	h.fc.claimArrived = make(chan string, 1)
	cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker")
	ag, cancel, done := startAgent(t, cfg)
	worker := waitFor(t, h.fc.claimArrived, 30*time.Second, "worker registration")
	ag.mu.Lock()
	journal := ag.journal
	ag.mu.Unlock()
	if err := journal.Append(Record{Kind: RecAttemptAssigned, AttemptID: domain.NewID(), RunID: domain.NewID(), Epoch: 1, WorkerID: worker}); err != nil {
		t.Fatal(err)
	}
	cancel()
	err := waitFor(t, done, 30*time.Second, "agent exit")
	done <- nil
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != ExitRuntime {
		t.Fatalf("expected uncertain shutdown, got %v", err)
	}
}
