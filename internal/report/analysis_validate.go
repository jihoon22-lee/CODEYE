package report

import (
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

var (
	stageStatuses   = []string{StageDone, StagePartial, StageNotDone, StageNotApplicable}
	problemVerdicts = []string{VerdictReproduced, VerdictByCode, VerdictWrong, VerdictFixed, VerdictUnconfirmed}
	problemOccurs   = []string{guide.OccursUsual, guide.OccursSometimes, guide.OccursRare, guide.OccursNone}
	checkedLevels   = []string{LevelWorks, LevelBroken, LevelUnchecked}
	undoneKinds     = []string{UndoneStage, UndoneBlocker, UndoneCheck}
	// verdictValidation is the validation of a problem by its verdict.
	verdictValidation = map[string]string{VerdictReproduced: ValidationReproduced, VerdictByCode: ValidationSupported, VerdictWrong: ValidationRefuted, VerdictFixed: ValidationRefuted,
		VerdictUnconfirmed: ValidationInconclusive, "": ValidationUnreviewed}
)

// validateAnalysis checks the analysis of a stages run against the findings,
// artifacts and lists of the same revision: it is there exactly when the
// builder writes one, every reference resolves, every problem stands in one
// place, and every number counts its list. At build time the stages are also
// the thirteen of this release.
func validateAnalysis(r Report, x *rules) error {
	a := r.Analysis
	if (a != nil) != r.staged() {
		return invalidf("analysis in a report of profile %s and builder %s", r.Inputs.Profile, r.Builder.Version)
	}
	findings := make(map[string]Finding, len(r.Findings))
	for _, f := range r.Findings {
		if f.Problem != nil && a == nil {
			return invalidf("finding %s is a problem of no analysis", f.ID)
		}
		findings[f.ID] = f
	}
	for _, o := range r.Observations {
		if o.Judgement != nil && a == nil {
			return invalidf("observation %s is judged by no analysis", o.ID)
		}
	}
	if a == nil {
		return nil
	}
	stages := map[string]AnalysisStage{}
	for i, s := range a.Stages {
		if _, twice := stages[s.ID]; twice || s.ID == "" || s.Title == "" || s.Order != i+1 || s.TaskKey != stagedoc.TaskPrefix+s.ID || !slices.Contains(stageStatuses, s.Status) ||
			(s.Status != StageDone && s.Reason == "") || !codePattern.MatchString(s.DecidedBy) || (!s.Recorded && (s.Status != StageNotDone || len(s.Records) > 0)) {
			return invalidf("analysis stage %q is invalid", s.ID)
		}
		stages[s.ID] = s
	}
	building := x.built()
	if building && !slices.EqualFunc(a.Stages, domain.TaskStages, func(s AnalysisStage, id domain.Stage) bool { return s.ID == string(id) }) {
		return invalidf("the analysis does not have the stages in their order")
	}
	artifacts := map[string]string{}
	for _, f := range r.Artifacts {
		artifacts[f.ID] = deref(f.TaskKey)
	}
	// Keep command membership separate from having an observed result.
	commands := make(map[string]bool, len(a.Commands))
	for _, c := range a.Commands {
		stage, ok := stages[c.Stage]
		if _, duplicate := commands[c.ID]; duplicate || !commandID.MatchString(c.ID) || !ok || c.Command == "" {
			return invalidf("analysis command %q is invalid", c.ID)
		}
		for _, f := range []*AnalysisSavedFile{c.Output, c.Screen} {
			if f != nil && ((f.ArtifactID == "") == (f.NotSaved == "") || f.ArtifactID != "" && artifacts[f.ArtifactID] != stage.TaskKey) {
				return invalidf("the file of analysis command %s is no artifact of its stage", c.ID)
			}
		}
		commands[c.ID] = (building || a.Assessment != nil) && commandObserved(c.Kind, c.State, c.ExitCode, c.Signal, c.Ready != nil && *c.Ready)
	}
	known := func(ids []string) bool {
		return !slices.ContainsFunc(ids, func(id string) bool {
			_, ok := commands[id]
			return !ok
		})
	}
	placed := map[string]bool{}
	seldom := builderAtLeast(r.Builder.Version, SeldomFoldedSince)
	for _, item := range ProblemItems {
		p := a.Results.Of(item)
		if p.Count != len(p.FindingIDs) || p.FindingIDs == nil || p.WrongFindingIDs == nil || p.Folded < 0 || p.Folded > p.Count || p.Folded > 0 && !seldom {
			return invalidf("analysis result %s does not count its problems", item)
		}
		open, unconfirmed := p.FindingIDs[:p.Count-p.Folded], 0
		stands := func(f Finding) bool { return !refutedVerdict(f.Problem.Verdict) && !hiddenDisposition[f.Disposition] }
		for _, list := range []struct {
			ids  []string
			fits func(Finding) bool
		}{
			{open, func(f Finding) bool {
				unconfirmed += count(unconfirmedProblem(f))
				return stands(f)
			}},
			{p.FindingIDs[len(open):], func(f Finding) bool { return f.Problem.Occurs != "" && stands(f) }},
			{p.WrongFindingIDs, func(f Finding) bool { return f.Problem.Verdict == VerdictWrong }},
			{p.FixedFindingIDs, func(f Finding) bool { return f.Problem.Verdict == VerdictFixed }},
			{p.HiddenFindingIDs, func(f Finding) bool {
				return !refutedVerdict(f.Problem.Verdict) && hiddenDisposition[f.Disposition]
			}},
			{p.OutsideFindingIDs, func(f Finding) bool { return r.PullRequest != nil && len(f.Locations) > 0 && stands(f) }},
		} {
			for _, id := range list.ids {
				if f, ok := findings[id]; !ok || placed[id] || f.Problem == nil || f.Problem.ResultItem != item || !list.fits(f) {
					return invalidf("analysis result %s lists finding %s that does not stand there", item, id)
				}
				placed[id] = true
			}
		}
		if unconfirmed != p.Unconfirmed || seldom && slices.ContainsFunc(open[:len(open)-unconfirmed], func(id string) bool { return unconfirmedProblem(findings[id]) }) {
			return invalidf("analysis result %s does not count its unconfirmed problems", item)
		}
		if err := validLookedAt(stages, p.LookedAt); err != nil {
			return err
		}
	}
	for _, f := range r.Findings {
		x := f.Problem
		if x == nil {
			continue
		}
		if _, ok := stages[x.Stage]; !ok || !placed[f.ID] || f.ID != "problem_"+x.ID || verdictValidation[x.Verdict] != f.Validation ||
			x.Verdict != "" && !slices.Contains(problemVerdicts, x.Verdict) || (x.RecordedItem != "") && (x.ResultItem != ItemImprovement || a.Results.Of(x.RecordedItem) == nil) ||
			(x.Verdict == "") != (!seldom && x.ResultItem == ItemImprovement && x.RecordedItem == "") ||
			x.Occurs != "" && (!seldom || !slices.Contains(problemOccurs, x.Occurs)) || !known(x.Commands) {
			return invalidf("finding %s differs from the problem it stands for", f.ID)
		}
		if x.Earlier != nil && a.Earlier == nil || !validEarlier(x, r.RunID) {
			return invalidf("finding %s does not say where its problem comes from", f.ID)
		}
		needsProof := building && x.Verdict == VerdictReproduced && !shownEarlier(f)
		for _, e := range f.Evidence {
			if e.CommandID != "" && (e.Kind != "execution" || !slices.Contains(x.Commands, e.CommandID)) {
				return invalidf("finding %s cites command %s that its problem does not", f.ID, e.CommandID)
			}
			if needsProof && commands[e.CommandID] {
				needsProof = false
			}
		}
		if needsProof {
			return invalidf("reproduced problem %s has no observed command result", f.ID)
		}
	}
	if e := a.Earlier; e != nil {
		want := a.countEarlier(findings)
		want.RunID, want.FinishedAt = e.RunID, e.FinishedAt
		if !seldom || e.RunID == "" || e.RunID == r.RunID || !validInstant(e.FinishedAt) || *e != want {
			return invalidf("the analysis does not count the problems of the one before it")
		}
	}
	linked := func(ids []string) bool {
		return ids != nil && !slices.ContainsFunc(ids, func(id string) bool { return findings[id].Problem == nil })
	}
	chosen := map[string]int{}
	for i, p := range a.Priorities {
		f := findings[p.FindingID]
		if f.Problem == nil || p.Reason == "" {
			return invalidf("analysis priority %s is no problem", p.FindingID)
		}
		if r.SharedPriorities() && (chosen[p.FindingID] != 0 || !slices.Contains(a.Results.Of(f.Problem.ResultItem).FindingIDs, p.FindingID)) {
			return invalidf("analysis priority %s is repeated or outside the list", p.FindingID)
		}
		chosen[p.FindingID] = i + 1
	}
	if r.SharedPriorities() && r.Overview != nil && r.Overview.Opening != nil {
		last := 0
		for _, id := range r.Summary.Priorities {
			if chosen[id] <= last {
				return invalidf("summary priorities differ from the order of analysis priorities")
			}
			last = chosen[id]
		}
		var problems []string
		for _, id := range r.Overview.Opening.Actions {
			if findings[id].Problem != nil {
				problems = append(problems, id)
			}
		}
		if !slices.Equal(problems, r.Summary.Priorities) {
			return invalidf("analysis priorities differ between the opening and the summary")
		}
	}
	levels := map[string]int{}
	items := map[string]bool{}
	for _, c := range a.Checklist {
		tried := [][]string{c.Test.Commands}
		for _, t := range c.App.Checks {
			tried = append(tried, t.Commands)
			if t.Screen != "" {
				tried = append(tried, []string{t.Screen})
			}
		}
		if c.ID == "" || items[c.ID] || !slices.Contains(checkedLevels, c.Level) || !linked(c.FindingIDs) || slices.ContainsFunc(tried, func(ids []string) bool { return !known(ids) }) {
			return invalidf("analysis checklist item %q is invalid", c.ID)
		}
		items[c.ID] = true
		levels[c.Level]++
	}
	promises := map[string]bool{}
	for _, p := range a.Promises {
		if p.ID == "" || promises[p.ID] || p.Result == "" || !linked(p.FindingIDs) || !known(p.Commands) {
			return invalidf("analysis promise %q is invalid", p.ID)
		}
		promises[p.ID] = true
	}
	for _, x := range a.Recipes {
		if x.ComponentID == "" || !known(x.Commands) {
			return invalidf("analysis recipe of %q is invalid", x.ComponentID)
		}
	}
	if m := a.Results.Implementation; m.Count != len(a.Checklist) || m.Works != levels[LevelWorks] || m.Broken != levels[LevelBroken] || m.Unchecked != levels[LevelUnchecked] {
		return invalidf("the implementation level does not count the checklist")
	} else if err := validLookedAt(stages, m.LookedAt); err != nil {
		return err
	}
	if c := a.Results.DocGap.Promises; c == nil || c.Met+c.Partial+c.Different+c.Missing+c.NotTried != len(a.Promises) || c.OutsideChange < 0 || c.OutsideChange > 0 && r.PullRequest == nil {
		return invalidf("the document result does not count the promises")
	}
	n := a.Results.NotDone
	if n.Count != len(n.Parts) || n.Parts == nil || n.NotApplicable == nil {
		return invalidf("the undone parts are not counted")
	}
	for _, p := range n.Parts {
		if _, ok := stages[p.Stage]; !ok || !slices.Contains(undoneKinds, p.Kind) {
			return invalidf("an undone part of stage %q is invalid", p.Stage)
		}
	}
	for _, id := range n.NotApplicable {
		if stages[id].Status != StageNotApplicable {
			return invalidf("stage %q is not one that does not apply", id)
		}
	}
	for _, o := range r.Observations {
		if j := o.Judgement; j != nil && (j.Verdict != JudgedFix && j.Verdict != JudgedSkip || j.Reason == "" || o.Metric != nil || o.Suppressed || j.FindingID != "" && findings[j.FindingID].Problem == nil) {
			return invalidf("the judgement of observation %s is invalid", o.ID)
		}
	}
	return validateAssessment(r, findings, commands)
}

func validLookedAt(stages map[string]AnalysisStage, l []AnalysisLookedAt) error {
	for _, x := range l {
		if _, ok := stages[x.Stage]; !ok || x.Unit == "" || x.Done < 0 || x.Total < x.Done {
			return invalidf("what stage %q looked at is not counted", x.Stage)
		}
	}
	return nil
}

// omitted is the code-free form of a text a stage wrote; "" stays "".
func omitted(s string) string {
	if s == "" {
		return ""
	}
	return safeText(s)
}

// projectProblem is a problem of the code-free export: its texts are the
// model's.
func projectProblem(x FindingProblem) *FindingProblem {
	x.VerdictReason, x.BrokenPromise, x.UserHarm = omitted(x.VerdictReason), omitted(x.BrokenPromise), omitted(x.UserHarm)
	x.Commands = append([]string{}, x.Commands...)
	if x.Earlier != nil {
		e := *x.Earlier
		e.Commands, e.Gone = append([]string{}, e.Commands...), slices.Clone(e.Gone)
		x.Earlier = &e
	}
	return &x
}

// projectAnalysis is the analysis of the code-free export: statuses, counts,
// ids and paths stay, every text a stage or the model wrote is left out, and
// so are the stages' records.
func projectAnalysis(a *Analysis) *Analysis {
	if a == nil {
		return nil
	}
	out := *a
	out.Overview = omitted(a.Overview)
	out.Assessment = redactAssessment(a.Assessment)
	out.Stages = slices.Clone(a.Stages)
	for i := range out.Stages {
		s := &out.Stages[i]
		s.Reason, s.Unblock, s.Records = omitted(s.Reason), omitted(s.Unblock), nil
	}
	for _, item := range ProblemItems {
		p := out.Results.Of(item)
		p.Text = omitted(p.Text)
	}
	out.Results.Implementation.Text, out.Results.NotDone.Text = omitted(out.Results.Implementation.Text), omitted(out.Results.NotDone.Text)
	out.Results.NotDone.Parts = slices.Clone(a.Results.NotDone.Parts)
	for i := range out.Results.NotDone.Parts {
		p := &out.Results.NotDone.Parts[i]
		p.Title, p.Reason, p.Unblock = omitted(p.Title), omitted(p.Reason), omitted(p.Unblock)
	}
	out.Priorities = slices.Clone(a.Priorities)
	for i := range out.Priorities {
		out.Priorities[i].Reason = omitted(out.Priorities[i].Reason)
	}
	out.Checklist = slices.Clone(a.Checklist)
	for i := range out.Checklist {
		c := &out.Checklist[i]
		c.Name, c.HowToCheck, c.Test.Note = omitted(c.Name), omitted(c.HowToCheck), omitted(c.Test.Note)
		c.CodeReview.Errors.Note, c.CodeReview.Security.Note = omitted(c.CodeReview.Errors.Note), omitted(c.CodeReview.Security.Note)
		c.App.Checks = slices.Clone(c.App.Checks)
		for j := range c.App.Checks {
			t := &c.App.Checks[j]
			t.Action, t.Expected, t.Actual, t.Note = omitted(t.Action), omitted(t.Expected), omitted(t.Actual), omitted(t.Note)
		}
	}
	out.Promises = slices.Clone(a.Promises)
	for i := range out.Promises {
		p := &out.Promises[i]
		p.Text, p.Searched, p.Note = omitted(p.Text), omitted(p.Searched), omitted(p.Note)
	}
	out.Recipes = slices.Clone(a.Recipes)
	for i := range out.Recipes {
		x := &out.Recipes[i]
		x.Install, x.Build, x.Test, x.Start, x.ReadyCheck, x.Stop = omitted(x.Install), omitted(x.Build), omitted(x.Test), omitted(x.Start), omitted(x.ReadyCheck), omitted(x.Stop)
		x.Settings, x.Services = safeTexts(x.Settings), safeTexts(x.Services)
	}
	out.Commands = slices.Clone(a.Commands)
	for i := range out.Commands {
		c := &out.Commands[i]
		c.Purpose, c.Command = omitted(c.Purpose), omitted(c.Command)
		if c.Screen != nil {
			f := *c.Screen
			f.Name = omitted(f.Name)
			c.Screen = &f
		}
	}
	return &out
}
