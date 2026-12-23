package stages

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// Bounds of what a conversation is told of the problems the last analysis left
// and of the files that changed since.
const (
	maxToldProblems = 40
	maxToldTitle    = 120
	maxToldPlaces   = 3
	maxToldMoved    = 60
)

// carried is a problem the last analysis left, as this attempt goes on with
// it.
type carried struct {
	stagedoc.Problem
	// about are the files it is about that this source still has.
	about []string
	// near are the changed files among them and among those they use or are
	// used by.
	near []string
	// before: its code had changed when the last analysis read it already.
	before bool
}

func (p carried) id() string { return guide.Entry(p.Entry).Str("id") }

// named are the files it names, those that are gone too.
func (p carried) named() []string {
	out := slices.Clone(p.about)
	for _, at := range p.Gone {
		out = append(out, pathOf(at))
	}
	return out
}

// placed is an entry of the last analysis with its places as this source has
// them: files are its files that are there, gone its places in ones that are
// not, and dropped counts those in files the project has left out since.
type placed struct {
	entry       map[string]any
	files, gone []string
	dropped     int
}

// place brings an entry to this source. What the last analysis found in a file
// the settings had left out for it already, a secret, stands; settings says
// that they may have changed since.
func (e *earlier) place(entry map[string]any, settings bool) placed {
	out := placed{entry: maps.Clone(entry)}
	var now []any
	for _, at := range guide.Entry(entry).Strs("locations") {
		switch here := e.spot(at); {
		case settings && !e.reads(pathOf(at)):
			out.dropped++
		case here == "":
			out.gone = append(out.gone, at)
		default:
			// Places past the end of a file fall together on its last line.
			if !slices.Contains(now, any(here)) {
				now = append(now, here)
			}
			out.files = append(out.files, pathOf(at))
		}
	}
	if delete(out.entry, "locations"); now != nil {
		out.entry["locations"] = now
	}
	return out
}

// take brings the problems the last analysis left to this source: their places
// where it has them, and whether the code they are about changed. One whose
// places are all in files the project has left out since is not gone on with,
// and one no reader could show is counted with those there was no room for.
func (e *earlier) take(l []checklist.Problem, changes []checklist.FileChange) {
	var all []carried
	var files []string
	settings := !e.compared || slices.ContainsFunc(changes, func(c checklist.FileChange) bool { return c.Path == reposettings.FileName })
	for _, p := range l {
		entry, verdict := e.place(p.Entry, settings), e.place(p.Verdict, settings)
		x := carried{Problem: stagedoc.Problem{Problem: p, Gone: append(entry.gone, verdict.gone...)}, about: append(entry.files, verdict.files...), before: p.Changed}
		// From here on its state says whether its code changed.
		x.Entry, x.Verdict, x.Changed = entry.entry, verdict.entry, false
		slices.Sort(x.Gone)
		x.Gone = slices.Compact(x.Gone)
		if len(x.about)+len(x.Gone) > 0 || entry.dropped+verdict.dropped == 0 {
			all, files = append(all, x), append(files, x.named()...)
		}
	}
	if len(all) == 0 {
		return
	}
	links := newLinks(e.places, changes, files)
	// code: something changed that a problem without a place may be about.
	code := slices.ContainsFunc(changes, func(c checklist.FileChange) bool { return e.reads(c.Path) && !document(c.Path) })
	for _, x := range all {
		nowhere := len(x.about)+len(x.Gone) == 0
		for _, f := range append(x.named(), e.promised(x.Entry)...) {
			for _, c := range links.near(f) {
				if !slices.Contains(x.near, c) {
					x.near = append(x.near, c)
				}
			}
		}
		switch {
		case len(x.about) == 0 && len(x.Gone) > 0:
			x.State = stagedoc.ProblemGone
		case !e.compared || x.before || len(x.Gone)+len(x.near) > 0 || nowhere && code:
			x.State = stagedoc.ProblemChanged
		default:
			x.State = stagedoc.ProblemSame
		}
		if x.Check() != nil || e.problem(x.id()) != nil {
			e.lost++
			continue
		}
		e.problems = append(e.problems, x)
	}
}

// promised is the document with the promise a problem breaks: the two differ
// no more once either is changed.
func (e *earlier) promised(problem map[string]any) []string {
	p := guide.Entry(problem)
	if e.left.Documents == nil || p.Str("result_item") != "doc_gap" || p.Str("promise_id") == "" {
		return nil
	}
	for _, x := range e.left.Documents.Promises {
		if x.ID == p.Str("promise_id") {
			return []string{pathOf(x.Location)}
		}
	}
	return nil
}

// problem is the one the last analysis left with that id, nil for none.
func (e *earlier) problem(id string) *carried {
	if e == nil {
		return nil
	}
	for i := range e.problems {
		if e.problems[i].id() == id {
			return &e.problems[i]
		}
	}
	return nil
}

