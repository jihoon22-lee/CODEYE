package review

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// settingsReportRun runs the report example's composition (discovery, the
// synthetic analyzers, the review roles with the scripted model) on the
// modules fixture with a settings file as the worker applies it, and builds
// the report from what it recorded. yaml "" runs without a settings file.
func settingsReportRun(t *testing.T, yaml string, pr bool) (report.Report, reposettings.Record) {
	t.Helper()
	j := modulesJob(t, func(root string) {
		if yaml != "" {
			writeFile(t, root, reposettings.FileName, yaml)
		}
	})
	j.RunID, j.AttemptID = "0195f3a0-0000-7000-8000-000000000501", "0195f3a0-0000-7000-8000-000000000502"
	pinExampleSnapshot(t, &j)
	requested := j.Scope
	catalog := reposettings.Catalog{}
	for _, d := range exampleStatic(t).Descriptors() {
		catalog[d.ID] = d.Purpose
	}
	in := reposettings.Input{Snapshot: j.Snapshot, Requested: requested, Catalog: catalog}
	if pr {
		base := strings.Repeat("b", 40)
		j.PullRequest = &domain.PullRequestJob{Number: 3, BaseSHA: base, HeadSHA: strings.Repeat("c", 40), Changed: []string{"gateway.go"}}
		// The base commit's file is the head's (a pull request that does not
		// change it); the acquisition left it beside the snapshot.
		raw, err := os.ReadFile(j.Snapshot.SnapshotDir + "/" + reposettings.FileName)
		if err != nil {
			t.Fatal(err)
		}
		j.Snapshot.BaseSettings = &source.BaseSettings{SchemaVersion: source.BaseSettingsVersion, BaseSHA: base, State: source.BaseSettingsFound,
			Size: int64(len(raw)), SHA256: domain.Digest(raw), Content: raw}
		in.Snapshot, in.PullRequest, in.BaseSHA = j.Snapshot, true, base
	}
	rec, applied := reposettings.Make(in)
	if err := rec.Validate(); err != nil {
		t.Fatalf("record %+v: %v", rec, err)
	}
	if applied != nil {
		j.Scope, j.RepositorySettings = applied.Effective, applied
	}
	h, err := discovery.Wrap(Handler{Static: exampleStatic(t), Caller: &scriptedCaller{script: exampleScript(t)}}, discovery.Config{Observer: exampleObserver{t: t}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithAttemptSourceIndex(t.Context(), j.ReviewView())
	plan, err := h.Plan(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	if applied != nil {
		if rec.ExcludedModules, err = analysis.ExcludedModulesOf(ctx, h, j); err != nil || rec.Validate() != nil {
			t.Fatalf("excluded modules %+v: %v", rec.ExcludedModules, err)
		}
	}
	results := map[string]analysis.TaskResult{}
	for _, task := range plan {
		results[task.Key] = h.Run(ctx, j, task, nil)
	}
	reportIn := exampleInput(t, j, h, plan, results, &exampleIDs{n: 2})
	// The run facts are the requested scope; the record carries the rest.
	reportIn.Run.ScopeKind, reportIn.Run.ScopePaths = requested.Kind, requested.Paths
	if pr {
		reportIn.PullRequest = &domain.PullRequest{Host: "github.com", Repository: "acme/gateway", Number: 3, URL: "https://github.com/acme/gateway/pull/3",
			Title: "t", State: "open", BaseRef: "main", BaseSHA: j.PullRequest.BaseSHA, HeadRef: "topic", HeadSHA: j.PullRequest.HeadSHA,
			ResolvedAt: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC), ChangedFiles: 1,
			Files: []domain.PullRequestFile{{Path: "gateway.go", Status: "modified", LinesKnown: true, Lines: [][2]int{{10, 12}}}}}
	}
	var rm analysis.ResultManifest
	if err := json.Unmarshal(reportIn.Bodies[reportIn.ResultManifest.ID], &rm); err != nil {
		t.Fatal(err)
	}
	rm.RepositorySettings = &rec
	body, err := rm.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	for i := range reportIn.Artifacts {
		if reportIn.Artifacts[i].ID == reportIn.ResultManifest.ID {
			reportIn.Artifacts[i].SHA256, reportIn.Artifacts[i].SizeBytes = domain.Digest(body), int64(len(body))
			*reportIn.ResultManifest = reportIn.Artifacts[i]
		}
	}
	reportIn.Bodies[reportIn.ResultManifest.ID] = body
	r, err := report.Build(reportIn, report.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	return r, rec
}

// TC-778: records the worker made under active settings (an include, an
// exclusion of a module and a document, a disabled rule) are all accepted
// by the report builder — review, scope and discovery records, the shipped
// focus and lineage — and the report counts what the settings took out:
// the excluded module's diagnostics are gone except the secret detection,
// no finding cites an excluded file, and the excluded document is not
// reported as read. A pull-request run that reads the same file at its
// base is accepted the same way.
func TestReportFromRecordsUnderRepositorySettings(t *testing.T) {
	const yaml = "version: \"1\"\ninclude:\n  - gateway.go\n  - svc\n  - README.md\n  - AGENTS.md\n  - go.mod\n  - docs\nexclude:\n  - docs/\n  - svc/b/charge.go\ndisable_rules:\n  any.lizard:\n    - cyclomatic_complexity\n  any.gitleaks:\n    - generic-api-key\nnotify: everyone\n"
	for _, pr := range []bool{false, true} {
		r, rec := settingsReportRun(t, yaml, pr)
		for _, l := range r.Limitations {
			if strings.HasPrefix(l, report.LimReviewLineage) || strings.HasPrefix(l, "artifact_rejected") || strings.HasPrefix(l, "result_manifest") ||
				strings.HasPrefix(l, "analysis_artifact_") || strings.HasPrefix(l, "unrecognized_artifact") {
				t.Fatalf("pr=%v: limitation %s in %v", pr, l, r.Limitations)
			}
		}
		tasks := append(append([]report.AIReviewTask{}, r.Coverage.AIReview.RequiredTasks...), r.Coverage.AIReview.OptionalTasks...)
		if len(tasks) == 0 {
			t.Fatalf("pr=%v: no review task", pr)
		}
		for _, x := range tasks {
			if x.Result == "result_rejected" || x.Result == "result_missing" {
				t.Fatalf("pr=%v: review task %+v", pr, x)
			}
		}
		s := r.RepositorySettings
		if s == nil || s.State != reposettings.StateApplied || s.ExcludedFiles != rec.ExcludedFiles || s.ExcludedFiles == 0 || s.Include == nil {
			t.Fatalf("pr=%v: section %+v", pr, s)
		}
		// TC-1777: the module without a planned analyzer is told.
		if !slices.Equal(s.ExcludedModules, []reposettings.ExcludedModule{{Ecosystem: "go", Path: "svc/b"}}) {
			t.Fatalf("pr=%v: excluded modules %+v", pr, s.ExcludedModules)
		}
		if pr != (s.Source == reposettings.SourceBase) || pr && s.PullRequestChange != reposettings.ChangeUnchanged {
			t.Fatalf("pr=%v: source %s change %s", pr, s.Source, s.PullRequestChange)
		}
		excluded := func(p string) bool {
			return p == "svc/b/charge.go" || strings.HasPrefix(p, "docs/")
		}
		for _, o := range r.Observations {
			if o.Location != nil && excluded(o.Location.Path) && !strings.HasPrefix(o.TaskKey, "gitleaks") {
				t.Fatalf("pr=%v: observation %s on %s kept", pr, o.ID, o.Location.Path)
			}
			if o.RuleID == "cyclomatic_complexity" {
				t.Fatalf("pr=%v: disabled rule kept", pr)
			}
		}
		if s.SuppressedObservations == 0 {
			t.Fatalf("pr=%v: nothing suppressed: %+v", pr, s)
		}
		for _, f := range r.Findings {
			for _, l := range f.Locations {
				// The secret detection keeps its finding (screening is not narrowed).
				if excluded(l.Path) && !strings.HasPrefix(f.Title, "any.gitleaks ") {
					t.Fatalf("pr=%v: finding %s cites %s", pr, f.ID, l.Path)
				}
			}
		}
		marked := 0
		for _, it := range r.Documents.Items {
			if excluded(it.Path) && it.Status == "selected" {
				t.Fatalf("pr=%v: excluded document %s reported as read", pr, it.Path)
			}
			if it.Path == "docs/design.md" && it.Status == "excluded" && it.Reason != nil && *it.Reason == reposettings.ViewExcluded {
				marked++
			}
		}
		if marked != 1 {
			t.Fatalf("pr=%v: excluded document not marked: %+v", pr, r.Documents.Items)
		}
		for _, include := range []bool{true, false} {
			b, err := report.Marshal(report.Project(r, include))
			if err != nil {
				t.Fatal(err)
			}
			back, err := report.Unmarshal(b)
			if err != nil || report.ValidateBuilt(back) != nil {
				t.Fatalf("pr=%v include_code=%v: %v", pr, include, err)
			}
		}
		if pr {
			// The web report and the schema check read this applied report.
			writeOrCompare(t, r, "../../report/testdata/report-repository-settings.json")
		}
	}
}
