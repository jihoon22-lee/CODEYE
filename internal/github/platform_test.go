package github

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestPlatformCredentialsReplaceStaleHosts(t *testing.T) {
	path := PlatformCredentialFile(t.TempDir())
	const internal = "ghe.corp.example:8443"
	creds := PlatformCredentials{
		Host:     {SchemaVersion: CredentialSchema, Host: Host, Token: "tok-fixture-public"},
		internal: {SchemaVersion: CredentialSchema, Host: internal, Token: "tok-fixture-enterprise"},
	}
	if err := WritePlatformCredentials(path, creds); err != nil {
		t.Fatal(err)
	}
	if actual, err := ReadPlatformCredentials(path); err != nil || len(actual) != 2 {
		t.Fatalf("platform credential read failed: %v", err)
	}
	if runtime.GOOS != "windows" {
		for file, mode := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
			if info, err := os.Stat(file); err != nil || info.Mode().Perm() != mode {
				t.Fatalf("platform credential permissions: %v", err)
			}
		}
	}
	delete(creds, Host)
	if err := WritePlatformCredentials(path, creds); err != nil {
		t.Fatal(err)
	}
	if actual, err := ReadPlatformCredentials(path); err != nil || len(actual) != 1 || actual[internal].Host != internal {
		t.Fatalf("platform credential replacement failed: %v", err)
	}
	p := Platform{CredentialFile: path, Hosts: []string{Host, internal}, Offline: true}
	if public, _ := p.Client(Host, ""); public != nil {
		t.Fatal("public API is available offline")
	}
	if enterprise, _ := p.Client(internal, ""); enterprise == nil || enterprise.BaseURL != "https://"+internal+"/api/v3" || enterprise.Token != creds[internal].Token {
		t.Fatal("enterprise platform credential is unavailable offline")
	}
	if wrong, _ := p.Client(internal, "https://another.corp.example/api/v3"); wrong != nil {
		t.Fatal("enterprise credential is available to another origin")
	}
}

// TC-1065: the stored credentials are changed under a lock and replaced
// atomically; a file that cannot be read is left as it is; the source field is
// optional for readers (an entry written before it existed is a platform
// entry) and a reader that does not know it ignores it.
func TestUpdatePlatformCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets", "github-platform.json")
	token := "gh" + "p_" + strings.Repeat("a", 36)
	var wg sync.WaitGroup
	for _, host := range []string{"github.com", "a.example.test", "b.example.test", "c.example.test"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := UpdatePlatformCredentials(path, func(c PlatformCredentials) (bool, error) {
				c[host] = Credential{SchemaVersion: CredentialSchema, Host: host, Token: token, Source: SourceAdministrator}
				return true, nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	creds, err := ReadPlatformCredentials(path)
	if err != nil || len(creds) != 4 {
		t.Fatalf("concurrent updates lost an entry: %v %v", creds, err)
	}
	if err := UpdatePlatformCredentials(path, func(PlatformCredentials) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
	// A change that leaves no entry removes the file instead of writing {}.
	if err := UpdatePlatformCredentials(path, func(c PlatformCredentials) (bool, error) { clear(c); return true, nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("an empty change left a file: %v", err)
	}
	// An entry without the source field decodes (an older file).
	old := `{"github.com":{"schema_version":"0.1","host":"github.com","token":"` + token + `","source":"platform"}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if creds, err := ReadPlatformCredentials(path); err != nil || creds["github.com"].Source == SourceAdministrator {
		t.Fatalf("%v %v", creds, err)
	}
	// A file that does not decode is not rewritten.
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = UpdatePlatformCredentials(path, func(c PlatformCredentials) (bool, error) { c["github.com"] = Credential{}; return true, nil })
	if raw, _ := os.ReadFile(path); err == nil || string(raw) != "{broken" {
		t.Fatalf("damaged file rewritten: %q %v", raw, err)
	}
}
