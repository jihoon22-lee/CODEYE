//go:build !windows

package main

import (
	"os/exec"
	"os/signal"
	"syscall"
)

// ignoreHangup keeps codeye upgrade running when its terminal goes away
// (a dropped SSH session): SIGHUP is ignored, and so is SIGPIPE, so that a
// write to a closed terminal returns an error instead of ending the process.
// The ignored dispositions pass to the commands it runs.
func ignoreHangup() { signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE) }

// ownProcessGroup puts a command the upgrade runs into a process group of its
// own, so an interrupt typed at the terminal reaches only codeye upgrade,
// which decides whether to stop (before the switch) or to finish (after it).
func ownProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}
