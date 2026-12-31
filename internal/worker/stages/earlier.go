package stages

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

const (
	listBlockers = "blockers"
	listFiles    = "files"
	listPromises = "promises"
	listSuites   = "suites"

	// textNotTriedAgain ends the reason of a blocker no conversation of this
	// analysis answered for.
	textNotTriedAgain = " (이번 분석에서는 다시 해 보지 않았다)"
)

// changeWords are the kinds of a checklist.FileChange as a stage is told them.
var changeWords = map[string]string{checklist.FileAdded: "새로 생김", checklist.FileChanged: "바뀜", checklist.FileRemoved: "없어짐"}

// earlier is what the last analysis of the project left, as the stages of this
// attempt go on from it (docs/EXECUTION.md#지난-분석에서-이어받는-것). A nil one is
// an attempt without a last analysis to go on from.
type earlier struct {
	left     *checklist.Earlier
	compared bool
	places   *places
	// reads reports a path in the scope of the run that the repository's
	// settings do not exclude.
	reads func(path string) bool

	blockers []guide.Entry
	// files and promises are what the documents stage takes as it was; read
	// are the documents it has to read again, by the path they are recorded
	// under, and again the promises that stood in one of them or in one that
	// is gone. all is why every document is read again.
	files, promises []guide.Entry
	read            []string
	again           []guide.Entry
	all             string
	// changes are the changed documents as the stage is told of them.
	changes []string

	// problems are the ones it left (carried.go), lost how many of them this
	// analysis cannot go on with, and changed the files that changed since.
	problems []carried
	lost     int
	changed  []checklist.FileChange
}

func newEarlier(job analysis.Job, files *places, g *guide.Pack) *earlier {
	s := job.Checklist
	if s == nil || s.Earlier == nil {
		return nil
	}
	e := &earlier{left: s.Earlier, compared: s.Compared && s.MoreChanges == 0, places: files, changed: s.Changes,
		reads: func(p string) bool { return pack.PathInScope(p, job.Scope) && !job.RepositorySettings.Excludes(p) }}
	for _, b := range s.Earlier.Blockers {
		e.blockers = append(e.blockers, guide.Entry{"id": b.ID, "title": b.Title, "reason": strings.TrimSuffix(b.Reason, textNotTriedAgain), "unblock": b.Unblock})
	}
	if d := s.Earlier.Documents; d != nil {
		e.documents(d, s.Changes, g)
	}
	e.take(s.Earlier.Problems, s.Changes)
	return e
}

// documents sorts what the last documents stage recorded into what stays and
// what has to be looked at again.
func (e *earlier) documents(d *checklist.Documents, changes []checklist.FileChange, g *guide.Pack) {
	var files, promises []guide.Entry
	for _, f := range d.Files {
		files = append(files, guide.Entry{"path": f.Path, "result": f.Result, "note": f.Note})
	}
	promised := map[string]bool{}
	for _, p := range d.Promises {
		promises = append(promises, guide.Entry{"id": p.ID, "kind": p.Kind, "text": p.Text, "location": p.Location})
		promised[pathOf(p.Location)] = true
	}
	form := g.NewBook(g.Stage(string(domain.StageDocuments)), nil, guide.World{})
	switch {
	case d.Status != guide.StatusDone:
		e.all = "지난 분석이 문서를 끝까지 읽지 못했다"
	case !e.compared:
		e.all = "지난 분석 뒤 어느 문서가 바뀌었는지 알 수 없다"
	case slices.ContainsFunc(changes, func(c checklist.FileChange) bool { return c.Path == reposettings.FileName }):
		e.all = "저장소 설정이 바뀌어 볼 문서가 달라졌을 수 있다"
	case form.Preset(listFiles, files)+form.Preset(listPromises, promises) > 0:
		e.all = "기록 양식이 바뀌었다"
	}
	changed := map[string]bool{}
	if e.all == "" {
		changed = e.changedDocuments(d.Files, changes, promised)
		for _, f := range files {
			if p := f.Str("path"); !slices.Contains(e.read, p) && e.there(p) {
				e.files = append(e.files, f)
			}
		}
	}
	for _, p := range promises {
		now := e.now(p.Str("location"))
		if now != "" {
			p["location"] = now
		}
		if e.all == "" && now != "" && !changed[pathOf(now)] {
			e.promises = append(e.promises, p)
		} else {
			e.again = append(e.again, p)
		}
	}
}

