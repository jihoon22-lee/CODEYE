package record

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The record and the managed profile speak one language for a model identity:
// every name the profile can run is one a call record keeps, and the other
// way round.
func TestModelIdentityAgreesWithTheManagedProfile(t *testing.T) {
	names := map[string]bool{
		"local/Local LLM":           true,
		"local/Two Words:free":      true,
		"local/vendor/model@2+x":    true,
		"openai/gpt-6.2-sol":        true,
		"codeye-gateway/some-model": true,
		strings.Repeat("p", 40) + "/" + strings.Repeat("a", 119): true,
		strings.Repeat("p", 40) + "/" + strings.Repeat("a", 120): false,
		"local/a  b": false, "local/a ": false, "local/ a": false, "local/a\tb": false,
		"local/a b": false, "local/../x": false, "local/a//b": false, "local": false,
		"Local/x": false, "": false, "local/a#b": false,
	}
	for name, want := range names {
		if got := executor.ValidOpenCodeModel(name); got != want {
			t.Errorf("executor %q: %v", name, got)
		}
		if got := ValidModelIdentity(name); got != want {
			t.Errorf("record %q: %v", name, got)
		}
	}
	if ValidModelIdentity("local/sk-" + strings.Repeat("a", 20)) {
		t.Error("a credential-shaped name is kept in a record")
	}
}

// A call made through a release that carries build metadata keeps that
// release in its record.
func TestRecordKeepsAReleaseWithBuildMetadata(t *testing.T) {
	for _, release := range []string{"1.19.6", "2.4.5+abc123", "2.4.5-rc.1+build.7"} {
		_, r, want := example(t, StageVerify)
		r.Calls = append([]Call{}, r.Calls...)
		r.Calls[0].Version = release
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Decode(b, want); err != nil {
			t.Errorf("%q: %v", release, err)
		}
	}
	for _, release := range []string{"2.4.5 x", "2.4.5/x", "2.4.5;x", strings.Repeat("1", 65)} {
		if ValidClientVersion(release) {
			t.Errorf("%q accepted", release)
		}
	}
}
