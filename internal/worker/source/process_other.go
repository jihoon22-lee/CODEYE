//go:build !linux

package source

import "os/exec"

func configureGitProcess(cmd *exec.Cmd) {}

// processGroupGone cannot be confirmed off Linux: git runs without its own
// process group there and a stop kills only the git process itself, so a
// stopped change step leaves the acquisition uncertain (recovery_required),
// as every other stopped git command does on these systems.
var processGroupGone = func(int) bool { return false }
