package review

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
)

// settingsRun runs the deep-review composition of the modules fixture as
// the worker does with repository settings: the analyzers get the job, the
// review its view (analysis.Job.ReviewView). It returns the model requests
// in call order.
func settingsRun(t *testing.T, yaml string) []string {
	t.Helper()
	j := modulesJob(t, nil)
	j.Snapshot.Digest, j.RunID, j.AttemptID = exampleSnapshot, exampleRun, exampleAttempt
	if yaml != "" {
		s, reason := reposettings.Parse([]byte(yaml), reposettings.Catalog{govet.AnalyzerID: ""})
		if reason != "" || len(s.Rejected) != 0 {
			t.Fatalf("settings refused: %s %+v", reason, s.Rejected)
		}
		s = reposettings.Resolve(s, j.Scope, j.Snapshot.Manifest)
		a := reposettings.Build(s, j.Scope)
		if !a.Active() {
			t.Fatal("settings not active")
		}
		j.Scope, j.RepositorySettings = a.Effective, a
	}
	f := &scriptedCaller{script: validScript(t)}
	h, ctx := Handler{Static: vetStub{obs: gatewayObservation}, Caller: f}, WithAttemptSourceIndex(t.Context(), j.ReviewView())
	plan, err := h.Plan(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range plan {
		h.Run(ctx, j, task, nil)
	}
	var out []string
	for _, q := range f.requests {
		out = append(out, string(q.Input))
	}
	return out
}

// TC-769: settings that leave every file and diagnostic in change no model
// request; an exclusion and a disabled rule keep the file and the
// diagnostic out of every request, while the analyzers ran unchanged.
func TestRepositorySettingsReviewView(t *testing.T) {
	base := settingsRun(t, "")
	if len(base) == 0 {
		t.Fatal("no requests")
	}
	joined := strings.Join(base, "\n")
	if !strings.Contains(joined, "svc/b/charge.go") || !strings.Contains(joined, "unusedresult") {
		t.Fatal("the baseline does not show the file and the diagnostic the settings remove")
	}
	same := settingsRun(t, "version: \"1\"\nexclude:\n  - nothing-here/\n")
	if len(same) != len(base) {
		t.Fatalf("%d requests, baseline %d", len(same), len(base))
	}
	for i := range base {
		if same[i] != base[i] {
			t.Fatalf("request %d changed by settings that match nothing", i)
		}
	}
	narrowed := settingsRun(t, "version: \"1\"\nexclude:\n  - svc/b/\ndisable_rules:\n  "+govet.AnalyzerID+":\n    - unusedresult\n")
	for i, q := range narrowed {
		if strings.Contains(q, "svc/b/") || strings.Contains(q, "unusedresult") || strings.Contains(q, reposettings.ViewExcluded) {
			t.Fatalf("request %d still carries what the settings removed", i)
		}
	}
}
