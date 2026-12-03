//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly || windows)

package gobuildcache

import "errors"

// Without a file lock the cache is never trimmed while preparing (another
// attempt could be reading the entries).
type fileLock struct{}

func openLock(string) (*fileLock, error) { return nil, errors.New("file locks unsupported") }

func (*fileLock) tryExclusive() bool { return false }
func (*fileLock) shared() error      { return errors.New("file locks unsupported") }
func (*fileLock) release()           {}
