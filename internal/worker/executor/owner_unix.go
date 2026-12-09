//go:build !windows

package executor

import (
	"os"
	"syscall"
)

// ownedByAccount reports whether path belongs to the account the process
// runs as.
func ownedByAccount(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
