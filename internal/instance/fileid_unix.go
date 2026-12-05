//go:build unix && !linux

package instance

import (
	"io/fs"
	"strconv"
	"syscall"
)

// fileIdentity is the device and inode of a file: a file put in place by
// rename differs even with the same size and modification time.
func fileIdentity(info fs.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return strconv.FormatUint(uint64(st.Dev), 10) + ":" + strconv.FormatUint(uint64(st.Ino), 10)
}
