package stages

import (
	"fmt"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

const listItems = "items"

const textTakenOut = "사용자가 뺀 항목 %d개. 다시 만들지 않는다"

// kept is what the project keeps from one analysis to the next, as the
// stages of this attempt start from it. A nil one is a project that keeps
// nothing yet.
type kept struct {
	// saved is nil when only the start is set: a pull request of a project
	// that keeps nothing.
	saved *checklist.Saved
	start guide.Start
	// ids are the items of the run's scope.
	ids []string
	// changes are the changed files of the run's scope.
	changes []checklist.FileChange
	// The items as the checklist stage is told of them: recorded already,
	// to find again, not found by the last analysis, taken out by a person.
	recorded, find, gone, out []string
}

// newKept sorts the saved items by what the snapshot still has of them.
func newKept(s *checklist.Saved, scope domain.Scope, files *places) *kept {
	if s == nil {
		return nil
	}
	k := &kept{saved: s, start: guide.Start{List: listItems, Own: map[string]guide.Entry{}, Refuse: map[string]string{}, Most: checklist.MaxItems}}
	touched := map[string]bool{}
	for _, c := range s.Changes {
		if pack.PathInScope(c.Path, scope) {
			k.changes = append(k.changes, c)
			touched[c.Path] = true
		}
	}
	for _, i := range s.Items {
		place, placed := guide.ParsePlace(i.Location)
		if placed && !pack.PathInScope(place.Path, scope) {
			k.start.Refuse[i.ID] = "볼 범위 밖에 있는 저장된 항목의 id다. 다른 id를 짓는다"
			continue
		}
		k.ids = append(k.ids, i.ID)
		e := guide.Entry{"id": i.ID, "kind": i.Kind, "name": i.Name, "how_to_check": i.HowToCheck, "location": i.Location}
		note := ""
		if i.Owned() {
			k.start.Own[i.ID] = guide.Entry{"kind": i.Kind, "name": i.Name, "how_to_check": i.HowToCheck}
			note = " (사람이 적은 항목이다. 위치만 고친다)"
		}
		lines, there := 0, false
		if placed {
			lines, there = files.Lines(place.Path)
		}
		switch {
		case i.Missing != "":
			k.start.Gone = append(k.start.Gone, i.ID)
			k.gone = append(k.gone, jsonLine(e)+" 찾지 못한 이유: "+i.Missing)
		case !there || lines == 0:
			k.start.Find = append(k.start.Find, i.ID)
			k.find = append(k.find, jsonLine(e)+note)
		default:
			first, last := min(place.Start, lines), min(place.End, lines)
			e["location"] = at(place.Path, first, last)
			if touched[place.Path] {
				note += " (파일이 바뀌었다)"
			}
			k.start.Entries = append(k.start.Entries, e)
			k.recorded = append(k.recorded, jsonLine(e)+note)
		}
	}
	for _, r := range s.Removed {
		if r.RemovedBy != checklist.ByUser {
			continue
		}
		k.start.Refuse[r.ID] = "사용자가 뺀 항목이다. 다시 만들지 않는다"
		line := r.ID + ": " + r.Name
		if r.Reason != "" {
			k.start.Refuse[r.ID] += ". 뺀 이유: " + r.Reason
			line += ". 뺀 이유: " + r.Reason
		}
		k.out = append(k.out, line)
	}
	return k
}

// unchanged reports a list that needs no conversation: the last analysis
// went through all of it, and no file differs from the source it saw.
func (k *kept) unchanged() bool {
	return k != nil && k.saved.Complete && k.saved.Compared && len(k.saved.Changes)+k.saved.MoreChanges == 0 && len(k.start.Entries) > 0 && len(k.start.Find) == 0
}

// record names what the checklist stage started from.
func (k *kept) record(stage string) *stagedoc.Saved {
	if k == nil || k.saved == nil || domain.Stage(stage) != domain.StageChecklist {
		return nil
	}
	return &stagedoc.Saved{Revision: k.saved.Revision, Items: slices.Clone(k.ids)}
}

// open begins the checklist with the saved items.
func (k *kept) open(stage string, book *guide.Book) {
	if k != nil && domain.Stage(stage) == domain.StageChecklist {
		book.Start(k.start)
	}
}

// tell adds what a stage is told of the saved list and recipes.
func (k *kept) tell(stage domain.Stage, f *facts) {
	if k == nil || k.saved == nil {
		return
	}
	switch stage {
	case domain.StageEnvironment:
		var ids []string
		for _, r := range k.saved.Recipes {
			ids = append(ids, r.ComponentID)
		}
		f.add("저장된 실행 방법의 구성 요소. 같은 구성 요소는 이 id로 기록한다", ids...)
	case domain.StageBuild:
		var lines []string
		for _, r := range k.saved.Recipes {
			lines = append(lines, recipeLine(r))
		}
		f.add(fmt.Sprintf("저장된 실행 방법 %d개. 먼저 이대로 해 본다", len(lines)), lines...)
	case domain.StageChecklist:
		k.tellChecklist(f)
	}
}

func (k *kept) tellChecklist(f *facts) {
	part := func(title string, lines []string) { f.add(fmt.Sprintf(title, len(lines)), lines...) }
	part("저장된 점검 목록 %d개. 이미 기록되어 있으니 달라진 것만 다시 기록한다", k.recorded)
	part("위치를 다시 찾아야 하는 항목 %d개. 찾으면 위치와 함께 items에, 없으면 이유와 함께 removed에 기록한다", k.find)
	part("지난 분석이 코드에서 찾지 못한 항목 %d개. 다시 생겼으면 위치와 함께 items에 기록한다", k.gone)
	part(textTakenOut, k.out)
	if !k.saved.Complete {
		f.add("지난 분석은 목록을 끝까지 만들지 못했다", "빠진 항목을 처음 만들 때처럼 찾아 더한다.")
	}
	var lines []string
	for _, c := range k.changes {
		lines = append(lines, c.Path+" "+changeWords[c.Kind])
	}
	switch {
	case !k.saved.Compared:
		f.add("바뀐 파일", "견줄 지난 스냅샷이 없다. 항목마다 위치를 열어 확인한다.")
	case len(lines)+k.saved.MoreChanges == 0:
		f.add("바뀐 파일", "지난 분석 뒤 달라진 파일이 없다.")
	default:
		if k.saved.MoreChanges > 0 {
			lines = append(lines, fmt.Sprintf("나머지 %d개는 싣지 않았다.", k.saved.MoreChanges))
		}
		f.add(fmt.Sprintf("지난 분석 뒤 달라진 파일 %d개", len(k.changes)+k.saved.MoreChanges), lines...)
	}
}

// tellNone says to a pull request's checklist stage that no saved item is
// about the change.
func (k *kept) tellNone(f *facts) {
	if k.saved == nil || len(k.start.Entries) > 0 {
		return
	}
	f.add("저장된 점검 목록", textNoSavedItem)
	f.add(fmt.Sprintf(textTakenOut, len(k.out)), k.out...)
}

// recipeLine writes a recipe in the fields the build stage records it with.
func recipeLine(r checklist.Recipe) string {
	e := map[string]any{"component_id": r.ComponentID}
	for name, text := range map[string]string{"install": r.Install, "build": r.Build, "test": r.Test, "start": r.Start, "ready_check": r.ReadyCheck, "stop": r.Stop} {
		if text != "" {
			e[name] = text
		}
	}
	if len(r.Settings) > 0 {
		e["settings"] = r.Settings
	}
	if len(r.Services) > 0 {
		e["services"] = r.Services
	}
	line := jsonLine(e)
	if r.Origin == checklist.ByUser {
		line += " (사람이 고친 방법이다)"
	}
	return line
}

// open begins a stage's records with what the project keeps and with what the
// last analysis left.
func (a *attempt) open(stage string, book *guide.Book) {
	a.kept.open(stage, book)
	a.earlier.open(stage, book)
}

// asSaved settles a stage without a conversation with what it starts from: the
// saved checklist, whole when nothing changed in the project (code
// ReasonListUnchanged) or the part of it a pull request concerns, the documents
// of the last analysis (ReasonDocumentsUnchanged), and nothing for its problems
// (ReasonProblemsUnchanged): their verdicts are in its report.
func (a *attempt) asSaved(st *guide.Stage, f facts, code string) outcome {
	out := a.without(st, f, condition{Code: code, Status: domain.TaskSucceeded}, guide.StatusDone)
	book := a.guide.NewBook(st, a.before, a.world(f))
	a.open(st.ID, book)
	out.lists = book.Lists()
	return out
}

// fromChange settles the checklist stage of a pull request with the saved
// items the change concerns. What it adds to the project is in no item yet,
// and that is said.
func (a *attempt) fromChange(st *guide.Stage, f facts) outcome {
	out := a.asSaved(st, f, ReasonListForChange)
	if a.change.unlisted(out.lists[listItems]) {
		out.limitations = append(out.limitations, LimNewFilesUnlisted)
	}
	return out
}
