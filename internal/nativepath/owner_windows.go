//go:build windows

package nativepath

import "io/fs"

// OwnedAndClosed: Windows has no owner and mode bits to read here; the
// signed checksum record is the only check there.
func OwnedAndClosed(string) bool { return true }

// OwnedClosedInfo: see OwnedAndClosed.
func OwnedClosedInfo(fs.FileInfo) bool { return true }
