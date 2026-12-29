package report

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// The first part of a stages run's exports (docs/REPORT.md#분석-결과): the
// result in the six items, the checklist, the thirteen stages and how the
// project was run. It is drawn from Report.Analysis; a problem's own text and
// evidence stay with its finding, which the lists link to.

// Sections of the analysis in the exports.
const (
	SectionAnalysis  = "analysis"
	SectionResults   = "analysis-results"
	SectionChecklist = "analysis-checklist"
	SectionStages    = "analysis-stages"
	SectionRecipes   = "analysis-recipes"
)

// Anchors of the items of the result, and of the findings that stand for a
// problem (their ids).
const (
	resultAnchor  = "result-"
	problemAnchor = "problem_"
)

// checkedLists are the records a reader of the summary sees too: what a stage
// tried and how it went.
var checkedLists = []string{"suites", "comparisons", "measurements", "concurrent_checks", "restart_checks"}

// analysisSections are the sections before the overview; none for a report
// without an analysis.
func (v secView) analysisSections() []secBlock {
	if v.R.Analysis == nil {
		return nil
	}
	p := analysisPage{v: v, l: v.L, a: v.R.Analysis, findings: v.findings, commands: map[string]AnalysisCommand{}, items: map[string]string{}, promises: map[string]string{}, stages: map[string]string{}, statuses: map[string]string{}}
	for _, c := range p.a.Commands {
		p.commands[c.ID] = c
	}
	for _, c := range p.a.Checklist {
		p.items[c.ID] = cmp.Or(said(c.Name), c.ID)
	}
	for _, x := range p.a.Promises {
		p.promises[x.ID] = cmp.Or(said(x.Text), x.ID)
	}
	for _, s := range p.a.Stages {
		p.stages[s.ID], p.statuses[s.ID] = s.Title, s.Status
	}
	if v.brief {
		return p.readingSummary()
	}
	out := []secBlock{p.opening(), p.results(), p.checklist(), p.stageTable()}
	if p.a.Assessment != nil {
		out[0].Title = p.l.Label("assessment.summary")
		out[1].Title = p.l.Label("assessment.details")
		out[3].Title = p.l.Label("assessment.records")
	}
	if len(p.a.Recipes) > 0 {
		out = append(out, p.recipes())
	}
	return slices.DeleteFunc(out, func(b secBlock) bool { return len(b.Parts) == 0 })
}

type analysisPage struct {
	v        secView
	l        Locale
	a        *Analysis
	findings map[string]Finding
	commands map[string]AnalysisCommand
	// items, promises and stages are the names behind the ids.
	items, promises, stages, statuses map[string]string
}

func (p analysisPage) block(id string, parts ...secPart) secBlock {
	return secBlock{ID: id, Title: p.l.Label("section." + id), Parts: parts}
}

// said is a text of the stages, "" where a code-free export left it out: the
// ids, results and places say what is left.
func said(s string) string {
	if s == textOmitted {
		return ""
	}
	return s
}

func textCell(s string) secCell { return txt(cmp.Or(said(s), "-")) }

func (p analysisPage) opening() secBlock {
	l, r := p.l, p.a.Results
	lead := secPart{}
	if p.v.R.PullRequest != nil {
		lead.Paras = stagedPullRequestLead(p.v.R, l)
	}
	if said(p.a.Overview) != "" {
		lead.Paras = append(lead.Paras, p.a.Overview)
	}
	if p.a.Earlier != nil {
		lead.Paras = append(lead.Paras, p.earlierLead())
	}
	t := &secTable{NoteBelow: true, Head: []string{l.Label("analysis.col.item"), l.Label("analysis.field.result"), l.Label("analysis.col.looked_at")}}
	add := func(item, result string, looked []AnalysisLookedAt) {
		t.Rows = append(t.Rows, []secCell{{Text: lab(l, "analysis.item", item), Anchor: resultAnchor + item}, txt(result), textCell(p.lookedAt(looked))})
	}
	problems := func(item string) {
		x := r.Of(item)
		add(item, p.problemCount(*x), x.LookedAt)
	}
	problems(ItemError)
	problems(ItemVulnerability)
	add("implementation", p.levels(), r.Implementation.LookedAt)
	problems(ItemDocGap)
	problems(ItemImprovement)
	add("not_done", tf(l, "analysis.count", r.NotDone.Count), nil)
	parts := []secPart{lead, {Table: t}}
	if p.a.Assessment != nil {
		return p.assessment(lead, t)
	}
	if len(p.a.Priorities) > 0 {
		first := &secTable{NoteBelow: true, Head: []string{l.Label("col.finding"), l.Label("analysis.field.reason")}}
		if p.a.Earlier != nil {
			first.Head = slices.Insert(first.Head, 1, l.Label("analysis.earlier"))
		}
		for _, x := range p.a.Priorities {
			f := p.findings[x.FindingID]
			row := []secCell{{Text: f.Title, Anchor: x.FindingID}, textCell(x.Reason)}
			if p.a.Earlier != nil {
				row = slices.Insert(row, 1, earlierCell(l, f))
			}
			first.Rows = append(first.Rows, row)
		}
		parts = append(parts, secPart{Heading: l.Label("analysis.first"), Table: first})
	}
	return p.block(SectionAnalysis, parts...)
}

