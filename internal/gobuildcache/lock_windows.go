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
}

func openLock(p string) (*fileLock, error) {
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	return &fileLock{f: f}, nil
}

func (l *fileLock) lock(flags uint32) error {
	var ol windows.Overlapped
	return windows.LockFileEx(windows.Handle(l.f.Fd()), flags, 0, 1, 0, &ol)
}

func (l *fileLock) tryExclusive() bool {
	l.exclusive = l.lock(windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY) == nil
	return l.exclusive
}

// shared waits for a shared lock, giving up an exclusive one first.
func (l *fileLock) shared() error {
	if l.exclusive {
		var ol windows.Overlapped
		if err := windows.UnlockFileEx(windows.Handle(l.f.Fd()), 0, 1, 0, &ol); err != nil {
			return err
		}
		l.exclusive = false
	}
	return l.lock(0)
}

func (l *fileLock) release() { _ = l.f.Close() }
