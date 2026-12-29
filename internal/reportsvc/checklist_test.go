package reportsvc

import (
	"os"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

func TestRecordedStagesForReviewProgress(t *testing.T) {
	if recordedStages(report.Report{}) != nil || recordedStages(stagesReport(t)) != nil {
		t.Fatal("legacy publication")
	}
	raw, err := os.ReadFile("../../examples/report-assessment.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := report.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	r.Analysis.Stages[0].Recorded = false
	records := recordedStages(r)
	if records == nil {
		t.Fatal("missing projection")
	}
	for _, s := range r.Analysis.Stages {
		v, ok := records[s.ID]
		if s.Recorded != ok || ok && s.Status != v {
			t.Fatal(s.ID, s.Recorded, v)
		}
	}
}

func stagesReport(t *testing.T) report.Report {
	t.Helper()
	raw, err := os.ReadFile("../../examples/report-stages.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := report.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func stageOf(r report.Report, id domain.Stage) *report.AnalysisStage {
	return &r.Analysis.Stages[slices.IndexFunc(r.Analysis.Stages, func(s report.AnalysisStage) bool { return s.ID == string(id) })]
}

// TC-1735: the report of a whole analysis leaves its checklist with the
// items it took out, the recipes and the build commands that failed for good.
// A pull request, a narrowed scope, the earlier form of analysis and a
// checklist stage that did not get to a list leave nothing.
func TestWhatAReportLeavesForTheChecklist(t *testing.T) {
	r := stagesReport(t)
	pub := postgres.Publication{Profile: domain.ProfileStages, ScopeKind: "full"}
	list := stageOf(r, domain.StageChecklist)
	list.Status, list.Records = report.StageDone, map[string][]map[string]any{"removed": {{"id": "export-xml", "reason": "코드가 없어졌다"}}}
	one, zero, no, yes := 1, 0, false, true
	r.Analysis.Commands = []report.AnalysisCommand{
		{ID: "C1", Stage: "build", State: "exited", Command: "npm install", ExitCode: &one, Purpose: "받는다"},
		{ID: "C2", Stage: "build", State: "exited", Command: "npm run build", ExitCode: &one},
		{ID: "C3", Stage: "build", State: "exited", Command: "npm run build", ExitCode: &zero},
		{ID: "C4", Stage: "build", State: "stopped", Command: "npm start", Ready: &no},
		{ID: "C5", Stage: "build", State: "stopped", Command: "node server.js", Ready: &yes},
		{ID: "C6", Stage: "build", State: "exited", Command: "node check.js", ExitCode: &zero},
		{ID: "C7", Stage: "test", State: "exited", Command: "npm test", ExitCode: &one},
	}
	stageOf(r, domain.StageBuild).Records = map[string][]map[string]any{"steps": {{"command_id": "C1", "result": "fail", "note": "잠금 파일이 낡았다"}, {"command_id": "C6", "result": "fail", "note": "표가 없다"}}}
	got := checklistOf(pub, r)
	if got == nil || !got.Complete || len(got.Items) != len(r.Analysis.Checklist) || got.Removed["export-xml"] != "코드가 없어졌다" || len(got.Recipes) != len(r.Analysis.Recipes) {
		t.Fatalf("%+v", got)
	}
	for i, x := range got.Items {
		c := r.Analysis.Checklist[i]
		if p := x.Location; x.ID != c.ID || x.Kind != c.Kind || x.Name != c.Name || x.HowToCheck != c.HowToCheck || p[:len(c.Location.Path)] != c.Location.Path {
			t.Errorf("%+v of %+v", x, c)
		}
	}
	var failed []string
	for _, f := range got.Failed {
		failed = append(failed, f.Command+": "+f.Note)
	}
	if !slices.Equal(failed, []string{"npm install: 잠금 파일이 낡았다", "npm start: ", "node check.js: 표가 없다"}) {
		t.Errorf("failed %q", failed)
	}
	if want := stageOf(r, domain.StageEnvironment).Records["components"]; len(want) == 0 || len(got.Components) != len(want) {
		t.Errorf("components %v of %v", got.Components, want)
	}

	list.Status = report.StagePartial
	stageOf(r, domain.StageEnvironment).Status = report.StagePartial
	if got := checklistOf(pub, r); got == nil || got.Complete || got.Components != nil {
		t.Errorf("a list with a part missing: %+v", got)
	}
	for name, change := range map[string]func(*postgres.Publication, *report.Report){
		"a pull request":       func(p *postgres.Publication, _ *report.Report) { p.PullRequest = &domain.PullRequest{} },
		"some folders":         func(p *postgres.Publication, _ *report.Report) { p.ScopeKind = "paths" },
		"the earlier analysis": func(p *postgres.Publication, _ *report.Report) { p.Profile = domain.ProfileDeepReview },
		"no list": func(_ *postgres.Publication, r *report.Report) {
			stageOf(*r, domain.StageChecklist).Status = report.StageNotDone
		},
		"no analysis": func(_ *postgres.Publication, r *report.Report) { r.Analysis = nil },
	} {
		p, r := pub, stagesReport(t)
		change(&p, &r)
		if got := checklistOf(p, r); got != nil {
			t.Errorf("%s leaves %+v", name, got)
		}
	}
}
