//go:build !unix

package instance

import "io/fs"

// fileIdentity has no file identity on this platform: the digest is
// remembered for the path, size and modification time only.
func fileIdentity(fs.FileInfo) string { return "" }
