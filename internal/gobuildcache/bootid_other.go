//go:build !linux

package gobuildcache

// BootID is "" where the host's boot is not identified (Windows and
// others): only the agent's orderly-stop mark then decides whether the
// caches are kept after a restart.
func BootID() string { return "" }
