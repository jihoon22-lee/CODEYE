//go:build !windows

package opencode

import (
	"os"
	"syscall"
)

// openHeld opens a hold record without following a symbolic link and
// without waiting on a FIFO; readHeldFile rejects what is not a regular
// file.
func openHeld(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
