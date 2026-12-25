package rustpack

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

func TestIndependentApplicationsAndWorkspaceMembership(t *testing.T) {
	const pkg = "[package]\nname='top'\nversion='1.0.0'\n"
	const app = "[package]\nname='child'\nversion='1.0.0'\n"
	const excluded = "[workspace]\nexclude=['apps']\n"
	for _, c := range []struct {
		label, top, child string
		separate          bool
	}{
		{"plain packages", pkg, app, true},
		{"plain path dependency", pkg + "[dependencies]\nchild={path='apps/child'}\n", app, true},
		{"empty workspace", pkg + "[workspace]\n", app, false},
		{"members by glob", pkg + "[workspace]\nmembers=[\n 'apps/*', # child\n]\n", app, false},
		{"own workspace", pkg + "[workspace]\n", app + "[workspace]\n", true},
		{"path dependency", pkg + "[workspace]\n[dependencies]\nchild={path='apps/child'}\n", app, false},
		{"literal exclusion", pkg + excluded, app, true},
		{"exclude exact", pkg + "[workspace]\nexclude=[\"./apps/child/\"]\n", app, true},
		{"no glob expansion in exclusions", pkg + "[workspace]\nexclude=['apps/*']\n", app, false},
		{"explicit member", pkg + excluded + "members=['apps/child']\n", app, false},
		{"excluded wildcard member", pkg + excluded + "members=['apps/*']\n", app, true},
		{"explicit parent", pkg + excluded, app + "workspace='../..'\n", false},
		{"unreadable parent", "not a manifest", app, false},
		{"unreadable child", pkg, "[package", false},
		{"text in strings", pkg + "description='''\n[workspace]\n'''\n", app, true},
	} {
		t.Run(c.label, func(t *testing.T) {
			files := map[string]string{"Cargo.toml": c.top, "src/main.rs": "", "apps/child/Cargo.toml": c.child, "apps/child/src/lib.rs": "", "vendor/n/Cargo.toml": app, "vendor/n/src/main.rs": ""}
			fx := planFixture(t, files, domain.Scope{Kind: "full"})
			for _, k := range []Kind{KindCheck, KindDoc, KindClippy} {
				want := []string{k.descriptor().Name + "@."}
				if c.separate {
					want = append(want, k.descriptor().Name+".m01@apps/child")
				}
				if got := keysOf(t, k, fx); !slices.Equal(got, want) {
					t.Fatalf("got %v, want %v", got, want)
				}
			}
			check, err := CheckPlan(t.Context(), fx.Job)
			if err != nil {
				t.Fatal(err)
			}
			var n int
			for _, m := range check {
				n += *m.FilesInScope
			}
			modules, omitted, err := PlanModules(fx.Job)
			if err != nil || len(omitted) != 0 || n != 2 || len(modules) != len(check) || modules[0].Library == c.separate ||
				c.separate && (!modules[1].Library || modules[1].Suffix != ".m01") {
				t.Fatalf("%+v, n=%d, %v", modules, n, err)
			}
			fx.Job.Scope = domain.Scope{Kind: "paths", Paths: []string{"apps/child"}}
			only, err := CheckPlan(t.Context(), fx.Job)
			if err != nil || len(only) != 1 || *only[0].FilesInScope != 1 || (only[0].Module == "apps/child") != c.separate {
				t.Fatalf("%v %v", only, err)
			}
			// Editing the application's work copy cannot change a later plan.
			if err := os.WriteFile(filepath.Join(fx.Job.Snapshot.WorkspaceDir, "Cargo.toml"), []byte(pkg+excluded), 0600); err != nil {
				t.Fatal(err)
			}
			if got, err := CheckPlan(t.Context(), fx.Job); err != nil || len(got) != 1 || got[0].Module != only[0].Module {
				t.Fatalf("changed plan %v %v", got, err)
			}
		})
	}
}

func TestNestedApplicationsOwnOnlyTheirRustSources(t *testing.T) {
	const pkg = "[package]\nname='x'\nversion='1.0.0'\n"
	files := map[string]string{
		"Cargo.toml":  pkg + "[workspace]\nexclude=['-apps']",
		"src/main.rs": "", "-apps/Cargo.toml": pkg, "-apps/src/main.rs": "",
		"-apps/child/Cargo.toml":     "[workspace]\nmembers=['pkg']\n",
		"-apps/child/pkg/Cargo.toml": pkg, "-apps/child/pkg/src/lib.rs": "",
		"-apps/child/.generated/app/Cargo.toml": pkg, "-apps/child/.generated/app/src/lib.rs": "",
		"other/Cargo.toml": "[package]\nname='sibling'\nversion='1.0.0'\n", "other/src/lib.rs": "",
	}
	fx := planFixture(t, files, domain.Scope{})
	plan, err := planModules(fx.Job, CheckName, "check")
	if err != nil || len(plan.Modules) != 3 {
		t.Fatalf("%v: %v", plan, err)
	}
	want := map[string][]string{".": {"other/src/lib.rs", "src/main.rs"}, "-apps": {"-apps/src/main.rs"}, "-apps/child": {"-apps/child/pkg/src/lib.rs"}}
	for _, m := range plan.Modules {
		if !slices.Equal(m.Files, want[m.Dir]) {
			t.Errorf("%s has files %v", m.Dir, m.Files)
		}
		delete(want, m.Dir)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
	// A manifest with a different digest cannot be trusted to split the work.
	for i := range fx.Job.Snapshot.Manifest.Entries {
		e := &fx.Job.Snapshot.Manifest.Entries[i]
		if e.Path == "-apps/Cargo.toml" {
			e.SHA256 = strings.Repeat("0", 64)
		}
	}
	for _, key := range keysOf(t, KindCheck, fx) {
		if strings.HasSuffix(key, "@-apps") {
			t.Fatal(key)
		}
	}
}
