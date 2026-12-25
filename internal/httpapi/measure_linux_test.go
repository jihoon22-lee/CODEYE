//go:build codeye_measure && linux

package httpapi

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

func TestMeasureAPI(t *testing.T) {
	e := newEnv(t)
	f := e.nodeFixture()
	u := f.user
	run := e.createRun(u, f.projectID)
	row := func(name string, workers int, d time.Duration, status int, bytes int) {
		v, _ := json.Marshal(map[string]any{"name": name, "n": workers, "ms": float64(d) / 1e6, "status": status, "bytes": bytes})
		fmt.Println("MEASURE", string(v))
	}
	s := e.openStream("", u, run, "?cursor=0", "")
	s.until(isView)
	n := e.enrollNode(f.root.ID)
	a := e.claimHTTP(f, n, domain.NewID(), 1)
	a.snapshot()
	for i := 0; i < 12; i++ {
		time.Sleep(time.Duration((i*137)%860) * time.Millisecond)
		key := fmt.Sprintf("job%d", i)
		a.task(key, "static_analysis")
		start := time.Now()
		s.until(func(m sseMessage) bool { return m.event == "" && m.data["type"] == "task.created" })
		s.until(isView)
		row("sse", 1, time.Since(start), 200, 0)
	}
	s.close()
	for _, w := range []int{1, 4, 8} {
		for _, kind := range []string{"create", "view", "history"} {
			var wg sync.WaitGroup
			for i := 0; i < w; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for j := 0; j < 104/w; j++ {
						start := time.Now()
						var r resp
						switch kind {
						case "create":
							r = e.do("POST", "/api/v1/projects/"+f.projectID+"/runs", map[string]any{"profile": "stages", "source_policy": "latest_at_acquire", "scope": map[string]any{"kind": "full"}}, opts{cookie: u.cookie, csrf: u.csrf, idem: domain.NewID()})
						case "view":
							r = e.do("GET", "/api/v1/runs/"+run, nil, u.o())
						case "history":
							r = e.do("GET", "/api/v1/projects/"+f.projectID+"/runs?limit=50", nil, u.o())
						}
						if (kind == "create" && r.status != 202) || (kind != "create" && r.status != 200) {
							t.Errorf("%s: status %d %s after %v, clients %d", kind, r.status, r.code(), time.Since(start), w)
							return
						}
						if j > 0 {
							row(kind, w, time.Since(start), r.status, len(r.raw))
						}
					}
				}()
			}
			wg.Wait()
		}
	}
}

// The Go process runs both the HTTP server and the loopback client.
// PostgreSQL has its own process and is not included in this number.
func measuredCPU(t *testing.T) time.Duration {
	t.Helper()
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		t.Fatal(err)
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}

func TestMeasureContention(t *testing.T) {
	writers := 8
	if os.Getenv("CODEYE_TEST_WRITERS") == "16" {
		writers = 16
	}
	e := newEnv(t)
	u := e.newUser()
	var projects []string
	for range 8 {
		projects = append(projects, registerProject(e, u))
	}
	ids := map[string]bool{}
	for _, p := range projects {
		ids[p] = true
	}
	if len(ids) != 8 {
		t.Fatal("project count", len(ids))
	}
	for i := 0; i < 8; i++ {
		e.createRun(u, projects[i])
	}
	order := []string{"one", "many", "many", "one", "one", "many", "many", "one", "replay"}
	if os.Getenv("CODEYE_TEST_REVERSE") == "1" {
		for i, k := range order {
			switch k {
			case "one":
				order[i] = "many"
			case "many":
				order[i] = "one"
			}
		}
	}
	for step, kind := range order {
		var wg sync.WaitGroup
		gate := make(chan bool)
		var mu sync.Mutex
		seen := map[string]int{}
		key := domain.NewID()
		before := e.pool.Stat()
		for i := 0; i < writers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				p := projects[0]
				if kind == "many" {
					p = projects[i%len(projects)]
				}
				<-gate
				for j := 0; j < 80/writers; j++ {
					k := key
					if kind != "replay" {
						k = domain.NewID()
					}
					start := time.Now()
					r := e.do("POST", "/api/v1/projects/"+p+"/runs", map[string]any{"profile": "stages", "source_policy": "latest_at_acquire", "scope": map[string]any{"kind": "full"}}, opts{cookie: u.cookie, csrf: u.csrf, idem: k})
					d := time.Since(start)
					if r.status != 202 {
						t.Errorf("%s: status %d %s after %v, writers %d, pool connections %d", kind, r.status, r.code(), d, writers, e.pool.Stat().TotalConns())
						return
					}
					mu.Lock()
					seen[r.body["id"].(string)]++
					mu.Unlock()
					v, _ := json.Marshal(map[string]any{"name": kind, "step": step, "ms": float64(d) / 1e6, "status": r.status})
					fmt.Println("MEASURE", string(v))
				}
			}()
		}
		cpu := measuredCPU(t)
		start := time.Now()
		close(gate)
		wg.Wait()
		elapsed, used := time.Since(start), measuredCPU(t)-cpu
		after := e.pool.Stat()
		want := 80
		if kind == "replay" {
			want = 1
		}
		if len(seen) != want {
			t.Fatalf("%s: %d distinct run IDs", kind, len(seen))
		}
		v, _ := json.Marshal(map[string]any{
			"name": kind + "-total", "step": step, "writers": writers, "unique": len(seen),
			"ms": float64(elapsed) / 1e6, "cpuMs": float64(used) / 1e6,
			"maxConns": after.MaxConns(), "connections": after.TotalConns(),
			"poolMs":   float64(after.AcquireDuration()-before.AcquireDuration()) / 1e6,
			"acquires": after.AcquireCount() - before.AcquireCount(),
		})
		fmt.Println("MEASURE", string(v))
	}
}
