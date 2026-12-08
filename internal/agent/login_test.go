package agent

import "testing"

// The node's login flags are one of three modes; a shared login excludes
// the key and relay files, store needs its data directory and home the
// account's home.
func TestCheckOpenCodeLogin(t *testing.T) {
	for name, c := range map[string]struct {
		cfg Config
		ok  bool
	}{
		"absent":                {Config{}, true},
		"managed":               {Config{ModelOpenCodeLogin: "managed"}, true},
		"managed with a dir":    {Config{ModelOpenCodeDataDir: "/srv/d"}, false},
		"store":                 {Config{ModelOpenCodeLogin: "store", ModelOpenCodeDataDir: "/srv/d"}, true},
		"store without a dir":   {Config{ModelOpenCodeLogin: "store"}, false},
		"store, relative dir":   {Config{ModelOpenCodeLogin: "store", ModelOpenCodeDataDir: "d"}, false},
		"store with a key file": {Config{ModelOpenCodeLogin: "store", ModelOpenCodeDataDir: "/srv/d", ModelCredentialFile: "/srv/k"}, false},
		"home":                  {Config{ModelOpenCodeLogin: "home", ModelOpenCodeHome: "/home/svc"}, true},
		"home without a home":   {Config{ModelOpenCodeLogin: "home"}, false},
		"home with a dir":       {Config{ModelOpenCodeLogin: "home", ModelOpenCodeHome: "/home/svc", ModelOpenCodeDataDir: "/srv/d"}, false},
		"home with a relay":     {Config{ModelOpenCodeLogin: "home", ModelOpenCodeHome: "/home/svc", ModelRelayFile: "/srv/r"}, false},
		"unknown":               {Config{ModelOpenCodeLogin: "both"}, false},
	} {
		if err := checkOpenCodeLogin(c.cfg); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