// fixes reports the files a fix of the problem can be in: the changed ones, and
// any where those are not all known or where a file it named is gone. A problem
// whose code is as it was has none.
func (e *earlier) fixes(p carried) func(file string) bool {
	switch {
	case p.State == stagedoc.ProblemSame:
		return nil
	case !e.compared || p.before || len(p.Gone) > 0:
		return func(string) bool { return true }
	}
	return func(file string) bool {
		return slices.ContainsFunc(e.changed, func(c checklist.FileChange) bool { return c.Path == file && c.Kind != checklist.FileRemoved })
	}
}

// hide masks the secret values this analysis knows of in the texts of the
// problems: they are shown again as they were recorded.
func (e *earlier) hide(mask func(string) string) {
	if e == nil {
		return
	}
	for _, p := range e.problems {
		for _, entry := range []map[string]any{p.Entry, p.Verdict} {
			for _, field := range []string{"title", "condition", "impact", "fix", "reason", "broken_promise", "user_harm"} {
				if s, ok := entry[field].(string); ok {
					entry[field] = mask(s)
				}
			}
		}
	}
}

// links are the files that changed since the last analysis with what they have
// to do with the others: what a file uses, and what uses it, can change what
// it does.
type links struct {
	places *places
	// changed are the changed files; uses finds what imports one of them, and
	// users are those of them that import one of the files asked about.
	changed []string
	uses    *imports
	users   map[string]bool
	// lines are the import lines of the files read so far, and found the
	// answers given so far.
	lines, found map[string][]string
}

func newLinks(places *places, changes []checklist.FileChange, files []string) *links {
	l := &links{places: places, users: map[string]bool{}, lines: map[string][]string{}, found: map[string][]string{}}
	asked := newImports(files, nil)
	for _, c := range changes {
		l.changed = append(l.changed, c.Path)
		l.users[c.Path] = asked.use(c.Path, l.importLines(c.Path))
	}
	l.uses = newImports(l.changed, nil)
	return l
}

// importLines are the lines of a file that name another one.
func (l *links) importLines(file string) []string {
	form := importForms[importForm(file)]
	if form == nil {
		return nil
	}
	out, known := l.lines[file]
	if !known {
		out = slices.DeleteFunc(l.places.text(file), func(line string) bool { return !form.MatchString(line) })
		l.lines[file] = out
	}
	return out
}

// near are the changed files a file has to do with: itself, those it imports
// and those that import it.
func (l *links) near(file string) []string {
	out, known := l.found[file]
	if known {
		return out
	}
	lines, mine := l.importLines(file), newImports([]string{file}, nil)
	uses := l.uses.use(file, lines)
	for _, c := range l.changed {
		if c == file || uses && newImports([]string{c}, nil).use(file, lines) || l.users[c] && mine.use(c, l.importLines(c)) {
			out = append(out, c)
		}
	}
	l.found[file] = out
	return out
}

// stateWords are the states of a problem as a stage is told them.
var stateWords = map[string]string{stagedoc.ProblemSame: "코드 그대로", stagedoc.ProblemChanged: "그 뒤 코드가 바뀜", stagedoc.ProblemGone: "적힌 파일이 없어짐"}

// known adds to what a conversation is told the problems the last analysis
// left: the one it argues again whole, and for a stage that records problems
// a line of each, those of its own share first.
func (e *earlier) known(st *guide.Stage, share guide.Share, f facts) facts {
	if e == nil || len(e.problems) == 0 {
		return f
	}
	f.Sections = slices.Clone(f.Sections)
	if st.Per == guide.PerProblem {
		if p := e.problem(strings.Join(shareIDs(share), " ")); p != nil {
			e.tellArgued(*p, &f)
		}
		return f
	}
	if _, records := st.Records[listProblems]; !records {
		return f
	}
	mine, files := shareIDs(share), map[string]bool{}
	for _, l := range share {
		for _, x := range l {
			files[pathOf(x.Str("location"))] = true
		}
	}
	rank := func(p carried) int {
		entry := guide.Entry(p.Entry)
		switch {
		case slices.ContainsFunc([]string{"checklist_id", "promise_id"}, func(field string) bool { return slices.Contains(mine, entry.Str(field)) }):
			return 0
		case slices.ContainsFunc(p.about, func(file string) bool { return files[file] }):
			return 1
		}
		return 2
	}
	problems := slices.Clone(e.problems)
	slices.SortStableFunc(problems, func(a, b carried) int { return rank(a) - rank(b) })
	var lines []string
	for _, p := range problems {
		lines = append(lines, p.line())
	}
	f.add(fmt.Sprintf("지난 분석에서 찾아 아직 남은 문제 %d개. 이미 기록되어 있다. 이 단계에서 같은 문제를 만나면 새로 적지 않고 problem_ids에 그 id를 적는다", len(lines)), atMost(lines, maxToldProblems)...)
	return f
}

