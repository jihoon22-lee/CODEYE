//go:build !linux && !darwin && !freebsd && !netbsd

package instance

import "io/fs"

// fileIdentity gives no identity that a rewrite cannot set back on this
// system (Windows among them): the digest is not remembered and every check
// reads the file.
func fileIdentity(fs.FileInfo) (string, bool) { return "", false }
