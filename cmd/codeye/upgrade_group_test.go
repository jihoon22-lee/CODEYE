//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TC-1166: the codeye commands the upgrade runs are in their own process
// group, so Ctrl-C at the terminal reaches the upgrade and not them.
func TestUpgradeChildOwnGroup(t *testing.T) {
	dir := t.TempDir()
	prog := filepath.Join(dir, "codeye")
	if err := os.WriteFile(prog, []byte("#!/bin/sh\necho \"$$ $(cut -d' ' -f5 /proc/$$/stat)\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "out.log")
	if code, err := runCodeyeChild(context.Background(), prog, []string{"PATH=/usr/bin:/bin"}, log, "x"); code != 0 || err != nil {
		t.Fatalf("exit %d %v", code, err)
	}
	raw, _ := os.ReadFile(log)
	f := strings.Fields(string(raw))
	if len(f) != 2 {
		t.Fatalf("output %q", raw)
	}
	pid, _ := strconv.Atoi(f[0])
	pgid, _ := strconv.Atoi(f[1])
	if pgid != pid || pgid == syscall.Getpgrp() {
		t.Errorf("group %d, pid %d, the test's group %d", pgid, pid, syscall.Getpgrp())
	}
}
