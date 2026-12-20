//go:build linux

package instance

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A PostgreSQL program runs in its own process group (an interrupt typed at
// the terminal reaches the codeye command, not the program), and the end of
// its context ends the whole group, a grandchild included.
func TestPostgresProgramOwnGroup(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "ids")
	prog := filepath.Join(dir, "pg_fake")
	script := "#!/bin/sh\nsleep 60 &\necho \"$$ $(cut -d' ' -f5 /proc/$$/stat) $!\" > " + out + "\nwait\n"
	if err := os.WriteFile(prog, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, _, err := runPG(context.Background(), prog, nil, 2*time.Second)
	if err == nil || !strings.Contains(err.Error(), "timed out") || time.Since(start) > 20*time.Second {
		t.Fatalf("runPG: %v after %v", err, time.Since(start))
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(string(raw))
	if len(f) != 3 {
		t.Fatalf("ids %q", raw)
	}
	pid, _ := strconv.Atoi(f[0])
	pgid, _ := strconv.Atoi(f[1])
	grandchild, _ := strconv.Atoi(f[2])
	if pgid != pid || pgid == syscall.Getpgrp() {
		t.Errorf("the program's group is %d (its pid %d, the test's group %d)", pgid, pid, syscall.Getpgrp())
	}
	gone := false
	for deadline := time.Now().Add(5 * time.Second); !gone && time.Now().Before(deadline); {
		if gone = !alive(grandchild); !gone {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if !gone {
		_ = syscall.Kill(grandchild, syscall.SIGKILL)
		t.Error("the grandchild outlived the context")
	}
}

// alive: pid exists and has not exited. A killed process is a zombie (Z)
// until it is reaped and passes through the dead state (X, x) while the
// kernel releases it, so a second look right after a zombie can find X.
func alive(pid int) bool {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	s := string(raw)
	i := strings.LastIndexByte(s, ')')
	if i < 0 || len(s) < i+3 {
		return true
	}
	return s[i+2] != 'Z' && s[i+2] != 'X' && s[i+2] != 'x'
}
