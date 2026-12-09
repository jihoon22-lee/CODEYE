package github

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Personal tokens (A128): a web user may keep one token per Git host. Each
// user's tokens are one file <state>/secrets/github-users/<user_id>.json
// (directory 0700, file 0600, replaced atomically) in the format of the
// platform file: host -> Credential with Source SourcePersonal. The database
// keeps what may be shown; a file entry is used only while the user's row
// for the host exists, so a file left by an earlier version of the per-user
// tokens is never read as a token.

// SourcePersonal marks a user's personal token.
const SourcePersonal = "personal"

// ErrPersonalTokenUnavailable: the user's token file, or its entry for the
// host, is missing or cannot be read. It is never answered with another
// credential.
var ErrPersonalTokenUnavailable = errors.New("git_personal_token_unavailable")

// UserCredentialDir is where the service keeps the users' token files.
func UserCredentialDir(stateDir string) string {
	if stateDir == "" {
		return ""
	}
	return filepath.Join(stateDir, "secrets", "github-users")
}

// UserCredentialFile is user's token file in dir; "" for an invalid ID or
// an empty dir, so a crafted ID never names another path.
func UserCredentialFile(dir, user string) string {
	if dir == "" || !domain.ValidID(user) {
		return ""
	}
	return filepath.Join(dir, user+".json")
}

// ReadUserCredentials reads a user's token file; nil without one.
func ReadUserCredentials(path string) (PlatformCredentials, error) {
	return readCredentialFile(path, "personal GitHub")
}

// UserHostToken is the token of host in the user's file. A missing file,
// one that does not decode, or a file without that host is
// ErrPersonalTokenUnavailable.
func UserHostToken(path, host string) (string, error) {
	creds, err := ReadUserCredentials(path)
	if err != nil || creds == nil {
		return "", ErrPersonalTokenUnavailable
	}
	cred, ok := creds[host]
	if !ok || cred.Source != SourcePersonal {
		return "", ErrPersonalTokenUnavailable
	}
	return cred.Token, nil
}

var userCredentialsMu sync.Mutex

// UpdateUserCredentials applies change to a user's tokens under a
// process-wide lock and replaces the file atomically; with no entry left the
// file is removed. A file that does not decode (one of the earlier per-user
// format, or damaged) holds no usable token: change starts from no entries
// and the file is replaced. change returns false to write nothing.
func UpdateUserCredentials(path string, change func(PlatformCredentials) (bool, error)) error {
	if path == "" {
		return errors.New("no personal token file")
	}
	userCredentialsMu.Lock()
	defer userCredentialsMu.Unlock()
	creds, err := ReadUserCredentials(path)
	if err != nil {
		if _, statErr := os.Lstat(path); statErr != nil {
			return err
		}
		creds = nil
	}
	if creds == nil {
		creds = PlatformCredentials{}
	}
	if write, err := change(creds); err != nil || !write {
		return err
	}
	if len(creds) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("cannot remove the personal token file")
		}
		return nil
	}
	return WritePlatformCredentials(path, creds)
}
