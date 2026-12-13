package httpapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// TC-1351: a Git project registered without analysis choices stores the
// registration defaults (build scripts on) in its configuration, for an
// administrator and for another user alike; GET /setup still clamps the
// shown Git default to the service's offer (a user who is not an
// administrator, with others_build_scripts off, sees it off); a configuration
// that records no choices keeps reading build scripts off.
func TestGitRegistrationRunsBuildScriptsByDefault(t *testing.T) {
	e := newEnv(t)
	e.start(t.TempDir())
	ctx := context.Background()
	provider, _, err := e.store.EnsureProvider(ctx, "github.com")
	if err != nil {
		t.Fatal(err)
	}
	admin := e.login(e.newAdminAccount("owner"))
	other := e.newUser()
	for i, u := range []user{admin, other} {
		repo := []string{"https://github.com/acme/crate", "https://github.com/acme/other"}[i]
		p := e.do("POST", "/api/v1/projects", map[string]any{"source": map[string]any{"kind": "git", "provider_id": provider.ID, "repository_url": repo}}, u.o()).want(t, 201, "")
		if a := p.body["analysis"].(map[string]any); a["run_build_scripts"] != true || a["send_source_to_model"] != true || a["fetch_dependencies"] != true {
			t.Fatalf("created %s", p.raw)
		}
		stored, err := e.store.GetProject(ctx, u.id, p.body["id"].(string))
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			Analysis json.RawMessage `json:"analysis"`
		}
		if err := json.Unmarshal(stored.Config, &cfg); err != nil || string(cfg.Analysis) != `{"run_build_scripts":true,"send_source_to_model":true}` {
			t.Fatalf("stored analysis %s (%v)", cfg.Analysis, err)
		}
		if got := domain.AnalysisChoicesOf(cfg.Analysis, domain.SourceGit); !got.RunBuildScripts {
			t.Fatalf("read back %+v", got)
		}
		v := e.do("GET", "/api/v1/projects/"+p.body["id"].(string), nil, u.o()).want(t, 200, "")
		if v.body["analysis"].(map[string]any)["run_build_scripts"] != true {
			t.Fatalf("project view %s", v.raw)
		}
	}
	// The offer clamps what the registration form shows.
	for _, c := range []struct {
		u    user
		want bool
	}{{admin, true}, {other, false}} {
		v := e.do("GET", "/api/v1/setup", nil, c.u.o()).want(t, 200, "")
		if g := v.body["analysis_defaults"].(map[string]any)["git"].(map[string]any); g["run_build_scripts"] != c.want {
			t.Fatalf("git default for admin=%v: %s", c.want, v.raw)
		}
	}
	// A configuration that records none keeps the earlier Git default.
	if domain.AnalysisChoicesOf(nil, domain.SourceGit).RunBuildScripts || !domain.AnalysisChoicesOf(nil, domain.SourceLocal).RunBuildScripts {
		t.Fatal("reading default of a configuration without choices changed")
	}
}
