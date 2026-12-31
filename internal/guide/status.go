package guide

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Gap is one kind of thing a stage's records leave open.
type Gap struct {
	What  string
	Names []string
	// Skipped are those of Names a record says were not tried, each with the
	// reason it gives.
	Skipped map[string]string
}

const shownNames = 8

func (g Gap) String() string {
	names := g.Names
	more := ""
	if len(names) > shownNames {
		more = fmt.Sprintf(" 밖 %d개", len(names)-shownNames)
		names = names[:shownNames]
	}
	return g.What + ": " + strings.Join(names, ", ") + more
}

// The gaps whose names are words of the form, or numbers the report does not
// show (forReader).
const (
	gapEmpty   = "비어 있는 목록"
	gapStages  = "applicability에 없는 단계"
	gapResults = "판단하지 않은 도구 결과"
	gapFocus   = "보지 않은 것"
	gapItems   = "글이 없는 항목"
)

// gapText is what the reason of a stage says of the gaps.
func (p *Pack) gapText(gaps []Gap) string {
	parts := make([]string, len(gaps))
	for i, g := range gaps {
		parts[i] = p.forReader(g).String()
	}
	return strings.Join(parts, ". ")
}

// Applies reports what the environment stage said of a stage, and whether it
// said anything.
func (r *Result) Applies(stage string) (applies, known bool) {
	for _, e := range r.List("environment.applicability") {
		if e.Str("stage") == stage {
			applies, known = e["applies"].(bool)
			return applies, known
		}
	}
	return false, false
}

// applicable are the stages the environment stage decides on.
func (p *Pack) applicable() []string {
	list := p.form.lists["environment"]["applicability"]
	if list == nil {
		return nil
	}
	return enumOf(list.Properties.parts["stage"])
}

