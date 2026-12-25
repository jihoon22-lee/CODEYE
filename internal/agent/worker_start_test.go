//go:build linux

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The agent starts a real worker that cannot complete the handshake, then
// a healthy replacement. Only the replacement may claim the job.
func TestStartFailureLeavesJobForReplacement(t *testing.T) {
	h := newHarness(t, "succeed")
	h.fc.addJob(h.job())
	logs := &lockedBuf{}
	cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker-retry")
	cfg.WorkerCommand = append(cfg.WorkerCommand, filepath.Join(t.TempDir(), "once"))
	cfg.Log = logs
	ag, _, _ := startAgent(t, cfg)
	c := waitFor(t, h.fc.completeCh, 45*time.Second, "the replacement's completion")
	if c.Outcome != "succeeded" || c.CleanupState != "confirmed" || len(ag.workerPIDs()) != 1 {
		t.Fatal(c.Outcome, c.CleanupState)
	}
	data := logs.String()
	if strings.Contains(data, "sentinel") || strings.Contains(data, h.state) {
		t.Fatal("private startup detail in log")
	}
	var failed, ready, assigned string
	for _, s := range strings.Split(strings.TrimSpace(data), "\n") {
		var row map[string]string
		if err := json.Unmarshal([]byte(s), &row); err != nil {
			t.Fatal(err)
		}
		switch row["code"] {
		case "worker_start_failed", "worker_ready":
			if n, err := strconv.ParseInt(row["startup_ms"], 10, 64); err != nil || n < 0 {
				t.Fatal("missing startup time")
			}
			if row["code"] == "worker_start_failed" {
				if row["reason"] != "ready_protocol" {
					t.Fatal(row["reason"])
				}
				failed = row["worker_id"]
			} else {
				ready = row["worker_id"]
			}
		case "attempt_claimed":
			if assigned != "" {
				t.Fatal("multiple claims")
			}
			assigned = row["worker_id"]
		}
	}
	if failed == "" || ready == "" || ready == failed || assigned != ready {
		t.Fatalf("failed %s, ready %s, assigned %s", failed, ready, assigned)
	}
	if _, err := os.Stat(filepath.Join(h.state, "workers", failed)); !os.IsNotExist(err) {
		t.Fatalf("failed start left directories: %v", err)
	}
}

func TestWorkerHandshakeStopsDuringEitherDirection(t *testing.T) {
	for _, tc := range []struct {
		why                  string
		read, closed, cancel bool
	}{
		{"hello_timeout", false, false, false}, {"ready_timeout", true, false, false}, {"hello_write", false, true, false}, {"cancelled", false, false, true},
	} {
		t.Run(tc.why, func(t *testing.T) {
			in, send := io.Pipe()
			defer in.Close()
			defer send.Close()
			if tc.closed {
				in.Close()
			}
			if tc.read {
				go io.Copy(io.Discard, in)
			}
			w := &workerProc{stdin: send, conn: workerproto.NewConn(bytes.NewReader(nil), send)}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			// Let an accidental blocking send fail this test without hanging it.
			stop := time.AfterFunc(4*time.Second, func() { in.Close() })
			defer stop.Stop()
			why := (&Agent{}).handshake(ctx, w, &workerproto.Hello{}, 300*time.Millisecond)
			if why != tc.why {
				t.Fatalf("got %q, want %q", why, tc.why)
			}
		})
	}
}

func TestFailedSpawnRespectsExistingState(t *testing.T) {
	state := t.TempDir()
	logs := &lockedBuf{}
	ag := &Agent{cfg: Config{StateDir: state, WorkerCommand: []string{filepath.Join(state, "private-nonexistent")}, Log: logs}, spawner: newSpawner()}
	defer ag.spawner.close()
	ag.probe(t.Context())
	if s := logs.String(); !strings.Contains(s, "capability_probe_failed") || !strings.Contains(s, "\"reason\":\"spawn\"") || strings.Contains(s, "private-nonexistent") {
		t.Fatal(s)
	}
	for _, name := range []string{"workers", testTempDir} {
		entries, err := os.ReadDir(filepath.Join(state, name))
		if err != nil || len(entries) != 0 {
			t.Fatalf("startup residue in %s: %v", name, err)
		}
	}
	id := domain.NewID()
	dir := filepath.Join(state, "workers", id)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("owned"), 0600); err != nil {
		t.Fatal(err)
	}
	if w, why := ag.startWorker(t.Context(), id); w != nil || why != "spawn" {
		t.Fatal(why)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "keep")); err != nil || string(b) != "owned" {
		t.Fatal("pre-existing state changed")
	}
}
