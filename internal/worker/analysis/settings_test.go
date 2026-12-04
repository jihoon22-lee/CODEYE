package analysis

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
)

// TC-772: the repository settings leave out a diagnostic at an excluded
// path or of a turned-off rule, but never a secrets analyzer's observation,
// whatever its path or rule; the secrets job keeps the requested scope.
func TestSettingsNeverSuppressSecrets(t *testing.T) {
	set := reposettings.Settings{Exclude: []string{"config/"}, Include: []string{"config", "svc"},
		DisableRules: []reposettings.Rule{{Analyzer: "go.vet", Rule: "printf"}, {Analyzer: "any.gitleaks", Rule: "generic-api-key"}}}
	j := Job{Scope: domain.Scope{Kind: "full"}}
	j.RepositorySettings = reposettings.Build(set, j.Scope)
	j.Scope = j.RepositorySettings.Effective
	if !j.SettingsSuppressed("", "go.vet", "other", "config/app.env") || !j.SettingsSuppressed("", "go.vet", "printf", "svc/a.go") {
		t.Fatal("a diagnostic the settings exclude is kept")
	}
	if j.SettingsSuppressed("", "go.vet", "other", "svc/a.go") {
		t.Fatal("a diagnostic the settings do not touch is left out")
	}
	for _, path := range []string{"config/app.env", "svc/a.go", "other/b.go"} {
		if j.SettingsSuppressed(reposettings.PurposeSecrets, "any.gitleaks", "generic-api-key", path) {
			t.Fatalf("a secrets observation at %s is left out", path)
		}
	}
	if sec := j.WithoutRepositorySettings(); sec.Scope.Kind != "full" || sec.RepositorySettings != nil {
		t.Fatalf("the secrets job is narrowed: %+v", sec.Scope)
	}
}