func enumOf(n *node) []string {
	if n == nil {
		return nil
	}
	var out []string
	for _, e := range n.Enum {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// DocumentsOnly reports a project whose every component is text.
func (r *Result) DocumentsOnly() bool {
	parts := r.List("environment.components")
	return len(parts) > 0 && !slices.ContainsFunc(parts, func(e Entry) bool { return e.Str("kind") != "documents" })
}

// Missing lists what the records in lists leave open for stage to be done.
// share narrows it to one conversation; findings are the tool results the
// stage was handed.
func (p *Pack) Missing(stage *Stage, before *Result, lists map[string][]Entry, share Share, findings []string) []Gap {
	var out []Gap
	skipped := func(what string, names []string, why map[string]string) {
		if len(names) > 0 {
			out = append(out, Gap{What: what, Names: names, Skipped: why})
		}
	}
	gap := func(what string, names []string) { skipped(what, names, nil) }
	has := func(name string) bool { _, ok := stage.Records[name]; return ok }
	empty := func(names ...string) {
		var left []string
		for _, n := range names {
			if has(n) && len(lists[n]) == 0 {
				left = append(left, n)
			}
		}
		gap(gapEmpty, left)
	}
	checks := lists[listChecks]
	items := before.List("checklist.items")
	promises := before.List("documents.promises")
	if share != nil {
		if l, ok := share["checklist.items"]; ok {
			items = l
			// What another conversation could not try is not this one's.
			mine := fieldSet(l, "id")
			checks = slices.DeleteFunc(slices.Clone(checks), func(e Entry) bool { return !mine[e.Str("checklist_id")] })
		}
		if l, ok := share["documents.promises"]; ok {
			promises = l
		}
	}
	switch stage.ID {
	case "environment":
		if has("applicability") {
			said := &Result{Stages: map[string]*StageResult{"environment": {Lists: lists}}}
			var left []string
			for _, s := range p.applicable() {
				if _, known := said.Applies(s); !known {
					left = append(left, s)
				}
			}
			gap(gapStages, left)
		}
		empty("components")
	case "documents":
		empty("files")
		gap("다시 읽지 않은 바뀐 문서", unread(before.Earlier.Documents, lists["files"]))
	case "build":
		empty("recipes")
		ready := fieldSet(lists["recipes"], "component_id")
		var left []string
		for _, c := range before.List("environment.components") {
			if slices.Contains(mustApply[c.Str("kind")], stage.ID) && !ready[c.Str("id")] {
				left = append(left, c.Str("id"))
			}
		}
		if len(lists["recipes"]) > 0 {
			gap("실행 방법이 없는 구성 요소", left)
		}
		gap("막힌 곳", fields(lists["blockers"], "id"))
	case "static_analysis":
		if has("tools") && !slices.ContainsFunc(lists["tools"], func(e Entry) bool { return e.Str("result") == "ran" }) {
			gap("돌아간 도구", []string{"없음"})
		}
		judged := map[string]bool{}
		for _, e := range lists["judgements"] {
			for _, f := range e.Strs("finding_ids") {
				judged[f] = true
			}
		}
		var left []string
		for _, f := range findings {
			if !judged[f] {
				left = append(left, f)
			}
		}
		gap(gapResults, left)
	case "structure":
		empty("modules", "comparisons")
	case "checklist":
		empty("items")
	case "test":
		gap("결과가 없는 점검 항목", without(items, fieldSet(checks, "checklist_id")))
	case "code_review":
		name := func(id, focus string) string { return id + "(" + focus + ")" }
		seen, why := map[string]bool{}, map[string]string{}
		for _, e := range checks {
			if n := name(e.Str("checklist_id"), e.Str("focus")); e.Str("result") == resultNotTried {
				why[n] = e.Str("note")
			} else {
				seen[n] = true
			}
		}
		var left []string
		for _, i := range items {
			for _, focus := range enumOf(p.form.lists[stage.ID][listChecks].Properties.parts["focus"]) {
				if p.combined && focus != "errors" {
					continue
				}
				if n := name(i.Str("id"), focus); !seen[n] {
					left = append(left, n)
				}
			}
		}
		skipped(gapFocus, left, why)
	case "conformance":
		seen, why := map[string]bool{}, map[string]string{}
		for _, e := range checks {
			if id := e.Str("promise_id"); e.Str("result") == resultNotTried {
				why[id] = e.Str("note")
			} else {
				seen[id] = true
			}
		}
		skipped("대조하지 않은 약속", without(promises, seen), why)
	case "app":
		usable := slices.DeleteFunc(slices.Clone(items), func(e Entry) bool { return !usable(e) })
		gap("써 보지 않은 점검 항목", without(usable, fieldSet(checks, "checklist_id")))
		names, why := notTried(checks)
		skipped("해 보지 못한 것", names, why)
	case "load":
		empty("concurrent_checks", "measurements", "restart_checks")
		steps := map[string]int{}
		var targets, left []string
		for _, e := range lists["measurements"] {
			t := e.Str("target")
			if steps[t] == 0 {
				targets = append(targets, t)
			}
			steps[t]++
		}
		for _, t := range targets {
			if steps[t] < 2 {
				left = append(left, t)
			}
		}
		gap("한 단만 잰 대상", left)
		names, why := notTried(slices.Concat(lists["concurrent_checks"], lists["restart_checks"]))
		skipped("해 보지 못한 것", names, why)
	case "recheck":
		problems := p.JudgmentCandidates(before)
		if share != nil {
			problems = nil
			for _, l := range sortedKeys(share) {
				problems = append(problems, share[l]...)
			}
		}
		gap("다시 따지지 않은 문제", without(problems, fieldSet(lists[listVerdicts], "problem_id")))
	case "summary":
		if texts := p.form.lists[stage.ID]["texts"]; texts != nil {
			said := fieldSet(lists["texts"], "item")
			var left []string
			for _, i := range enumOf(texts.Properties.parts["item"]) {
				if p.combined && i != "overview" {
					continue
				}
				if !said[i] {
					left = append(left, i)
				}
			}
			gap(gapItems, left)
		}
	}
	return out
}

// unread are the documents no record covers: neither one of its own nor one
// of a folder it is in.
func unread(documents []string, files []Entry) []string {
	return slices.DeleteFunc(slices.Clone(documents), func(d string) bool {
		return slices.ContainsFunc(files, func(e Entry) bool { return Covers(e.Str("path"), d) })
	})
}

// Covers reports a path of the form that is file or a folder with file in it.
func Covers(path, file string) bool {
	path = strings.TrimSuffix(path, "/")
	return path == "." || path == strings.TrimSuffix(file, "/") || strings.HasPrefix(file, path+"/")
}

// Unanswered are the entries of the last analysis (Result.Earlier) the
// records in lists say nothing of: what was in the way of the build stage and
// is neither recorded again nor cleared, and the promises of changed
// documents that are not recorded again.
func (p *Pack) Unanswered(stage *Stage, before *Result, lists map[string][]Entry) []Entry {
	var asked []Entry
	var answers []string
	switch stage.ID {
	case "build":
		asked, answers = before.Earlier.Blockers, []string{"blockers", "cleared"}
	case "documents":
		asked, answers = before.Earlier.Promises, []string{"promises"}
	}
	return slices.DeleteFunc(slices.Clone(asked), func(e Entry) bool {
		return slices.ContainsFunc(answers, func(list string) bool { return fieldSet(lists[list], "id")[e.Str("id")] })
	})
}

// Rest is the part of a share the records in lists leave to another
// conversation, nil when nothing of it is missing. An entry the stage need
// not go through stays in it as long as no record names it.
func (p *Pack) Rest(stage *Stage, before *Result, lists map[string][]Entry, share Share) Share {
	if len(p.Missing(stage, before, lists, share, nil)) == 0 {
		return nil
	}
	named := map[string]bool{}
	for _, list := range []string{listChecks, listVerdicts} {
		for _, e := range lists[list] {
			for _, field := range []string{"checklist_id", "promise_id", "problem_id"} {
				named[e.Str(field)] = true
			}
		}
	}
	out := Share{}
	for list, entries := range share {
		for _, e := range entries {
			if !named[e.Str("id")] || len(p.Missing(stage, before, lists, Share{list: {e}}, nil)) > 0 {
				out[list] = append(out[list], e)
			}
		}
	}
	return out
}

// Unseen are the screens of a share that were used without a picture kept of
// any of it. It lowers no status. A desktop program has no page a browser
// could keep.
func (p *Pack) Unseen(stage *Stage, before *Result, lists map[string][]Entry, share Share) []string {
	kinds := fieldSet(before.List("environment.components"), "kind")
	if stage.ID != "app" || kinds["desktop_app"] && !kinds["web_app"] {
		return nil
	}
	used, kept := map[string]bool{}, map[string]bool{}
	for _, e := range lists[listChecks] {
		id := e.Str("checklist_id")
		used[id] = used[id] || e.Str("result") != resultNotTried
		kept[id] = kept[id] || e.Str("screenshot") != ""
	}
	var out []string
	for _, e := range share["checklist.items"] {
		if id := e.Str("id"); e.Str("kind") == "screen" && used[id] && !kept[id] {
			out = append(out, id)
		}
	}
	return out
}

func fields(l []Entry, name string) []string {
	out := make([]string, 0, len(l))
	for _, e := range l {
		out = append(out, e.Str(name))
	}
	return out
}

func fieldSet(l []Entry, name string) map[string]bool {
	out := map[string]bool{}
	for _, e := range l {
		out[e.Str(name)] = true
	}
	return out
}

// without are the ids of l that are not in seen.
func without(l []Entry, seen map[string]bool) []string {
	var out []string
	for _, e := range l {
		if !seen[e.Str("id")] {
			out = append(out, e.Str("id"))
		}
	}
	return out
}

// notTried are the ids of the entries of l that were not tried, and the
// reason each gives.
func notTried(l []Entry) (ids []string, why map[string]string) {
	why = map[string]string{}
	for _, e := range l {
		if e.Str("result") == resultNotTried {
			ids = append(ids, e.Str("id"))
			why[e.Str("id")] = e.Str("note")
		}
	}
	return ids, why
}

// usable reports a checklist item the app stage has to try: a piece of risky
// code is tried only where a page or an API reaches it.
func usable(item Entry) bool { return item.Str("kind") != "risky_code" }

// Problems are the problems of every stage in r, in stage order. Those of an
// earlier analysis are not among them.
func (p *Pack) Problems(r *Result) []Entry {
	var out []Entry
	for _, s := range p.Stages {
		out = append(out, r.List(s.ID+"."+listProblems)...)
	}
	return out
}

var severities = []string{"critical", "high", "medium", "low"}

// JudgmentCandidates returns the current and reopened problems before
// batching and limits. Improvements come last. Among problems of the
// same severity, new ones precede those from an earlier analysis.
func (p *Pack) JudgmentCandidates(r *Result) []Entry {
	out := p.Problems(r)
	for _, c := range r.Earlier.Problems {
		if c.Again {
			out = append(out, c.handed())
		}
	}
	last := func(e Entry) int {
		if e.Str("result_item") == ItemImprovement {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(a, b Entry) int {
		return cmp.Or(last(a)-last(b), slices.Index(severities, a.Str("severity"))-slices.Index(severities, b.Str("severity")))
	})
	return out
}

// Shares splits a stage into conversations: each share is one conversation's
// part of the lists the stage hands out, over what a limit left out. batch is
// the size of a part where the stage names none. once is true for a stage of
// one conversation, whose shares are empty.
func (p *Pack) Shares(stage *Stage, before *Result, batch, problems int) (shares []Share, over []Entry, once bool) {
	switch stage.Per {
	case PerOnce:
		return nil, nil, true
	case PerProblem:
		all := p.JudgmentCandidates(before)
		if len(all) > problems {
			all, over = all[:problems], all[problems:]
		}
		for _, e := range all {
			shares = append(shares, Share{stage.Each[0]: {e}})
		}
		return shares, over, false
	}
	// A batch goes through the lists one after another: an entry of one list
	// says nothing about the entry at the same place of another.
	if stage.Batch > 0 {
		batch = stage.Batch
	}
	counts := func(Entry) bool { return true }
	if stage.ID == "app" {
		counts = usable
	}
	for _, list := range stage.Each {
		for _, part := range chunks(before.List(list), max(batch, 1), counts) {
			shares = append(shares, Share{list: part})
		}
	}
	return shares, nil, false
}

// chunks cuts l into parts of size entries that count. The others go along
// with their neighbours: a conversation of nothing else would have nothing
// it must do. Where none counts, all do.
func chunks(l []Entry, size int, counts func(Entry) bool) [][]Entry {
	if !slices.ContainsFunc(l, counts) {
		return slices.Collect(slices.Chunk(l, size))
	}
	var out [][]Entry
	from, n := 0, 0
	for i, e := range l {
		if !counts(e) {
			continue
		}
		if n == size {
			out = append(out, l[from:i:i])
			from, n = i, 0
		}
		n++
	}
	return append(out, l[from:])
}

// Proposal is how a conversation said the stage ended.
type Proposal struct {
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Unblock string `json:"unblock,omitempty"`
}

// Turn is one conversation as the status is decided from it.
type Turn struct {
	Share Share
	// Finish is nil when it ended without one; Cut then says why it ended.
	Finish *Proposal
	Cut    string
	// Unblock is what would let it end, for a conversation that was cut.
	Unblock string
	Records int
	// Runs are the commands of the test runs it recorded.
	Runs []string
}

// Records is what is known of a stage when its last conversation ended.
type Records struct {
	Lists map[string][]Entry
	Turns []Turn
	// Commands is how many commands of the stage ended by themselves.
	Commands int
	Findings []string
	// Filled is how many entries the platform wrote for what no
	// conversation reached, and Fill why. OverLimit is how many of them were
	// left out by a limit of the platform, before any conversation.
	Filled    int
	OverLimit int
	Fill      string
	// Untouched: the lists hold nothing but what the stage started with.
	Untouched bool
	// Unfound are the entries it was to find again and did not (Start).
	Unfound []string
	// Narrowed: the platform had the stage look at a part of the project
	// only, so that it may have found nothing of its own there.
	Narrowed bool
}

// The reasons the platform gives a stage's status for.
const (
	// WhyModel: the stage ended as a conversation said, and where that was
	// partial, something of it is left.
	WhyModel      = "stage_reported"
	WhyNoRecords  = "stage_without_records"
	WhyNoCommand  = "stage_without_command"
	WhyIncomplete = "stage_incomplete"
	// WhyOverLimit: all that is left is what the platform's limit left out.
	WhyOverLimit = "stage_over_limit"
	// WhyNotRun: all that is left is tests of the project that could not be
	// run, and no conversation called its part partial.
	WhyNotRun  = "stage_tests_not_run"
	WhyCut     = "stage_cut_short"
	WhyApplies = "stage_applies"
)

// Settled is a stage's status as the platform decided it.
type Settled struct {
	Proposal
	Why string
	// Changes says where and why the status is not what the model proposed.
	Changes []string
}

const (
	unblockAgain = "다시 분석한다. 되풀이되면 도구를 잘 쓰는 모델로 바꾼다"
	unblockTime  = "볼 범위를 좁혀 다시 분석한다"
)

// judged reports the stages whose records alone say whether everything was
// done: each thing handed out has its own result among the checks.
func (p *Pack) judged(stage *Stage) bool {
	_, checks := stage.Records[listChecks]
	return checks && len(stage.Each) > 0
}

// NotRun are the test runs of suites that could not be run and were not made
// up for: of the runs under one name the one with the last command counts.
func NotRun(suites []Entry) []Entry {
	name := func(e Entry) string { return strings.Join(strings.Fields(e.Str("name")), " ") }
	number := func(e Entry) int { n, _ := strconv.Atoi(strings.TrimPrefix(e.Str("command_id"), "C")); return n }
	last := map[string]int{}
	for _, e := range suites {
		last[name(e)] = max(last[name(e)], number(e))
	}
	return slices.DeleteFunc(slices.Clone(suites), func(e Entry) bool {
		return e.Str("result") != resultNotRun || number(e) != last[name(e)]
	})
}

// notRunGap is what tests that could not be run leave open in their stage.
// It is no part of a share: the other conversations have nothing to do with
// it.
func notRunGap(left []Entry) []Gap {
	if len(left) == 0 {
		return nil
	}
	return []Gap{{What: "돌리지 못한 테스트", Names: fields(left, "name")}}
}

// Settle decides the status of a stage from what it recorded. What the
// conversations said is a proposal: it can make the status lower than the
// records allow, never higher. In a judged stage the records speak alone.
func (p *Pack) Settle(stage *Stage, before *Result, r Records) Settled {
	n := 0
	for _, l := range r.Lists {
		n += len(l)
	}
	gaps := append(p.Missing(stage, before, r.Lists, nil, r.Findings), UnfoundGap(r.Unfound)...)
	if left := p.Unanswered(stage, before, r.Lists); len(left) > 0 && stage.ID == "build" {
		gaps = append(gaps, Gap{What: "다시 해 보지 않은 지난 막힌 곳", Names: fields(left, "id")})
	}
	notRun := NotRun(r.Lists[listSuites])
	onlyNotRun := len(gaps) == 0
	gaps = append(gaps, notRunGap(notRun)...)
	applies, known := before.Applies(stage.ID)
	required := stage.Commands == CommandsRequired

	// Put the conversations together: the lowest of what they said.
	said := Proposal{Status: StatusDone}
	var reasons, unblocks []string
	var cut []Turn
	var covered []string
	proposed := map[string]int{}
	// finishes reports a conversation whose records leave nothing of its own
	// open.
	finishes := func(t Turn) bool {
		return len(p.Missing(stage, before, r.Lists, t.Share, nil)) == 0 &&
			!slices.ContainsFunc(notRun, func(e Entry) bool { return slices.Contains(t.Runs, e.Str("command_id")) })
	}
	for _, t := range r.Turns {
		if t.Finish == nil {
			// Without a last word its records speak: a share that is covered
			// is finished.
			if t.Share == nil || len(p.Missing(stage, before, r.Lists, t.Share, nil)) > 0 {
				cut = append(cut, t)
			}
			continue
		}
		if t.Finish.Status == StatusPartial && p.judged(stage) && finishes(t) {
			// It calls a promise that holds in part, a test that failed or a
			// screen it kept no picture of a stage done in part.
			covered = append(covered, t.Finish.Reason)
			proposed[StatusDone]++
			continue
		}
		proposed[t.Finish.Status]++
		if t.Finish.Status != StatusDone {
			reasons = append(reasons, t.Finish.Reason)
			unblocks = append(unblocks, t.Finish.Unblock)
		}
	}
	finished := len(r.Turns) - len(cut)
	switch {
	case len(r.Turns) == 0 || proposed[StatusNotApplicable] > 0 && proposed[StatusNotApplicable] == len(r.Turns):
		said.Status = StatusNotApplicable
	case len(cut) > 0:
		said.Status = StatusPartial
	case proposed[StatusNotDone] > 0 && proposed[StatusNotDone] == len(r.Turns):
		said.Status = StatusNotDone
	case proposed[StatusPartial]+proposed[StatusNotDone]+proposed[StatusNotApplicable] > 0:
		said.Status = StatusPartial
	}
	said.Reason, said.Unblock = joinDistinct(reasons), joinDistinct(unblocks)
	out := Settled{Proposal: said, Why: WhyModel}
	change := func(format string, args ...any) { out.Changes = append(out.Changes, fmt.Sprintf(format, args...)) }
	if len(covered) > 0 {
		change("일부로 끝낸 대화 %d개가 맡은 것에 모두 결과를 남겼다. 대화가 적은 이유: %s", len(covered), joinDistinct(covered))
	}
	lower := func(status, why, reason, unblock string) {
		out.Status, out.Why = status, why
		out.Reason = joinDistinct([]string{reason, out.Reason})
		if out.Unblock == "" {
			out.Unblock = unblock
		}
	}

	if len(cut) > 0 {
		reason := cut[0].Cut
		if len(r.Turns) > 1 {
			reason = fmt.Sprintf("대화 %d개 가운데 %d개가 끝맺지 못했다. %s", len(r.Turns), len(cut), reason)
		}
		unblock := cut[0].Unblock
		if unblock == "" {
			unblock = unblockAgain
		}
		status := StatusPartial
		if n == 0 || r.Untouched {
			status = StatusNotDone
		}
		lower(status, WhyCut, reason, unblock)
	}

	if out.Status == StatusNotApplicable {
		text := ""
		switch {
		case known && applies:
			text = "환경 파악이 이 단계가 해당한다고 했다"
		case !known && !r.Narrowed && len(r.Turns) > 0 && !before.DocumentsOnly() && (stage.ID != "documents" || n > 0):
			text = "이 단계는 이 프로젝트에 해당한다"
		}
		if text != "" {
			change("해당 없음으로 끝냈지만 %s", text)
			lower(StatusNotDone, WhyApplies, text, unblockAgain)
			if n > 0 {
				out.Status = StatusPartial
			}
		}
	}

	if out.Status == StatusDone || out.Status == StatusPartial {
		switch {
		case n == 0:
			if len(cut) == 0 {
				change("%s 끝냈지만 남긴 기록이 없다", statusWord(out.Status))
			}
			lower(StatusNotDone, WhyNoRecords, "남긴 기록이 없다", unblockAgain)
		case required && r.Commands == 0:
			change("%s 끝냈지만 끝까지 돌아간 명령이 하나도 없다", statusWord(out.Status))
			lower(StatusNotDone, WhyNoCommand, "끝까지 돌아간 명령이 하나도 없다", unblockAgain)
		case out.Why == WhyModel && r.Filled > 0:
			// Also where a conversation called its own part partial: the
			// stage did not end on that word.
			why := WhyIncomplete
			if out.Status == StatusDone && r.Filled == r.OverLimit && len(gaps) == 0 {
				why = WhyOverLimit
			}
			lower(StatusPartial, why, r.Fill, unblockTime)
		case out.Status == StatusDone && len(gaps) > 0:
			why, text := WhyIncomplete, "했음으로 끝냈지만 남은 것이 있다. "
			if len(covered) > 0 {
				// A conversation did call the stage partial.
				why, text = WhyModel, "남은 것이 있다. "
			} else if onlyNotRun {
				why = WhyNotRun
			}
			left := p.gapText(gaps)
			change("%s%s", text, left)
			lower(StatusPartial, why, left, "")
		}
	}
	if finished == 0 && len(r.Turns) == 0 && out.Reason == "" {
		out.Reason = "맡길 것이 없다"
	}
	return out.whole()
}

// whole fills what the form asks of a status.
func (s Settled) whole() Settled {
	switch s.Status {
	case StatusDone:
		s.Reason, s.Unblock = "", ""
	case StatusPartial:
		if s.Reason == "" {
			s.Reason = "일부만 했다"
		}
	case StatusNotDone:
		if s.Reason == "" {
			s.Reason = "하지 못했다"
		}
		if s.Unblock == "" {
			s.Unblock = unblockAgain
		}
	case StatusNotApplicable:
		s.Unblock = ""
	}
	return s
}

func statusWord(s string) string {
	return map[string]string{StatusDone: "했음으로", StatusPartial: "일부로"}[s]
}

const maxReasonRunes = 1200

func joinDistinct(parts []string) string {
	var out []string
	for _, s := range parts {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	text := strings.Join(out, " / ")
	if r := []rune(text); len(r) > maxReasonRunes {
		text = string(r[:maxReasonRunes-3]) + "..."
	}
	return text
}
