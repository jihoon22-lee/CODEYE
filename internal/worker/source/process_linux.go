package source

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

func configureGitProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// processGroupGone reports whether no process of the group pgid remains,
// after the group was killed (configureGitProcess's Cancel) and its leader
// reaped: signal 0 to the group fails with ESRCH once every member exited
// and was reaped. Members killed with the leader are reparented and reaped
// by init (or the service's subreaper) within moments, so it asks for up to
// two seconds. A variable so tests can make cleanup unconfirmable.
var processGroupGone = func(pgid int) bool {
	if pgid <= 0 {
		return false
	}
	for range 100 {
		if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}
