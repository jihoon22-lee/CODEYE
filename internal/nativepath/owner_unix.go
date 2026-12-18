//go:build !windows

package nativepath

import (
	"os"
	"syscall"
)

// OwnedAndClosed reports whether the path belongs to the account the service runs as and
// neither its group nor everyone else may write it.
func OwnedAndClosed(p string) bool {
	st, err := os.Lstat(p)
	if err != nil || st.Mode().Perm()&0o022 != 0 {
		return false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(sys.Uid) == os.Getuid()
}
