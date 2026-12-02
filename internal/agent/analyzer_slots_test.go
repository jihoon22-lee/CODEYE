package agent

import (
	"errors"
	"runtime"
	"testing"
)

// TC-440: the default analyzer slots share the CPUs among the workers that
// may run at once (static count or autoscale cap), between 1 and 4; an
// explicit value 1..64 is kept and anything else is a usage error.
func TestAnalyzerSlotsDefaultAndBounds(t *testing.T) {
	for _, c := range []struct{ cpus, workers, want int }{
		{12, 1, 4}, {12, 3, 4}, {12, 4, 3}, {12, 6, 2}, {12, 16, 1}, {2, 1, 2}, {1, 1, 1}, {8, 0, 4},
	} {
		if got := DefaultAnalyzerSlots(c.cpus, c.workers); got != c.want {
			t.Errorf("%d CPUs, %d workers: %d slots, want %d", c.cpus, c.workers, got, c.want)
		}
	}
	base := Config{StateDir: t.TempDir(), ControllerURL: "http://127.0.0.1:1", Workers: 1}
	for _, n := range []int{-1, 65} {
		cfg := base
		cfg.AnalyzerSlots = n
		var ee *ExitError
		if _, err := New(cfg); !errors.As(err, &ee) || ee.Code != ExitUsage {
			t.Errorf("--analyzer-slots %d: %v", n, err)
		}
	}
	cfg := base
	cfg.AnalyzerSlots = 7
	a, err := New(cfg)
	if err != nil || a.cfg.AnalyzerSlots != 7 {
		t.Fatalf("explicit slots: %v", err)
	}
	cfg.AnalyzerSlots = 0
	if a, err = New(cfg); err != nil || a.cfg.AnalyzerSlots < 1 || a.cfg.AnalyzerSlots > 4 {
		t.Fatalf("derived slots: %v", err)
	}
	// The CPUs are GOMAXPROCS (a container's CPU quota), not the host's.
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	if a, err = New(cfg); err != nil || a.cfg.AnalyzerSlots != 2 {
		t.Fatalf("slots under GOMAXPROCS 2: %d %v", a.cfg.AnalyzerSlots, err)
	}
	runtime.GOMAXPROCS(1)
	if a, err = New(cfg); err != nil || a.cfg.AnalyzerSlots != 1 {
		t.Fatalf("slots under GOMAXPROCS 1: %d %v", a.cfg.AnalyzerSlots, err)
	}
}
