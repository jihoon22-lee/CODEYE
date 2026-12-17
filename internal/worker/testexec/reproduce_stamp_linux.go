//go:build linux

package testexec

import (
	"os"
	"syscall"
)

// fileStamp identifies one file's content without reading it: a write,
// truncation, replacement or mode change moves the change time, which a
// process cannot set back.
type fileStamp struct {
	missing        bool
	dev, ino       uint64
	mode           uint32
	size           int64
	mtime, ctime   int64
	mtimeN, ctimeN int64
}

func stampOf(root *os.Root, p string) fileStamp {
	fi, err := root.Lstat(p)
	if err != nil {
		return fileStamp{missing: true}
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fileStamp{missing: true}
	}
	return fileStamp{dev: uint64(st.Dev), ino: st.Ino, mode: uint32(fi.Mode()), size: fi.Size(),
		mtime: int64(st.Mtim.Sec), mtimeN: int64(st.Mtim.Nsec), ctime: int64(st.Ctim.Sec), ctimeN: int64(st.Ctim.Nsec)}
}
