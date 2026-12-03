//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly || windows)

package gobuildcache

import "errors"

// Without a file lock Prepare fails with ErrLockUnavailable and every
// attempt keeps a cache of its own.
type fileLock struct{}

func openLock(string) (*fileLock, error) { return nil, errors.New("file locks unsupported") }

func (*fileLock) tryExclusive() bool { return false }
func (*fileLock) tryShared() bool    { return false }
func (*fileLock) release()           {}
