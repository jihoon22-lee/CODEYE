package github

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TC-999: a user's personal tokens are one file per account under
// secrets/github-users (directory 0700, file 0600, replaced atomically) in
// the platform file's format. A crafted account ID names no file; a missing
// file, an undecodable one and a file without the host are
// ErrPersonalTokenUnavailable, never another token; a file of the earlier
// per-user format holds no usable token and is replaced by the next save;
// with no entry left the file is removed. The personal client sends only
// that user's token for that host.
func TestUserCredentialFiles(t *testing.T) {
	state := t.TempDir()
	dir := UserCredentialDir(state)
	if dir != filepath.Join(state, "secrets", "github-users") || UserCredentialDir("") != "" {
		t.Fatalf("dir %q", dir)
	}
	user := "0195f3a0-0000-7000-8000-000000000001"
	path := UserCredentialFile(dir, user)
	for _, bad := range []string{"", "../x", "0195f3a0-0000-7000-8000-00000000000/", "ADMIN"} {
		if UserCredentialFile(dir, bad) != "" {
			t.Fatalf("file for %q", bad)
		}
	}
	token := "gh" + "p_" + strings.Repeat("p", 36)
	if _, err := UserHostToken(path, "github.com"); !errors.Is(err, ErrPersonalTokenUnavailable) {
		t.Fatalf("no file: %v", err)
	}
	// The earlier per-user format (one object) is not a token for a host.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := `{"schema_version":"0.1","host":"github.com","token":"` + token + `","source":"web"}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := UserHostToken(path, "github.com"); !errors.Is(err, ErrPersonalTokenUnavailable) {
		t.Fatalf("legacy file: %v", err)
	}
	err := UpdateUserCredentials(path, func(c PlatformCredentials) (bool, error) {
		if len(c) != 0 {
			t.Fatalf("legacy entries reached the change: %v", c)
		}
		c["github.com"] = Credential{SchemaVersion: CredentialSchema, Host: "github.com", Token: token, Source: SourcePersonal, Login: "octo"}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := UserHostToken(path, "github.com"); err != nil || got != token {
		t.Fatalf("saved token %v", err)
	}
	if _, err := UserHostToken(path, "ghe.example.test"); !errors.Is(err, ErrPersonalTokenUnavailable) {
		t.Fatalf("other host: %v", err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("file mode %v %v", info, err)
		}
		if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode %v %v", info, err)
		}
	}
	// A platform-format entry of another source is not a personal token.
	if err := WritePlatformCredentials(path, PlatformCredentials{"github.com": {SchemaVersion: CredentialSchema, Host: "github.com", Token: token, Source: SourcePlatform}}); err != nil {
		t.Fatal(err)
	}
	if _, err := UserHostToken(path, "github.com"); !errors.Is(err, ErrPersonalTokenUnavailable) {
		t.Fatalf("platform entry in a user file: %v", err)
	}
	// The personal client never answers with another credential.
	platformToken := "gh" + "p_" + strings.Repeat("q", 36)
	platformFile := PlatformCredentialFile(state)
	if err := WritePlatformCredentials(platformFile, PlatformCredentials{"github.com": {SchemaVersion: CredentialSchema, Host: "github.com", Token: platformToken, Source: SourcePlatform}}); err != nil {
		t.Fatal(err)
	}
	p := Platform{CredentialFile: platformFile, UserCredentialDir: dir, PublicAPI: "https://api.example.test"}
	if c, _, err := p.PersonalClient(user, "github.com", ""); c != nil || !errors.Is(err, ErrPersonalTokenUnavailable) {
		t.Fatalf("client without a personal entry: %v %v", c, err)
	}
	if err := UpdateUserCredentials(path, func(c PlatformCredentials) (bool, error) {
		c["github.com"] = Credential{SchemaVersion: CredentialSchema, Host: "github.com", Token: token, Source: SourcePersonal, Login: "octo"}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	c, login, err := p.PersonalClient(user, "github.com", "")
	if err != nil || c == nil || c.Token != token || login != "octo" || c.BaseURL != "https://api.example.test" {
		t.Fatalf("personal client %v %q %v", c, login, err)
	}
	if c, _, err := p.PersonalClient("0195f3a0-0000-7000-8000-000000000002", "github.com", ""); c != nil || !errors.Is(err, ErrPersonalTokenUnavailable) {
		t.Fatalf("another user's client: %v", err)
	}
	if c, _, err := (Platform{UserCredentialDir: dir, Offline: true}).PersonalClient(user, "github.com", ""); c != nil || !errors.Is(err, ErrNotGitHubProject) {
		t.Fatalf("offline public host: %v", err)
	}
	// Removing the last entry removes the file.
	if err := UpdateUserCredentials(path, func(c PlatformCredentials) (bool, error) { delete(c, "github.com"); return true, nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty file kept: %v", err)
	}
	if UpdateUserCredentials("", func(PlatformCredentials) (bool, error) { return true, nil }) == nil {
		t.Fatal("update without a path")
	}
}
