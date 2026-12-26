package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

func TestPressureNeedsBothWindows(t *testing.T) {
	for _, tc := range []struct {
		cpu, memory string
		want        admissionPressure
	}{
		{"", "", normalLoad},
		{"some avg10=99 avg60=10", "full avg10=1 avg60=40", normalLoad},
		{"some avg10=49.99 avg60=80", "full avg10=5 avg60=4.99", normalLoad},
		{"some avg10=50 avg60=50 avg300=10 total=100", "", paceClaims},
		{"some avg60=90.0 avg10=85.00", "", oneAttempt},
		{"full avg10=95 avg60=95", "some avg10=60 avg60=90", normalLoad},
		{"", "some avg10=90 avg60=90\nfull avg10=12 avg60=5", paceClaims},
		{"some avg10=80 avg60=70", "full avg10=20 avg60=50", oneAttempt},
		{"some avg10=NaN avg60=99", "full avg10=-1 avg60=20", normalLoad},
		{"some avg60=99", "full avg60=101 avg10=20", normalLoad},
		{"some avg60=bad avg10=80", "full avg60=20 avg10=22", oneAttempt},
	} {
		if got := pressureOf([]byte(tc.cpu), []byte(tc.memory)); got != tc.want {
			t.Errorf("cpu %q memory %q, got %q want %q", tc.cpu, tc.memory, got, tc.want)
		}
	}
	for _, tc := range []struct {
		p                   admissionPressure
		cores, active, want int
	}{
		{normalLoad, 12, 3, 12}, {paceClaims, 12, 3, 4}, {paceClaims, 1, 1, 1}, {oneAttempt, 12, 0, 1}, {oneAttempt, 12, 3, 1},
	} {
		if got := tc.p.budget(tc.cores, tc.active); got != tc.want {
			t.Fatalf("budget %+v, got %d", tc, got)
		}
	}
}

