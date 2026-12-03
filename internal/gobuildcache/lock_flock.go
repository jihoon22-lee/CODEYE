//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package gobuildcache

import (
	"os"
	"syscall"
)

// fileLock is an advisory lock on a file (flock). The process's lock goes
// with the descriptor, so a crashed worker holds nothing; the tools it
// starts do not inherit the descriptor (close-on-exec).
type fileLock struct{ f *os.File }

func openLock(p string) (*fileLock, error) {
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	return &fileLock{f: f}, nil
}

func (l *fileLock) tryExclusive() bool {
	return syscall.Flock(int(l.f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
}

// tryShared takes a shared lock without waiting, converting an exclusive
// one.
func (l *fileLock) tryShared() bool {
	return syscall.Flock(int(l.f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) == nil
}

func (l *fileLock) release() { _ = l.f.Close() }