func (p analysisPage) problemCount(x AnalysisProblems) string {
	out := tf(p.l, "analysis.count", x.Count)
	if x.Folded > 0 && p.v.R.SharedPriorities() {
		out += " · " + tf(p.l, "analysis.listed", x.Count-x.Folded)
	}
	for _, part := range []struct {
		key string
		n   int
	}{{"unconfirmed", p.pendingCount(x)}, {"folded", x.Folded}, {"outside", len(x.OutsideFindingIDs)}, {"fixed", len(x.FixedFindingIDs)}} {
		if part.n > 0 {
			out += " · " + tf(p.l, "analysis."+part.key, part.n)
		}
	}
	return out
}

func (p analysisPage) level(key string) string {
	if p.v.R.hasReadingSummary() {
		return lab(p.l, "assessment.level", key)
	}
	return lab(p.l, "analysis.value", key)
}

func (p analysisPage) levels() string {
	x := p.a.Results.Implementation
	return fmt.Sprintf("%s %d · %s %d · %s %d", p.level(LevelWorks), x.Works, p.level(LevelBroken), x.Broken, p.level(LevelUnchecked), x.Unchecked)
}

// lookedAt says what each stage looked at of what there was.
func (p analysisPage) lookedAt(looked []AnalysisLookedAt) string {
	var out []string
	for _, x := range looked {
		if p.v.R.SharedPriorities() && x.Done == 0 {
			stage, unit, status := cmp.Or(p.stages[x.Stage], x.Stage), lab(p.l, "analysis.unit", x.Unit), p.statuses[x.Stage]
			switch {
			case x.Unit == lookedToolResults && x.Total == 0 && (status == StageDone || status == StageNotDone):
				// A missing model record does not erase an independent
				// count of results the platform could have handed over.
				note := tf(p.l, "analysis.looked.none", stage, unit)
				if status == StageNotDone {
					note += " · " + p.l.Label("analysis.looked.no_judgement")
				}
				out = append(out, note)
				continue
			case status == StageNotDone && x.Unit == lookedToolResults:
				out = append(out, tf(p.l, "analysis.looked.unread", stage, unit, x.Total, x.Total))
				continue
			case status == StageNotDone:
				out = append(out, tf(p.l, "analysis.looked.not_run", stage))
				continue
			case status == StageNotApplicable || x.Total == 0 && status == StageDone:
				out = append(out, tf(p.l, "analysis.looked.no_target", stage, unit))
				continue
			case x.Total == 0:
				out = append(out, tf(p.l, "analysis.looked.unknown", stage, unit))
				continue
			}
		}
		if x.Total == 0 {
			// Tools that found nothing are told apart from results nobody read.
			if x.Unit == lookedToolResults {
				out = append(out, tf(p.l, "analysis.looked.none", cmp.Or(p.stages[x.Stage], x.Stage), lab(p.l, "analysis.unit", x.Unit)))
			}
			continue
		}
		out = append(out, fmt.Sprintf("%s %s %d/%d", cmp.Or(p.stages[x.Stage], x.Stage), lab(p.l, "analysis.unit", x.Unit), x.Done, x.Total))
	}
	return strings.Join(out, " · ")
}

