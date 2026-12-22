package reportsvc

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// checklistOf is what a published report leaves for the project's saved
// checklist and recipes (docs/EXECUTION.md#점검-목록과-실행-방법의-저장); nil
// when it leaves nothing: an analysis of a pull request or of some folders,
// and one whose checklist stage did not get to a list.
func checklistOf(pub postgres.Publication, r report.Report) *postgres.ChecklistResult {
	if pub.Profile != domain.ProfileStages || pub.ScopeKind != "full" || pub.PullRequest != nil || r.Analysis == nil {
		return nil
	}
	stage := func(id domain.Stage) report.AnalysisStage {
		i := slices.IndexFunc(r.Analysis.Stages, func(s report.AnalysisStage) bool { return s.ID == string(id) })
		if i < 0 {
			return report.AnalysisStage{}
		}
		return r.Analysis.Stages[i]
	}
	list := stage(domain.StageChecklist)
	if list.Status != report.StageDone && list.Status != report.StagePartial {
		return nil
	}
	out := &postgres.ChecklistResult{Complete: list.Status == report.StageDone}
	out.Removed = map[string]string{}
	for _, e := range list.Records["removed"] {
		out.Removed[text(e, "id")] = text(e, "reason")
	}
	for _, c := range r.Analysis.Checklist {
		at := fmt.Sprintf("%s:%d", c.Location.Path, c.Location.StartLine)
		if c.Location.EndLine > c.Location.StartLine {
			at += fmt.Sprintf("-%d", c.Location.EndLine)
		}
		out.Items = append(out.Items, checklist.Item{ID: c.ID, Kind: c.Kind, Name: c.Name, HowToCheck: c.HowToCheck, Location: at})
	}
	for _, x := range r.Analysis.Recipes {
		out.Recipes = append(out.Recipes, checklist.Recipe{ComponentID: x.ComponentID, Install: x.Install, Build: x.Build, Test: x.Test, Start: x.Start, ReadyCheck: x.ReadyCheck, Stop: x.Stop,
			Settings: x.Settings, Services: x.Services})
	}
	out.Failed = failedCommands(r.Analysis.Commands, stage(domain.StageBuild).Records["steps"])
	if environment := stage(domain.StageEnvironment); environment.Status == report.StageDone {
		out.Components = []string{}
		for _, e := range environment.Records["components"] {
			out.Components = append(out.Components, text(e, "id"))
		}
	}
	return out
}

func text(e map[string]any, field string) string { s, _ := e[field].(string); return s }

// failedCommands are the build stage's commands that failed and did not work
// when they were run again, each with what the stage noted of it.
func failedCommands(all []report.AnalysisCommand, steps []map[string]any) []checklist.FailedCommand {
	note, result := map[string]string{}, map[string]string{}
	for _, e := range steps {
		id := text(e, "command_id")
		note[id], result[id] = text(e, "note"), text(e, "result")
	}
	var out []checklist.FailedCommand
	for _, c := range all {
		if c.Stage != string(domain.StageBuild) {
			continue
		}
		failed := c.State == "not_started" || c.State == "exited" && (c.Signal != "" || c.ExitCode != nil && *c.ExitCode != 0) || c.Ready != nil && !*c.Ready || result[c.ID] == "fail"
		out = slices.DeleteFunc(out, func(f checklist.FailedCommand) bool { return f.Command == c.Command })
		if failed {
			out = append(out, checklist.FailedCommand{Command: c.Command, ExitCode: c.ExitCode, Note: cmp.Or(note[c.ID], c.Purpose)})
		}
	}
	return out
}
