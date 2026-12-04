package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// TC-833: the read-proof screen composes with the repository settings'
// review view. The secrets screen reads the full job, so a file the
// settings exclude can be in its withheld set; the review never meant to
// send that file, so no record says files_not_secret_scanned_withheld for
// it, whether the scan read it or not, and it is in no request. A file the
// settings leave in and the scan did not read still gets that limitation
// (TC-830).
func TestSettingsExcludedFilesKeepTheirReason(t *testing.T) {
	for _, mode := range []string{"proven", "proven-all"} {
		t.Run(mode, func(t *testing.T) {
			j, value := plantedJob(t)
			s, reason := reposettings.Parse([]byte("version: \"1\"\nexclude:\n  - gateway.go\n"), reposettings.Catalog{govet.AnalyzerID: ""})
			if reason != "" || len(s.Rejected) != 0 {
				t.Fatalf("settings refused: %s %+v", reason, s.Rejected)
			}
			a := reposettings.Build(reposettings.Resolve(s, j.Scope, j.Snapshot.Manifest), j.Scope)
			if !a.Active() || !a.Excludes("gateway.go") {
				t.Fatal("settings do not exclude gateway.go")
			}
			j.Scope, j.RepositorySettings = a.Effective, a
			script := validScript(t)
			script["interpret"] = func(int, opencode.Request) opencode.Reply {
				return asJSON(map[string]any{"hypotheses": []any{}, "limits": []any{}})
			}
			f := &scriptedCaller{script: script}
			runRole(t, j, screenStub{mode: mode}, f, "1.27.4")
			if len(f.requests) == 0 {
				t.Fatal("no requests")
			}
			for _, q := range f.requests {
				if strings.Contains(string(q.Input), value) || strings.Contains(string(q.Input), "gateway.go") {
					t.Fatal("a request carries the excluded file")
				}
			}
			records, err := filepath.Glob(filepath.Join(j.Scratch, "review.*.json"))
			if err != nil || len(records) == 0 {
				t.Fatalf("no records: %v", err)
			}
			for _, p := range records {
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(b), limNotSecretScanned) || strings.Contains(string(b), limNotSecretScreened) {
					t.Fatalf("%s: a settings-excluded file is reported as withheld by the secrets screen", filepath.Base(p))
				}
			}
		})
	}
}