// line is a problem as a stage that may meet it again is told of it.
func (p carried) line() string {
	entry := guide.Entry(p.Entry)
	notes := atMost(entry.Strs("locations"), maxToldPlaces)
	if notes = append(notes, stateWords[p.State]); p.Hidden {
		notes = append(notes, "사람이 숨김")
	}
	return p.id() + ": " + short(entry.Str("title"), maxToldTitle) + " (" + strings.Join(notes, ", ") + ")"
}

// tellArgued is what the conversation that argues a problem again is told of
// it beside the problem itself. The commands that showed it are not named:
// this analysis gives their numbers to others.
func (e *earlier) tellArgued(p carried, f *facts) {
	lines := []string{"지난 분석은 이 문제를 다시 따지지 않았다."}
	if p.Verdict != nil {
		lines[0] = "지난 판정: " + jsonLine(p.Verdict)
	}
	told := e.changed
	switch {
	case p.State == stagedoc.ProblemSame:
		lines, told = append(lines, "그 뒤 이 문제에 걸린 코드는 바뀌지 않았다. fixed로 적을 수 없다."), nil
	case !e.compared:
		lines, told = append(lines, "그 뒤 어느 파일이 바뀌었는지 알 수 없다."), nil
	default:
		lines = append(lines, "그 뒤 이 문제에 걸린 코드가 바뀌었다. 아직 일어나는지, 고쳐졌는지 정한다.")
		if p.before {
			lines = append(lines, "지난 분석 전에 바뀐 파일은 아래 목록에 없다.")
		}
	}
	if len(p.Gone) > 0 {
		lines = append(lines, "적혀 있던 곳 가운데 파일이 없어진 곳: "+strings.Join(p.Gone, ", ")+". 코드가 옮겨 갔는지 찾아본다.")
	}
	f.add("이 문제는 지난 분석에서 찾았다", lines...)
	var moved, others []string
	for _, c := range told {
		line := c.Path + " " + changeWords[c.Kind]
		if slices.Contains(p.near, c.Path) {
			moved = append(moved, line)
		} else if e.reads(c.Path) {
			others = append(others, line)
		}
	}
	title := "지난 분석 뒤 바뀐 파일 %d개"
	if len(moved) > 0 {
		title += ". 이 문제에 걸린 것이 앞에 있다"
	}
	moved = append(moved, others...)
	f.add(fmt.Sprintf(title, len(moved)), atMost(moved, maxToldMoved)...)
}

// tellCarried tells the summary what became of the problems of the last
// analysis: they stand in the report beside the new ones, and the fixed ones
// apart from both.
func (a *attempt) tellCarried(stage string, f *facts) {
	if a.earlier == nil || domain.Stage(stage) != domain.StageSummary {
		return
	}
	verdicts := map[string]guide.Entry{}
	for _, v := range a.before.List("recheck." + listVerdicts) {
		verdicts[v.Str("problem_id")] = v
	}
	var standing, fixed []string
	for _, p := range a.earlier.problems {
		entry, verdict, argued := guide.Entry(p.Entry), guide.Entry(p.Verdict), "코드가 그대로여서 지난 판정을 두었다"
		if v := verdicts[p.id()]; v != nil {
			verdict, argued = v, "이번에 다시 따졌다"
		} else if p.Again() {
			argued = "다시 확인하지 못해 지난 판정을 두었다"
		}
		line := map[string]any{"id": p.id(), "title": entry.Str("title")}
		switch at := guide.Stand(entry, verdict); {
		case at.Verdict == guide.VerdictFixed:
			line["reason"] = verdict.Str("reason")
			fixed = append(fixed, jsonLine(line))
		case at.Verdict != guide.VerdictWrong && !p.Hidden:
			line["result_item"], line["severity"], line["verdict"], line["this_time"] = at.Item, at.Severity, at.Verdict, argued
			for field, text := range map[string]string{"occurs": at.Occurs, "impact": entry.Str("impact"), "broken_promise": verdict.Str("broken_promise"), "user_harm": verdict.Str("user_harm")} {
				if text != "" {
					line[field] = text
				}
			}
			standing = append(standing, jsonLine(line))
		}
	}
	f.add(fmt.Sprintf("지난 분석에서 찾아 아직 남은 문제 %d개. 앞 단계의 문제 목록에 있는 것은 이번에 새로 찾은 것이고, 둘 다 보고서에 나온다", len(standing)), standing...)
	f.add(fmt.Sprintf("지난 분석의 문제 가운데 이번에 고쳐진 것을 확인한 문제 %d개. 먼저 볼 문제에 넣지 않는다", len(fixed)), fixed...)
}
