//go:build windows

package opencode

import (
	"errors"
	"os"
)

// openHeld opens a hold record only when the name itself is a regular file
// (not a link or reparse point) and the file opened is that same file.
func openHeld(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("hold record is not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if after, err := f.Stat(); err != nil || !os.SameFile(before, after) {
		_ = f.Close()
		return nil, errors.New("hold record changed while opened")
	}
	return f, nil
}
