package agent

import (
	"path/filepath"
	"testing"
)

// The node's login flags are one of three modes; a shared login excludes
// the key file, store needs its data directory and home the
// account's home.
func TestCheckOpenCodeLogin(t *testing.T) {
	// Absolute paths in the platform's own form.
	d, k, h := filepath.Join(t.TempDir(), "d"), filepath.Join(t.TempDir(), "k"), t.TempDir()
	for name, c := range map[string]struct {
		cfg Config
		ok  bool
	}{
		"absent":                {Config{}, true},
		"managed":               {Config{ModelOpenCodeLogin: "managed"}, true},
		"managed with a dir":    {Config{ModelOpenCodeDataDir: d}, false},
		"store":                 {Config{ModelOpenCodeLogin: "store", ModelOpenCodeDataDir: d}, true},
		"store without a dir":   {Config{ModelOpenCodeLogin: "store"}, false},
		"store, relative dir":   {Config{ModelOpenCodeLogin: "store", ModelOpenCodeDataDir: "d"}, false},
		"store with a key file": {Config{ModelOpenCodeLogin: "store", ModelOpenCodeDataDir: d, ModelCredentialFile: k}, false},
		"home":                  {Config{ModelOpenCodeLogin: "home", ModelOpenCodeHome: h}, true},
		"home without a home":   {Config{ModelOpenCodeLogin: "home"}, false},
		"home with a dir":       {Config{ModelOpenCodeLogin: "home", ModelOpenCodeHome: h, ModelOpenCodeDataDir: d}, false},
		"unknown":               {Config{ModelOpenCodeLogin: "both"}, false},
	} {
		if err := checkOpenCodeLogin(c.cfg); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
