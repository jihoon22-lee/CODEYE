//go:build !unix

package instance

import (
	"os/exec"
	"time"
)

// boundProcess bounds the wait for cmd's output after it exits; this system
// has no process group to end.
func boundProcess(cmd *exec.Cmd) { cmd.WaitDelay = 2 * time.Second }

func endProcess(*exec.Cmd) {}