// Keep claims pending across an attempt renewal. A previous claim's
// receipt still has to be collected even when a fresh claim must wait.
func TestPressurePacesClaimsButNotRenewals(t *testing.T) {
	for _, tc := range []struct {
		name         string
		p            admissionPressure
		busy, replay bool
		want         int
	}{
		{"normal", normalLoad, true, false, 3},
		{"paced", paceClaims, false, false, 1},
		{"busy", oneAttempt, true, false, 0},
		{"idle", oneAttempt, false, false, 1},
		{"receipt", oneAttempt, true, true, 1},
		{"unanswered", oneAttempt, false, true, 1},
		{"paced unanswered", paceClaims, false, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := make(chan string, 4)
			gate := make(chan struct{})
			capacities := make(chan nodeproto.Capacity, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/claims"):
					start <- r.Header.Get(nodeproto.HeaderIdempotencyKey)
					<-gate
					w.WriteHeader(http.StatusNoContent)
				case strings.Contains(r.URL.Path, "/attempts/"):
					_ = json.NewEncoder(w).Encode(nodeproto.AttemptHeartbeatResponse{ExpiresAt: time.Now().Add(time.Minute), CancelRequested: true})
				default:
					var hb nodeproto.NodeHeartbeatRequest
					if err := json.NewDecoder(r.Body).Decode(&hb); err != nil {
						t.Error(err)
						http.Error(w, "heartbeat", 400)
						return
					}
					capacities <- hb.Capacity
					_ = json.NewEncoder(w).Encode(nodeproto.NodeHeartbeatResponse{})
				}
			}))
			defer server.Close()
			release := sync.OnceFunc(func() { close(gate) })
			defer release()
			client, err := NewClient(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client.nodeID = domain.NewID()
			dir := t.TempDir()
			journal, err := OpenJournal(filepath.Join(dir, "journal.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			defer journal.Close()
			ag := &Agent{cfg: Config{StateDir: dir, Log: io.Discard}, ctx: t.Context(), client: client, journal: journal, workers: map[string]*workerProc{}}
			active := nodeproto.Lease{AttemptID: domain.NewID(), LeaseEpoch: 1}
			for i := range 4 {
				id := domain.NewID()
				worker := &workerProc{id: id, state: nodeproto.WorkerIdle, handlers: []workerproto.HandlerInfo{{Capability: "analysis:stages"}}}
				if i == 0 && tc.busy {
					active.WorkerID = id
					worker.state = nodeproto.WorkerBusy
					worker.att = &activeAttempt{lease: active}
				}
				if i == 3 && tc.replay {
					worker.claimKey = "receipt"
				}
				ag.workers[id] = worker
			}
			ag.readPressure = func() admissionPressure { return tc.p }
			if err := ag.heartbeat(t.Context()); err != nil {
				t.Fatal(err)
			}
			capacity := <-capacities
			expected := 1
			if tc.p == normalLoad {
				expected = runtime.NumCPU()
			}
			if capacity.CPUCores != float64(expected) {
				t.Fatalf("advertised %v cores, want %d", capacity.CPUCores, expected)
			}
			// A registered idle worker exited between report and claim.
			gone := &workerProc{id: domain.NewID(), state: nodeproto.WorkerIdle, registered: true,
				handlers: []workerproto.HandlerInfo{{Capability: "analysis:stages"}}, exited: make(chan struct{})}
			close(gone.exited)
			ag.workers[gone.id] = gone
			ag.kickCh = make(chan struct{}, len(ag.workers))
			ag.claimIdle()
			ag.claimIdle() // a kick before the next heartbeat cannot spend the same allowance again
			ag.mu.Lock()
			pending := ag.claiming
			ag.mu.Unlock()
			if pending != tc.want {
				t.Fatalf("claims %d, want %d", pending, tc.want)
			}
			for range pending {
				select {
				case key := <-start:
					if tc.replay && key != "receipt" {
						t.Fatal("new request displaced receipt")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("claim did not arrive")
				}
			}
			if tc.busy {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				ack, err := client.AttemptHeartbeat(ctx, active.AttemptID, nodeproto.AttemptHeartbeatRequest{WorkerID: active.WorkerID, LeaseEpoch: active.LeaseEpoch})
				cancel()
				if err != nil || !ack.CancelRequested {
					t.Fatalf("cannot renew and receive a cancellation during admission: %+v %v", ack, err)
				}
			}
			release()
			for range pending {
				select {
				case <-ag.kickCh:
				case <-time.After(5 * time.Second):
					t.Fatal("claim did not finish")
				}
			}
		})
	}
}

// TC-1947: the previous claim crossed the heartbeat. The worker was idle
// when sampled but owns the only available slot by the time the reply arrives.
func TestPressureCountsWorkStartedDuringHeartbeat(t *testing.T) {
	dir := t.TempDir()
	journal, err := OpenJournal(filepath.Join(dir, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	worker := &workerProc{id: domain.NewID(), state: nodeproto.WorkerIdle, claimInFlight: true}
	ag := &Agent{
		cfg: Config{StateDir: dir, Log: io.Discard}, ctx: t.Context(), journal: journal,
		workers: map[string]*workerProc{worker.id: worker}, claiming: 1,
		readPressure: func() admissionPressure { return oneAttempt },
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var hb nodeproto.NodeHeartbeatRequest
		if err := json.NewDecoder(r.Body).Decode(&hb); err != nil || len(hb.ObservedWorkers) != 1 ||
			hb.ObservedWorkers[0].State != nodeproto.WorkerIdle || hb.Capacity.CPUCores != 1 {
			t.Error("expected one idle worker and a one-core budget")
		}
		ag.mu.Lock()
		ag.claiming--
		worker.claimInFlight = false
		worker.state = nodeproto.WorkerBusy
		worker.att = &activeAttempt{lease: nodeproto.Lease{AttemptID: domain.NewID(), WorkerID: worker.id}}
		ag.mu.Unlock()
		_ = json.NewEncoder(w).Encode(nodeproto.NodeHeartbeatResponse{})
	}))
	defer server.Close()
	ag.client, err = NewClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	ag.client.nodeID = domain.NewID()
	if err := ag.heartbeat(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ag.freshClaims != 0 {
		t.Fatalf("new claims allowed after the slot filled: %d", ag.freshClaims)
	}
}