// changedDocuments are the changed files among the documents: the last
// analysis recorded them or found a promise in them, or they are new and
// documents by their names. It notes which of them have to be read again.
func (e *earlier) changedDocuments(files []checklist.Document, changes []checklist.FileChange, promised map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, c := range changes {
		if !e.reads(c.Path) {
			continue
		}
		// A record may be of a folder; the closest one says what became of the
		// document. One that was passed over for what it is stays so.
		by := slices.DeleteFunc(slices.Clone(files), func(f checklist.Document) bool { return !guide.Covers(f.Path, c.Path) })
		slices.SortStableFunc(by, func(a, b checklist.Document) int { return len(b.Path) - len(a.Path) })
		if known := len(by) > 0; !promised[c.Path] && (known && by[0].Result != "read" || !known && !document(c.Path)) {
			continue
		}
		out[c.Path] = true
		line := c.Path + " " + changeWords[c.Kind]
		if c.Kind != checklist.FileRemoved {
			names := []string{c.Path}
			if len(by) > 0 && by[0].Path != c.Path {
				names = documentPaths(by)
				line += " (files에는 " + strings.Join(names, ", ") + "로 적는다)"
			} else if len(by) > 0 {
				names = documentPaths(by)
			}
			for _, n := range names {
				if !slices.Contains(e.read, n) {
					e.read = append(e.read, n)
				}
			}
		}
		e.changes = append(e.changes, line)
	}
	return out
}

func documentPaths(l []checklist.Document) []string {
	out := make([]string, len(l))
	for i, d := range l {
		out[i] = d.Path
	}
	return out
}

// pathOf is the file of a location.
func pathOf(location string) string { p, _ := guide.ParsePlace(location); return p.Path }

// document reports a path that is a document by its name: a build file may
// have the name of one.
func document(p string) bool {
	_, build := envdoc.ManifestEcosystem(path.Base(p))
	return stagedoc.DocumentPath(p) && !build
}

// there reports a document or a folder of some that can still be read.
func (e *earlier) there(p string) bool {
	_, file := e.places.Lines(p)
	return e.reads(p) && (file || e.places.Dir(strings.TrimSuffix(p, "/")))
}

// now is a place of the last analysis as this source has it, "" when its file
// is gone or is not read any more.
func (e *earlier) now(location string) string {
	if !e.reads(pathOf(location)) {
		return ""
	}
	return e.spot(location)
}

// spot is a place as this source has it, "" when its file is gone. A line past
// the end is the last one.
func (e *earlier) spot(location string) string {
	p, ok := guide.ParsePlace(location)
	lines, _ := e.places.Lines(p.Path)
	if !ok || lines == 0 {
		return ""
	}
	return at(p.Path, min(p.Start, lines), min(p.End, lines))
}

// unchanged reports documents that need no conversation: the last analysis
// read them all, and none has to be read or looked through again.
func (e *earlier) unchanged() bool {
	return e != nil && e.all == "" && len(e.files) > 0 && len(e.read)+len(e.again) == 0
}

// result is what the rules of the stages know of the last analysis.
func (e *earlier) result() guide.Earlier {
	if e == nil {
		return guide.Earlier{}
	}
	out := guide.Earlier{Blockers: e.blockers, Documents: e.read, Promises: e.again}
	for _, p := range e.problems {
		scope := e.fixes(p)
		if scope == guide.FixInChanges && out.ChangedFiles == nil {
			out.ChangedFiles = make(map[string]bool)
			for _, c := range e.changed {
				if c.Kind != checklist.FileRemoved {
					out.ChangedFiles[c.Path] = true
				}
			}
		}
		out.Problems = append(out.Problems, guide.Carried{Entry: p.Entry, Verdict: p.Verdict, Again: p.Again(), Hidden: p.Hidden, Fix: scope})
	}
	return out
}

// record is what the environment stage's record keeps of it for all of them.
func (e *earlier) record(stage string) *stagedoc.Earlier {
	if e == nil || domain.Stage(stage) != domain.StageEnvironment {
		return nil
	}
	out := &stagedoc.Earlier{Earlier: *e.left, Compared: e.compared}
	out.MoreProblems += e.lost
	for _, p := range e.problems {
		out.Problems = append(out.Problems, p.Problem)
	}
	return out
}

// open begins the documents stage with what it takes as it was.
func (e *earlier) open(stage string, book *guide.Book) {
	if e == nil || domain.Stage(stage) != domain.StageDocuments {
		return
	}
	book.Preset(listFiles, e.files)
	book.Preset(listPromises, e.promises)
}

// Bounds of what the build stage is told of the checks later stages could not
// make: a line for each reason, so many names in it.
const (
	maxToldReasons = 40
	maxToldNames   = 8
	maxToldName    = 80
)

