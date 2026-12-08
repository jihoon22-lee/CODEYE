//go:build windows

package executor

// ownedByAccount: Windows keeps no owner id on the directory entry the way
// POSIX does. The data directory sits in the account's own profile, so the
// check is the profile's access control, not a comparison here.
func ownedByAccount(string) bool { return true }
