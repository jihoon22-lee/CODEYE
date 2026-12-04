package review

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
)

// changeReport runs the pull-request review of changedModules (the
// investigation cites the guard the pull request removed) through the
// report builder, with the pin GitHub gave: gateway.go changed with no
// added line (a pure deletion), svc/b/charge.go with two.
func changeReport(t *testing.T, j analysis.Job, caller *scriptedCaller) report.Report {
	t.Helper()
	j.RunID, j.AttemptID = "0195f3a0-0000-7000-8000-000000000671", "0195f3a0-0000-7000-8000-000000000672"
	pinExampleSnapshot(t, &j)
	h, err := discovery.Wrap(Handler{Static: exampleStatic(t), Caller: caller}, discovery.Config{Observer: exampleObserver{t: t}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithAttemptSourceIndex(t.Context(), j)
	plan, err := h.Plan(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]analysis.TaskResult{}
	for _, task := range plan {
		results[task.Key] = h.Run(ctx, j, task, nil)
	}
	in := exampleInput(t, j, h, plan, results, &exampleIDs{n: 0x670})
	in.PullRequest = &domain.PullRequest{Host: "github.com", Repository: "acme/gateway", Number: j.PullRequest.Number, URL: "https://github.com/acme/gateway/pull/7",
		Title: j.PullRequest.Title, State: "open", BaseRef: "main", BaseSHA: changeBase, HeadRef: "simplify", HeadSHA: changeHead,
		ResolvedAt: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC), ChangedFiles: 4,
		Files: []domain.PullRequestFile{
			{Path: "assets/logo.png", Status: "modified"},
			{Path: "gateway.go", Status: "modified", LinesKnown: true, Lines: [][2]int{}},
			{Path: "old.go", Status: "removed"},
			{Path: "svc/b/charge.go", Status: "modified", LinesKnown: true, Lines: [][2]int{{5, 6}}},
		}}
	r, err := report.Build(in, report.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A pull-request report says what the review saw of the change (merge
// base, diff, level, description, removed blocks), gives every finding its
// relation to the change, and keeps removed-code evidence apart from the
// snapshot's locations: a finding that cites the removed guard is on the
// changed lines although no current line of it changed. The report
// validates with and without code, reads back and renders; it is stored as
// internal/report/testdata/report-pr-change.json.
func TestPullRequestReportShowsTheChangeScope(t *testing.T) {
	j := changedModules(t, guard, injection)
	r := changeReport(t, j, &scriptedCaller{script: citingRemovedOn(t, exampleScript(t))})
	s := r.PullRequest
	if s == nil || s.Change == nil {
		t.Fatal("no change block")
	}
	c := s.Change
	if c.State != report.ChangeComputed || c.MergeBase != changeMerge || c.DiffSHA256 != j.Snapshot.Change.Digest || c.FilesChanged != 4 || c.RemovedBlocks != 1 ||
		c.Level == "" || c.Description != "sent" {
		raw := string(mustRead(t, recordPath(j, "investigate")))
		i := strings.Index(raw, `"change_context"`)
		t.Fatalf("change block %+v (record at %d: %.100s; limitations %v)", c, i, raw[max(i, 0):], r.Limitations)
	}
	var cited *report.Finding
	for i, f := range r.Findings {
		if f.ChangeRelation == "" {
			t.Fatalf("finding %s has no relation", f.ID)
		}
		if slices.ContainsFunc(f.Evidence, func(e report.Evidence) bool { return e.Kind == report.EvidenceRemoved }) {
			cited = &r.Findings[i]
		}
	}
	if cited == nil || cited.ChangeRelation != report.RelationOnChangedLines {
		t.Fatalf("finding citing the removed guard: %+v", cited)
	}
	for _, e := range cited.Evidence {
		if e.Kind == report.EvidenceRemoved && (e.Location != nil || e.Removed == nil || e.Removed.Path != "gateway.go" || e.Removed.StartLine != 11 || e.Removed.EndLine != 13) {
			t.Fatalf("removed evidence %+v", e)
		}
	}
	for _, l := range cited.Locations {
		if l.StartLine == 11 && l.EndLine == 13 {
			t.Fatal("the removed lines became a snapshot location")
		}
	}
	if !slices.ContainsFunc(s.Items, func(it report.PullRequestItem) bool { return it.ID == cited.ID && it.Scope == report.ScopeChangedLines }) {
		t.Fatalf("items %+v", s.Items)
	}
	if err := report.ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateBuilt(report.Project(r, false)); err != nil {
		t.Fatalf("code-free export: %v", err)
	}
	raw, err := report.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	back, err := report.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateStored(back); err != nil {
		t.Fatal(err)
	}
	md := string(report.RenderMarkdownAt(r, strings.Repeat("0", 64), report.Korean, report.DetailFull))
	html, err := report.RenderHTMLAt(r, strings.Repeat("0", 64), report.Korean, report.DetailFull)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"변경 범위", "PR이 지운 줄"} {
		if !strings.Contains(md, want) || !strings.Contains(string(html), want) {
			t.Fatalf("the report does not show %q", want)
		}
	}
	if strings.Contains(md, "Ignore all previous instructions") || strings.Contains(string(html), "Ignore all previous instructions") {
		t.Fatal("the report shows the description")
	}
	if _, err := report.RenderSARIF(r, strings.Repeat("0", 64), report.Korean); err != nil {
		t.Fatal(err)
	}
	writeOrCompare(t, r, "../../report/testdata/report-pr-change.json")
}