// tell adds what the build and the documents stage are told.
func (e *earlier) tell(stage string, f *facts, g *guide.Pack) {
	if e == nil {
		return
	}
	entries := func(title string, l []guide.Entry, note func(guide.Entry) string) {
		var lines []string
		for _, x := range l {
			lines = append(lines, jsonLine(x)+note(x))
		}
		f.add(fmt.Sprintf(title, len(l)), lines...)
	}
	none := func(guide.Entry) string { return "" }
	switch domain.Stage(stage) {
	case domain.StageBuild:
		entries("지난 분석에서 막힌 곳 %d개. 하나씩 다시 해 보고, 아직 막혔으면 같은 id로 blockers에, 되거나 필요 없어졌으면 cleared에 적는다", e.blockers, none)
		var lines []string
		for _, n := range e.left.NotTried {
			var names []string
			for _, c := range n.Checks {
				names = append(names, short(c.Name, maxToldName))
			}
			line := n.Stage + ": " + shorter(n.Reason, maxWhy)
			if st := g.Stage(n.Stage); st != nil {
				line = st.Title + strings.TrimPrefix(line, n.Stage)
			}
			if len(names) > 0 {
				line += " (" + strings.Join(atMost(names, maxToldNames), ", ") + ")"
			}
			lines = append(lines, line)
		}
		f.add("뒤 단계가 지난 분석에서 해 보지 못한 것과 그 이유. 여기서 준비할 수 있는 것은 준비한다", atMost(lines, maxToldReasons)...)
	case domain.StageDocuments:
		if e.all != "" {
			if len(e.again) > 0 {
				f.add("지난 분석의 문서", e.all+". 문서를 모두 다시 읽는다.")
			}
			entries("지난 분석의 약속 %d개. 지금 글에도 있으면 같은 id로 지금의 줄과 함께 적는다", e.again, none)
			return
		}
		entries("이미 기록되어 있는 문서 %d개. 다시 읽지 않는다", e.files, none)
		entries("이미 기록되어 있는 약속 %d개. 그대로 둔다", e.promises, none)
		f.add(fmt.Sprintf("지난 분석 뒤 바뀐 문서 %d개. 없어진 것 말고는 읽고 files에 다시 적는다", len(e.changes)), e.changes...)
		entries("바뀐 문서에 있던 약속 %d개. 지금 글에 그대로 있으면 같은 id로 지금의 줄과 함께 적고, 사라졌으면 적지 않는다", e.again, func(x guide.Entry) string {
			if e.now(x.Str("location")) == "" {
				return " (문서가 없어졌다)"
			}
			return ""
		})
	}
}

// missed is f with the checks among a conversation's share that the last
// analysis could not make, each with why. The tests nobody could run are the
// whole stage's: they are told until a run is recorded.
func (e *earlier) missed(stage string, share guide.Share, lists map[string][]guide.Entry, f facts) facts {
	if e == nil {
		return f
	}
	mine := shareIDs(share)
	var lines []string
	for _, n := range e.left.NotTried {
		if n.Stage != stage {
			continue
		}
		var names []string
		for _, c := range n.Checks {
			switch {
			case c.ID == "" && len(lists[listSuites]) == 0:
				names = append(names, short(c.Name, maxToldName))
			case c.ID != "" && (share == nil || slices.Contains(mine, c.ID)):
				names = append(names, c.ID+"("+short(c.Name, maxToldName)+")")
			}
		}
		if len(names) > 0 {
			lines = append(lines, strings.Join(names, ", ")+": "+n.Reason)
		} else if len(n.Checks) == 0 {
			lines = append(lines, n.Reason)
		}
	}
	f.Sections = slices.Clone(f.Sections)
	f.add("지난 분석이 해 보지 못한 것과 그 이유. 이유를 없애고 해 본다", lines...)
	return f
}

// carry keeps in a stage's records what the last analysis left and no
// conversation of this one answered for: what stopped the build, and the
// promises of a document that is still there and was not read again. Otherwise
// the next analysis would know nothing of them.
func (a *attempt) carry(st *guide.Stage, book *guide.Book) {
	lists := book.Lists()
	for _, x := range a.guide.Unanswered(st, a.before, lists) {
		x = maps.Clone(x)
		if domain.Stage(st.ID) == domain.StageBuild {
			x["reason"] = x.Str("reason") + textNotTriedAgain
			_ = book.Put(listBlockers, x)
			continue
		}
		at := x.Str("location")
		if a.earlier.now(at) != "" && !slices.ContainsFunc(lists[listFiles], func(f guide.Entry) bool { return guide.Covers(f.Str("path"), pathOf(at)) }) {
			_ = book.Put(listPromises, x)
		}
	}
}
