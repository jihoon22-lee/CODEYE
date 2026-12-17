package instance

import (
	"path/filepath"
	"strings"
	"testing"
)

// TC-1441: this build refuses agent.model.reproduction_tests turned on, so
// the setting never is accepted and silently does nothing; off, or absent,
// the configuration loads as before.
func TestReproductionSettingIsRefusedOn(t *testing.T) {
	base := t.TempDir()
	state := filepath.Join(base, "state")
	model := func(extra string) string {
		return cfg(state, `,"agent":{"model":{"opencode":`+q(filepath.Join(base, "oc"))+`,"name":"p/m"`+extra+`}}`)
	}
	_, err := Parse([]byte(model(`,"reproduction_tests":true`)), tools)
	if err == nil || !strings.Contains(err.Error(), "agent.model.reproduction_tests is not available in this build") {
		t.Fatalf("on: %v", err)
	}
	for _, extra := range []string{``, `,"reproduction_tests":false`} {
		c, err := Parse([]byte(model(extra)), tools)
		if err != nil {
			t.Fatalf("%q: %v", extra, err)
		}
		if c.Agent.Model.ReviewOptions().ReproductionTests {
			t.Fatalf("%q: the setting is on", extra)
		}
	}
}
