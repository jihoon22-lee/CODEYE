//go:build !linux

package testexec

import "os"

// fileStamp is the size, mode and modification time of one file. The
// reproduction runs only under the Linux isolation, which has the change
// time as well.
type fileStamp struct {
	missing bool
	mode    uint32
	size    int64
	mtime   int64
}

func stampOf(p string) fileStamp {
	fi, err := os.Lstat(p)
	if err != nil {
		return fileStamp{missing: true}
	}
	return fileStamp{mode: uint32(fi.Mode()), size: fi.Size(), mtime: fi.ModTime().UnixNano()}
}
