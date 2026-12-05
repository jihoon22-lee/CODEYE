package instance

import (
	"io/fs"
	"strconv"
	"syscall"
)

// fileIdentity is the device, inode and status change time of a file: a
// file put in place by rename differs even with the same size and
// modification time, and so does one written in place whose modification
// time was set back (the change time cannot be set). The digest may be
// remembered for it.
func fileIdentity(info fs.FileInfo) (string, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return strconv.FormatUint(uint64(st.Dev), 10) + ":" + strconv.FormatUint(uint64(st.Ino), 10) + ":" +
		strconv.FormatInt(int64(st.Ctim.Sec), 10) + "." + strconv.FormatInt(int64(st.Ctim.Nsec), 10), true
}
