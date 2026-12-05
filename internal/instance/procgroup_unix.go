//go:build unix

package instance

import (
	"os/exec"
	"syscall"
	"time"
)

// boundProcess starts cmd in its own process group, ends the whole group
// when the context ends, and bounds the wait for its output after the
// process exits, so a child left holding stdout cannot hold the caller.
func boundProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
}

// endProcess ends what is left of cmd's process group.
func endProcess(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
