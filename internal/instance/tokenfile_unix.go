//go:build !windows

package instance

import (
	"os"
	"syscall"
)

// openTokenFile opens path without following a link and without blocking on
// a pipe that replaced the file after it was examined.
func openTokenFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
