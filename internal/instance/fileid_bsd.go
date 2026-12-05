//go:build darwin || freebsd || netbsd

package instance

import (
	"io/fs"
	"strconv"
	"syscall"
)

// fileIdentity is the device, inode and status change time of a file, as on
// Linux: a rename or a rewrite whose modification time was set back changes
// it. The digest may be remembered for it.
func fileIdentity(info fs.FileInfo) (string, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return strconv.FormatUint(uint64(st.Dev), 10) + ":" + strconv.FormatUint(uint64(st.Ino), 10) + ":" +
		strconv.FormatInt(int64(st.Ctimespec.Sec), 10) + "." + strconv.FormatInt(int64(st.Ctimespec.Nsec), 10), true
}
