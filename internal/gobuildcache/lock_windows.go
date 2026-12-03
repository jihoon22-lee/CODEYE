//go:build windows

package gobuildcache

import (
	"os"

	"golang.org/x/sys/windows"
)

// fileLock is a byte-range lock on a file (LockFileEx). Windows releases it
// when the handle closes, a crashed worker's included.
type fileLock struct {
	f         *os.File
	exclusive bool
	shared    bool
}

func openLock(p string) (*fileLock, error) {
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	return &fileLock{f: f}, nil
}

func (l *fileLock) lock(flags uint32) bool {
	var ol windows.Overlapped
	return windows.LockFileEx(windows.Handle(l.f.Fd()), flags|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ol) == nil
}

func (l *fileLock) tryExclusive() bool {
	l.exclusive = l.lock(windows.LOCKFILE_EXCLUSIVE_LOCK)
	return l.exclusive
}

// tryShared takes a shared lock without waiting, giving up an exclusive
// one first.
func (l *fileLock) tryShared() bool {
	if l.shared {
		return true
	}
	if l.exclusive {
		var ol windows.Overlapped
		if windows.UnlockFileEx(windows.Handle(l.f.Fd()), 0, 1, 0, &ol) != nil {
			return false
		}
		l.exclusive = false
	}
	l.shared = l.lock(0)
	return l.shared
}

func (l *fileLock) release() { _ = l.f.Close() }
