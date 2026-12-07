package record

import (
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
