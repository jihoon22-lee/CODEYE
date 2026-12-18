//go:build !windows

package nativepath

import (
	"io/fs"
	"os"
	"syscall"
)

// OwnedAndClosed reports whether the path (not followed if it is a link)
// passes OwnedClosedInfo.
func OwnedAndClosed(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && OwnedClosedInfo(st)
}

// OwnedClosedInfo reports whether the entry belongs to the account the
// service runs as, is not a link, and neither its group nor everyone else
// may write it. A regular file must also have a single hard link, so no
// other name (somewhere else the account can write) reaches the same bytes.
func OwnedClosedInfo(st fs.FileInfo) bool {
	if st.Mode()&fs.ModeSymlink != 0 || st.Mode().Perm()&0o022 != 0 {
		return false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || int(sys.Uid) != os.Getuid() {
		return false
	}
	return !st.Mode().IsRegular() || sys.Nlink == 1
}
