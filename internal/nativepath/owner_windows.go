//go:build windows

package nativepath

// OwnedAndClosed: Windows has no owner and mode bits to read here; the
// module cache's ziphash check is the only check there.
func OwnedAndClosed(string) bool { return true }