func (p analysisPage) results() secBlock {
	l, r := p.l, p.a.Results
	parts := make([]secPart, 0, 6)
	add := func(item, count, text string, more ...secPart) {
		part := secPart{Heading: lab(l, "analysis.item", item) + " · " + count, Anchor: resultAnchor + item, Parts: more}
		if said(text) != "" {
			part.Paras = []string{text}
		}
		parts = append(parts, part)
	}
	problems := func(item string, more ...secPart) {
		x := r.Of(item)
		open := len(x.FindingIDs) - x.Folded
		inside := []secPart{{Table: p.problemTable(x.FindingIDs[:open])}}
		for _, fold := range []struct {
			key   string
			ids   []string
			table func(analysisPage, []string) *secTable
		}{
			{"folded", x.FindingIDs[open:], analysisPage.problemTable},
			{"outside", x.OutsideFindingIDs, analysisPage.problemTable},
			{"fixed", x.FixedFindingIDs, analysisPage.fixedTable},
			{"wrong", x.WrongFindingIDs, analysisPage.problemTable},
			{"hidden", x.HiddenFindingIDs, analysisPage.problemTable},
		} {
			if len(fold.ids) > 0 {
				inside = append(inside, secPart{Fold: tf(l, "analysis."+fold.key, len(fold.ids)), Table: fold.table(p, fold.ids)})
			}
		}
		add(item, p.problemCount(*x), x.Text, append(inside, more...)...)
	}
	problems(ItemError)
	problems(ItemVulnerability)
	add("implementation", p.levels(), r.Implementation.Text)
	problems(ItemDocGap, p.promiseParts()...)
	problems(ItemImprovement)
	add("not_done", tf(l, "analysis.count", r.NotDone.Count), r.NotDone.Text, p.notDone()...)
	return p.block(SectionResults, parts...)
}

