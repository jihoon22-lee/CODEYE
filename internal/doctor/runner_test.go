package doctor

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestProbeHelper(t *testing.T) {
	mode := os.Getenv("CODEYE_PROBE_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "env":
		if os.Getenv("CODEYE_SENTINEL_SECRET") != "" {
			fmt.Print("leaked")
			os.Exit(3)
		}
		cwd, _ := os.Getwd()
		if cwd != os.Getenv("HOME") {
			os.Exit(4)
		}
		fmt.Print("version 1.2.3")
	case "flood":
		fmt.Print(strings.Repeat("x", 20000))
	case "wait":
		time.Sleep(10 * time.Second)
	case "fail":
		fmt.Print("secret")
		os.Exit(7)
	}
	os.Exit(0)
}

func TestProbeOutputBoundary(t *testing.T) {
	// The child must always be able to finish writing. Only the first
	// 8192 bytes are kept, even if the limit falls between writes.
	var w cappedWriter
	for _, part := range []string{strings.Repeat("x", 8191), "y"} {
		n, err := w.Write([]byte(part))
		if err != nil || n != len(part) || w.exceeded {
			t.Fatalf("within limit: wrote %d, exceeded=%v, err=%v", n, w.exceeded, err)
		}
	}
	want := strings.Repeat("x", 8191) + "y"
	if string(w.data) != want {
		t.Fatalf("lost output at the limit: %d bytes", len(w.data))
	}
	for _, extra := range []string{"z", "more"} {
		n, err := w.Write([]byte(extra))
		if err != nil || n != len(extra) || !w.exceeded || string(w.data) != want {
			t.Fatalf("past limit: wrote %d, kept %d, exceeded=%v, err=%v", n, len(w.data), w.exceeded, err)
		}
	}
}

func TestNativeRunner(t *testing.T) {
	t.Setenv("CODEYE_SENTINEL_SECRET", "must-not-inherit")
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Use the doctor default for checks that must get past startup
	// (including the race runtime). Only "wait" tests expiry.
	const probeTimeout = 5 * time.Second
	for _, tc := range []struct {
		mode, reason string
		timeout      time.Duration
	}{
		{"env", "", probeTimeout},
		{"flood", "output_limit", probeTimeout},
		{"fail", "probe_failed", probeTimeout},
		{"wait", "recovery_required", 50 * time.Millisecond},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			env := []string{"CODEYE_PROBE_HELPER=" + tc.mode, "GORACE=atexit_sleep_ms=0"}
			if testing.CoverMode() != "" {
				// Otherwise the coverage runtime adds a warning to the version line.
				env = append(env, "GOCOVERDIR="+t.TempDir())
			}
			start := time.Now()
			r := (NativeRunner{}).Run(t.Context(), Command{
				Name: binary, Args: []string{"-test.run=^TestProbeHelper$"},
				Env:     env,
				Timeout: tc.timeout,
			})
			if r.Reason != tc.reason {
				t.Fatalf("got %q, want %q", r.Reason, tc.reason)
			}
			if elapsed := time.Since(start); elapsed > max(3*time.Second, tc.timeout+time.Second) {
				t.Fatalf("probe exceeded time bound: %v", elapsed)
			}
			if len(r.Output) > 8192 || tc.mode == "flood" && r.Output != strings.Repeat("x", 8192) {
				t.Fatalf("unexpected output length: %d", len(r.Output))
			}
			if tc.mode == "env" && r.Output != "version 1.2.3" {
				t.Fatalf("expected the version alone, got %d bytes", len(r.Output))
			}
		})
	}
	r := (NativeRunner{}).Run(context.Background(), Command{Name: "codeye-definitely-missing-binary", Timeout: time.Second})
	if r.Reason != "executable_missing" {
		t.Fatalf("%+v", r)
	}
}

func TestGoProbeUsesPrivateTelemetryOffMode(t *testing.T) {
	result := (NativeRunner{}).Run(t.Context(), Command{Name: "go", Args: []string{"env", "GOTELEMETRY"}, Timeout: 10 * time.Second})
	if result.Reason != "" || strings.TrimSpace(result.Output) != "off" {
		t.Fatalf("Go probe telemetry mode: %q (%s)", result.Output, result.Reason)
	}
}
