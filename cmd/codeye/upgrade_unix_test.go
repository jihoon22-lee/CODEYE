//go:build !windows

package main

import (
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// TC-1166: the upgrade ignores a hang-up (a dropped terminal or SSH session)
// for its whole run: this process survives SIGHUP sent to itself.
func TestUpgradeIgnoresHangup(t *testing.T) {
	ignoreHangup()
	t.Cleanup(func() { signal.Reset(syscall.SIGHUP, syscall.SIGPIPE) })
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if !signal.Ignored(syscall.SIGHUP) {
		t.Error("SIGHUP is not ignored")
	}
}