func (p analysisPage) problemTable(ids []string) *secTable {
	l := p.l
	occurs := func(id string) string {
		if x := p.findings[id].Problem; x != nil && x.Occurs != "" {
			return lab(l, "analysis.occurs", x.Occurs)
		}
		return ""
	}
	t := &secTable{NoteBelow: true, Head: []string{l.Label("col.finding"), l.Label("col.severity"), l.Label("analysis.col.verdict"), l.Label("analysis.col.place")}}
	// The problems of a report from before the field say nothing of it.
	often := slices.ContainsFunc(ids, func(id string) bool { return occurs(id) != "" })
	if often {
		t.Head = slices.Insert(t.Head, 2, l.Label("analysis.occurs"))
	}
	if p.a.Earlier != nil {
		t.Head = slices.Insert(t.Head, len(t.Head)-1, l.Label("analysis.earlier"))
	}
	for _, id := range ids {
		f := p.findings[id]
		row := []secCell{{Text: f.Title, Anchor: id}, txt(lab(l, "severity", f.Severity)), txt(findingState(l, f)), p.place(f)}
		if often {
			row = slices.Insert(row, 2, textCell(occurs(id)))
		}
		if p.a.Earlier != nil {
			row = slices.Insert(row, len(row)-1, earlierCell(l, f))
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

// place is where a problem is: its first place in the project, else the
// checklist item it was seen in, else the stage that found it.
func (p analysisPage) place(f Finding) secCell {
	if len(f.Locations) > 0 {
		loc := f.Locations[0]
		c := code(displayLocation(sourceRange(loc.Path, loc.StartLine, loc.EndLine)))
		if n := len(f.Locations) - 1; n > 0 {
			c.Note = tf(p.l, "summary.more_places", n)
		}
		return c
	}
	if f.Problem == nil {
		return txt("-")
	}
	return txt(cmp.Or(p.items[f.Problem.ChecklistID], p.stages[f.Problem.Stage], f.Problem.Stage))
}

func (p analysisPage) promiseParts() []secPart {
	x := p.a.Results.DocGap.Promises
	if x == nil || len(p.a.Promises)+x.OutsideChange == 0 {
		return nil
	}
	l := p.l
	var counts []string
	for _, c := range []struct {
		result string
		n      int
	}{{"met", x.Met}, {"partial", x.Partial}, {"different", x.Different}, {"missing", x.Missing}, {ResultNotTried, x.NotTried}} {
		if c.n > 0 {
			counts = append(counts, lab(l, "analysis.value", c.result)+" "+strconv.Itoa(c.n))
		}
	}
	if x.OutsideChange > 0 {
		counts = append(counts, tf(l, "analysis.promises_outside", x.OutsideChange))
	}
	t := &secTable{NoteBelow: true, Head: []string{l.Label("analysis.field.promise_id"), l.Label("analysis.field.result"), l.Label("analysis.field.location"), l.Label("analysis.field.note")}}
	for _, a := range p.a.Promises {
		if p.v.Summary && a.Result == "met" {
			continue
		}
		t.Rows = append(t.Rows, []secCell{txt(p.promises[a.ID]), txt(lab(l, "analysis.value", a.Result)), code(placeText(a.Location)), textCell(cmp.Or(a.Note, a.Searched))})
	}
	return []secPart{{Fold: l.Label("analysis.promises") + " · " + strings.Join(counts, " · "), Table: t}}
}

func placeText(a AnalysisPlace) string {
	return displayLocation(sourceRange(a.Path, a.StartLine, a.EndLine))
}

func (p analysisPage) notDone() []secPart {
	l, x := p.l, p.a.Results.NotDone
	status := map[string]string{}
	for _, s := range p.a.Stages {
		status[s.ID] = s.Status
	}
	t := &secTable{NoteBelow: true, Head: []string{l.Label("analysis.field.stage"), l.Label("analysis.item.not_done"), l.Label("analysis.field.reason"), l.Label("analysis.field.unblock")}}
	for _, u := range x.Parts {
		what := u.Title
		if u.Kind == UndoneStage {
			what = l.Label("analysis.whole_stage")
			if status[u.Stage] == StagePartial {
				what = l.Label("analysis.part_of_stage")
			}
		}
		t.Rows = append(t.Rows, []secCell{txt(cmp.Or(p.stages[u.Stage], u.Stage)), textCell(cmp.Or(said(what), u.ID)), textCell(u.Reason), textCell(u.Unblock)})
	}
	out := []secPart{{Table: t}}
	if len(x.NotApplicable) > 0 {
		var names []string
		for _, id := range x.NotApplicable {
			names = append(names, cmp.Or(p.stages[id], id))
		}
		out = append(out, secPart{Paras: []string{l.Label("analysis.value.not_applicable") + " · " + strings.Join(names, ", ")}})
	}
	return out
}

func (p analysisPage) checklist() secBlock {
	if len(p.a.Checklist) == 0 {
		return secBlock{}
	}
	l := p.l
	value := func(result, note string) secCell {
		c := txt(lab(l, "analysis.value", result))
		c.Note = said(note)
		return c
	}
	t := &secTable{NoteBelow: true, Head: []string{l.Label("analysis.field.checklist_id"), l.Label("analysis.col.level"), p.stages["test"], p.stages["code_review"], p.stages["app"]}}
	for _, c := range p.a.Checklist {
		review := lab(l, "analysis.value", c.CodeReview.Errors.Result)
		if s := lab(l, "analysis.value", c.CodeReview.Security.Result); s != review {
			review = l.Label("analysis.value.errors") + " " + review + " · " + l.Label("analysis.value.security") + " " + s
		}
		row := []secCell{txt(p.items[c.ID]), txt(p.level(c.Level)), value(c.Test.Result, c.Test.Note), txt(review), value(c.App.Result, "")}
		if !p.v.Summary {
			row[0].Note = said(c.HowToCheck)
			var tried []string
			for _, x := range c.App.Checks {
				tried = append(tried, lab(l, "analysis.value", x.Result)+": "+cmp.Or(said(x.Action), said(x.Note), x.ID))
			}
			row[4].Note = strings.Join(tried, " / ")
		}
		t.Rows = append(t.Rows, row)
	}
	return p.block(SectionChecklist, secPart{Paras: []string{p.levels()}, Table: t})
}

func (p analysisPage) stageTable() secBlock {
	l := p.l
	t := &secTable{NoteBelow: true, Head: []string{l.Label("analysis.field.stage"), l.Label("col.status"), l.Label("analysis.col.did"), l.Label("analysis.col.why")}}
	parts := []secPart{{Table: t}}
	for _, s := range p.a.Stages {
		var did []string
		for _, c := range []struct {
			n    int
			unit string
		}{{s.Counts.Commands, "commands"}, {s.Counts.Screens, "screens"}, {s.Counts.Records, "records"}, {s.Counts.Problems, "problems"}} {
			if c.n > 0 {
				did = append(did, tf(l, "analysis.did."+c.unit, c.n))
			}
		}
		why := txt(said(s.Reason))
		if s.Reason == "" && s.Condition != "" {
			// Done without a conversation: the code alone says why.
			why = txt(reasonText(l, s.Condition))
		}
		if said(s.Unblock) != "" {
			why.Note = l.Label("analysis.field.unblock") + ": " + s.Unblock
		}
		name := strconv.Itoa(s.Order) + ". " + s.Title
		if p.a.Assessment != nil {
			name = phaseName(l, s.ID) + " · " + s.Title
		}
		t.Rows = append(t.Rows, []secCell{txt(name), txt(lab(l, "analysis.value", s.Status)), textCell(strings.Join(did, " · ")), why})
		for _, name := range slices.Sorted(maps.Keys(s.Records)) {
			if len(s.Records[name]) == 0 || p.v.Summary && !slices.Contains(checkedLists, name) {
				continue
			}
			parts = append(parts, secPart{Fold: fmt.Sprintf("%s · %s %d", s.Title, lab(l, "analysis.list", name), len(s.Records[name])), Table: p.recordTable(s.Records[name])})
		}
	}
	if !p.v.Summary && len(p.a.Commands) > 0 {
		parts = append(parts, p.commandPart())
	}
	return p.block(SectionStages, parts...)
}

// recordFields are the fields of the stages' records in the order they are
// read; one this release does not know comes after them.
var recordFields = []string{"name", "title", "subject", "target", "path", "location", "component_id", "checklist_id", "promise_id", "command_id", "stage", "applies", "kind", "role", "version",
	"purpose", "text", "description", "stored", "action", "expected", "actual", "result", "verdict", "passed", "failed", "skipped", "concurrency", "requests", "failures", "requests_per_second",
	"p50_ms", "p95_ms", "reason", "unblock", "note", "locations", "files", "searched", "finding_ids", "evidence", "screenshot", "problem_id", "problem_ids"}

// codedFields hold one of the form's fixed words.
var codedFields = []string{"kind", "result", "verdict", "origin", "focus"}

// recordTable draws records whatever their shape: a column for every field
// any of them has.
func (p analysisPage) recordTable(rows []map[string]any) *secTable {
	l := p.l
	have := map[string]bool{}
	for _, e := range rows {
		for k := range e {
			have[k] = true
		}
	}
	// An id is shown only where nothing else names the row.
	if len(have) > 1 {
		delete(have, "id")
	}
	names := slices.SortedFunc(maps.Keys(have), func(a, b string) int {
		at := func(k string) int {
			if i := slices.Index(recordFields, k); i >= 0 {
				return i
			}
			return len(recordFields)
		}
		return cmp.Or(cmp.Compare(at(a), at(b)), cmp.Compare(a, b))
	})
	t := &secTable{NoteBelow: true}
	for _, k := range names {
		t.Head = append(t.Head, lab(l, "analysis.field", k))
	}
	for _, e := range rows {
		row := make([]secCell, len(names))
		for i, k := range names {
			row[i] = p.recordCell(k, e[k])
			if k == "command_id" && have["purpose"] {
				row[i].Note = "" // the row says it itself
			}
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

func (p analysisPage) recordCell(field string, value any) secCell {
	switch x := value.(type) {
	case nil:
		return txt("-")
	case bool:
		return txt(p.l.Label("analysis.value." + strconv.FormatBool(x)))
	case float64:
		return txt(strconv.FormatFloat(x, 'f', -1, 64))
	case string:
		switch {
		case slices.Contains(codedFields, field):
			return txt(lab(p.l, "analysis.value", x))
		case field == "stage":
			return txt(cmp.Or(p.stages[x], x))
		case field == "checklist_id":
			return txt(cmp.Or(p.items[x], x))
		case field == "promise_id":
			return txt(cmp.Or(p.promises[x], x))
		case field == "problem_id":
			return p.problemCell([]string{x})
		case field == "path" || field == "location":
			return code(x)
		case field == "command_id":
			return p.commandCell([]string{x})
		}
		return textCell(x)
	case []any:
		list := entry{field: value}.strs(field)
		switch {
		case len(list) == 0:
			return txt("-")
		case field == "problem_ids":
			return p.problemCell(list)
		case field == "finding_ids":
			return num(len(list))
		case field == "evidence":
			return p.commandCell(list)
		case field == "locations" || field == "files":
			return code(strings.Join(list, ", "))
		}
		return txt(strings.Join(list, ", "))
	}
	return txt(fmt.Sprint(value))
}

func (p analysisPage) problemCell(ids []string) secCell {
	var titles []string
	for _, id := range ids {
		titles = append(titles, cmp.Or(p.findings[problemAnchor+id].Title, id))
	}
	c := txt(strings.Join(titles, ", "))
	if _, ok := p.findings[problemAnchor+ids[0]]; ok && len(ids) == 1 {
		c.Anchor = problemAnchor + ids[0]
	}
	return c
}

// commandCell names the commands and, for a single one, what it ran.
func (p analysisPage) commandCell(ids []string) secCell {
	c := code(strings.Join(ids, ", "))
	if x, ok := p.commands[ids[0]]; ok && len(ids) == 1 {
		c.Note = cmp.Or(said(x.Purpose), cutLine(said(x.Command), summaryMessageRunes))
	}
	return c
}

func (p analysisPage) commandPart() secPart {
	l := p.l
	t := &secTable{NoteBelow: true, Head: []string{l.Label("analysis.col.number"), l.Label("analysis.field.stage"), l.Label("analysis.field.purpose"), l.Label("analysis.col.command"), l.Label("analysis.field.result")}}
	for _, c := range p.a.Commands {
		t.Rows = append(t.Rows, []secCell{code(c.ID), txt(cmp.Or(p.stages[c.Stage], c.Stage)), textCell(c.Purpose), code(cmp.Or(said(c.Command), "-")), txt(commandResult(l, c))})
	}
	return secPart{Fold: tf(l, "analysis.commands", len(p.a.Commands)), Table: t}
}

// commandResult is how a command ended.
func commandResult(l Locale, c AnalysisCommand) string {
	switch {
	case c.State == "exited" && c.Signal != "":
		return tf(l, "analysis.ended.signal", c.Signal)
	case c.State == "exited" && c.ExitCode != nil:
		return tf(l, "analysis.ended.exit", *c.ExitCode)
	}
	return lab(l, "analysis.ended", c.State)
}

func (p analysisPage) recipes() secBlock {
	l := p.l
	var parts []secPart
	for _, r := range p.a.Recipes {
		part := secPart{Heading: r.ComponentID}
		add := func(field, value string) {
			if said(value) != "" {
				part.List = append(part.List, secItem{Label: l.Label("analysis.field." + field), Codes: []string{value}})
			}
		}
		add("install", r.Install)
		add("build", r.Build)
		add("test", r.Test)
		add("start", r.Start)
		add("ready_check", r.ReadyCheck)
		add("stop", r.Stop)
		for _, x := range []struct {
			field string
			list  []string
		}{{"settings", r.Settings}, {"services", r.Services}} {
			if len(x.list) > 0 && said(x.list[0]) != "" {
				part.List = append(part.List, secItem{Label: l.Label("analysis.field." + x.field), Text: strings.Join(x.list, " · ")})
			}
		}
		if len(part.List) > 0 {
			parts = append(parts, part)
		}
	}
	return p.block(SectionRecipes, parts...)
}

// problemNotes are the lines a problem adds to its finding: who found it, what
// became of it since an earlier analysis, what the recheck said, whose promise
// it breaks and the commands that showed it.
func problemNotes(l Locale, r Report, f Finding) []secItem {
	x := f.Problem
	if x == nil || r.Analysis == nil {
		return nil
	}
	var out []secItem
	add := func(key, text string) {
		if said(text) != "" {
			out = append(out, secItem{Label: l.Label("analysis.problem." + key), Text: text})
		}
	}
	names := []string{stageTitle(r, x.Stage)}
	if r.SharedPriorities() && x.Earlier == nil {
		for _, e := range f.Evidence {
			if e.Kind != "tool" || e.ArtifactID == "" {
				continue
			}
			for _, a := range r.Artifacts {
				if a.ID == e.ArtifactID {
					if stage, ok := strings.CutPrefix(deref(a.TaskKey), stagedoc.TaskPrefix); ok && stage != x.Stage {
						names = append(names, stageTitle(r, stage))
					}
					break
				}
			}
		}
	}
	add("stage", strings.Join(names, " · "))
	out = append(out, earlierNotes(l, f, r.SharedPriorities())...)
	if r.SharedPriorities() && x.Earlier != nil && x.Earlier.State == EarlierNotChecked {
		add("before", x.VerdictReason)
	} else {
		add("verdict_reason", x.VerdictReason)
	}
	if r.SharedPriorities() && x.Earlier != nil && (x.Earlier.State == EarlierNotChecked || x.Verdict == VerdictUnconfirmed) {
		if x.Earlier.State == EarlierNotChecked {
			for _, stage := range r.Analysis.Stages {
				if stage.ID == "recheck" {
					add("verdict_reason", stage.Reason)
				}
			}
		}
		add("pending", l.Label("analysis.problem.pending_text"))
	}
	if x.Occurs != "" {
		out = append(out, secItem{Label: l.Label("analysis.occurs"), Text: lab(l, "analysis.occurs", x.Occurs)})
	}
	add("broken_promise", x.BrokenPromise)
	add("user_harm", x.UserHarm)
	if x.RecordedItem != "" {
		add("moved", tf(l, "analysis.moved", lab(l, "analysis.item", x.RecordedItem)))
	}
	for _, c := range r.Analysis.Checklist {
		if c.ID == x.ChecklistID {
			add("checklist_id", c.Name)
		}
	}
	for _, c := range r.Analysis.Commands {
		if slices.Contains(x.Commands, c.ID) {
			out = append(out, secItem{Label: l.Label("analysis.field.evidence") + " " + c.ID, Text: commandResult(l, c), Codes: slices.DeleteFunc([]string{said(c.Command)}, func(s string) bool { return s == "" })})
		}
	}
	return out
}

// labelKey is the key under prefix that names code in this report: one that
// opens with the analysis has its own words for what the earlier reviews
// called candidates and AI review.
func (v secView) labelKey(prefix, code string) string {
	if _, ok := v.L.Labels[prefix+"staged."+code]; ok && v.R.Analysis != nil {
		return "staged." + code
	}
	return code
}

// judgementText is what the static analysis stage said of a tool result.
func judgementText(l Locale, j ObservationJudgement) string {
	return lab(l, "analysis.value", j.Verdict) + " — " + j.Reason
}

// judgementNotes are the stage's judgements of the results in one row, each
// said once with the places it is about.
func judgementNotes(l Locale, ids []string, obs map[string]Observation) []inspectionNote {
	var notes []inspectionNote
	at := map[string]int{}
	for _, id := range ids {
		o := obs[id]
		if o.Judgement == nil {
			continue
		}
		text := judgementText(l, *o.Judgement)
		i, ok := at[text]
		if !ok {
			i = len(notes)
			at[text] = i
			notes = append(notes, inspectionNote{Label: l.Label("analysis.judged"), Text: text})
		}
		if o.Location != nil && len(ids) > 1 {
			notes[i].Text += " · " + sourceRange(o.Location.Path, o.Location.StartLine, o.Location.EndLine)
		}
	}
	return notes
}

// stageTitle is the title of an analysis stage, or its id.
func stageTitle(r Report, id string) string {
	for _, s := range r.Analysis.Stages {
		if s.ID == id && s.Title != "" {
			return s.Title
		}
	}
	return id
}

// problemReadingOrder is the section of the problems with their evidence:
// the confirmed ones, the ones still to be checked, then in folds the ones
// folded in their item, the fixed ones, the wrong ones and those a person's
// judgement closed.
func (v secView) problemReadingOrder(parts []secPart) []secPart {
	l := v.L
	var out, folded []secPart
	for _, part := range parts {
		groups := []secPart{part}
		if part.Heading == l.Label("review.findings") && len(part.Findings) > 0 {
			groups = v.reviewFindingParts(part.Findings)
		}
		for _, g := range groups {
			switch g.Heading {
			case l.Label("review.reading_seldom"), l.Label("review.reading_fixed"), l.Label("review.reading_refuted"), l.Label("review.reading_disposition"), l.Label("review.reading_related_records"):
				g.Fold, g.Heading = g.Heading, ""
				folded = append(folded, g)
			default:
				out = append(out, g)
			}
		}
	}
	return append(out, folded...)
}

// problemNotesOf are the notes of the findings that stand for a problem.
func (v secView) problemNotesOf(findings []Finding) map[string][]secItem {
	var out map[string][]secItem
	for _, f := range findings {
		if notes := v.readingNotes(f); len(notes) > 0 {
			if out == nil {
				out = map[string][]secItem{}
			}
			out[f.ID] = notes
		}
	}
	return out
}
