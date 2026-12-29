package guide

import (
	"fmt"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The names the rules go by. A list or a field the guide drops takes its
// rules with it; the guide keeps the meaning of the names it keeps.
const (
	listProblems = "problems"
	listChecks   = "checks"
	listSuites   = "suites"
	listVerdicts = "verdicts"

	itemError         = "error"
	itemVulnerability = "vulnerability"
	itemDocGap        = "doc_gap"
	ItemImprovement   = "improvement"

	VerdictReproduced  = "reproduced"
	VerdictByCode      = "confirmed_by_code"
	VerdictWrong       = "wrong"
	VerdictUnconfirmed = "unconfirmed"
	// VerdictFixed is of a problem an earlier analysis found only.
	VerdictFixed = "fixed"

	resultNotTried = "not_tried"
	resultNotRun   = "could_not_run"
)

// mostFirst is how many problems to see first the summary's text asks for at
// most: a refused one is answered with as many candidates.
const mostFirst = 7

// mustApply are the stages a kind of component always takes part in: a model
// cannot declare them out.
var mustApply = map[string][]string{
	"web_app":     {"build", "test", "app"},
	"api_server":  {"build", "test", "app", "load"},
	"cli":         {"build", "test", "app"},
	"library":     {"build", "test", "app"},
	"desktop_app": {"build", "test", "app"},
	"worker":      {"build", "test"},
}

// placeless are the stages whose problems may have no place in the code: the
// checklist item then says which problem it is.
var placeless = []string{"app", "load"}

var locationForm = regexp.MustCompile(`^(.*):([0-9]+)(?:-([0-9]+))?$`)

// Place is a location of the result form.
type Place struct {
	Path       string
	Start, End int
}

// ParsePlace reads path:line or path:first-last.
func ParsePlace(s string) (Place, bool) {
	m := locationForm.FindStringSubmatch(s)
	if m == nil {
		return Place{}, false
	}
	first, err1 := strconv.Atoi(m[2])
	last := first
	var err2 error
	if m[3] != "" {
		last, err2 = strconv.Atoi(m[3])
	}
	return Place{Path: m[1], Start: first, End: last}, err1 == nil && err2 == nil
}

// relations checks what an entry points at and what the records around it
// already say.
func (h *Hand) relations(list string, e Entry) []Fault {
	b := h.book
	var out []Fault
	add := func(field, format string, args ...any) {
		out = append(out, Fault{Field: field, Text: fmt.Sprintf(format, args...)})
	}
	visit(e, "", func(at, field, value string) {
		switch field {
		case "location", "locations":
			b.checkPlace(at, value, add)
		case "path", "files":
			b.checkFile(at, value, add)
		case "test_path":
			if _, ok := b.lines(value); !ok && (b.world.Made == nil || !b.world.Made(value)) {
				add(at, "프로젝트에도 작업 사본에도 없는 파일이다: %s", value)
			}
		case "command_id", "evidence":
			if c, ok := b.command(value); !ok {
				add(at, "%s은 명령 기록에 없다. 명령 도구가 돌려준 번호를 적는다", value)
			} else if c.NotStarted {
				add(at, "%s은 시작하지 못한 명령이라 근거가 될 수 없다", value)
			}
		case "checklist_id":
			b.checkID(at, value, "checklist.items", "점검 목록", add)
		case "promise_id":
			b.checkID(at, value, "documents.promises", "약속 목록", add)
		case "component_id":
			b.checkID(at, value, "environment.components", "구성 요소 목록", add)
		case "problem_id", "problem_ids":
			if b.problem(value) == nil {
				add(at, "문제 목록에 없는 id다: %s. 문제를 먼저 기록하고 그 id를 적는다", value)
			}
		case "finding_ids":
			if !b.world.Findings[value] && !strings.Contains(value, ":") {
				add(at, "받은 도구 결과에 없는 id다: %s", value)
			}
		case "screenshot":
			if b.world.Screen == nil || b.world.Screen(value) == "" {
				add(at, "저장한 화면이 아니다: %s. 브라우저 도구로 저장한 이름을 적거나 필드를 뺀다", value)
			}
		}
	})
	if len(out) > 0 {
		return out
	}
	if h.share != nil && list != listProblems {
		mine := h.share.ids()
		for _, field := range []string{"checklist_id", "promise_id", "problem_id"} {
			if id := e.Str(field); id != "" && h.sharesField(field) && !slices.Contains(mine, id) {
				add(field, "이 대화의 몫이 아니다. 이 대화가 맡은 것: %s", strings.Join(mine, ", "))
			}
		}
	}
	if list == listProblems {
		if stage := b.earlierProblem(e.Str("id")); stage != "" {
			add("id", "앞 단계(%s)가 이미 쓴 문제 id다. 같은 문제면 새로 적지 말고 problem_ids에 그 id를 적는다. 다른 문제면 새 id를 짓는다", b.pack.Stage(stage).Title)
		} else if b.before.carried(e.Str("id")) != nil {
			add("id", "지난 분석에서 찾은 문제의 id다. 같은 문제면 새로 적지 말고 problem_ids에 그 id를 적는다. 다른 문제면 새 id를 짓는다")
		}
		if slices.Contains(placeless, b.stage.ID) && len(e.Strs("locations")) == 0 && e.Str("checklist_id") == "" {
			add("checklist_id", "코드 위치가 없는 문제에는 관련된 점검 항목의 id를 꼭 적는다")
		}
	}
	out = append(out, b.recordRules(list, e)...)
	if len(out) == 0 && list == listProblems {
		out = h.known(e)
	}
	return out
}

func (b *Book) recordRules(list string, e Entry) []Fault {
	var out []Fault
	add := func(field, format string, args ...any) {
		out = append(out, Fault{Field: field, Text: fmt.Sprintf(format, args...)})
	}
	switch b.stage.ID + "." + list {
	case "environment.applicability":
		if applies, _ := e["applies"].(bool); !applies {
			for _, c := range b.lists["components"] {
				if slices.Contains(mustApply[c.entry.Str("kind")], e.Str("stage")) {
					add("applies", "%s인 %s에는 이 단계가 해당한다. true로 적는다. 이 컴퓨터에서 못 하는 이유는 그 단계가 적는다", c.entry.Str("kind"), c.entry.Str("id"))
					break
				}
			}
		}
	case "environment.components":
		for _, a := range b.lists["applicability"] {
			if applies, _ := a.entry["applies"].(bool); !applies && slices.Contains(mustApply[e.Str("kind")], a.entry.Str("stage")) {
				add("kind", "%s에는 %s 단계가 해당하는데 applicability에 false로 적혀 있다. 그것을 true로 고친 뒤 다시 기록한다", e.Str("kind"), a.entry.Str("stage"))
			}
		}
	case "static_analysis.judgements":
		for _, k := range b.lists[list] {
			if k.entry.Str("id") == e.Str("id") {
				continue
			}
			for _, f := range e.Strs("finding_ids") {
				if slices.Contains(k.entry.Strs("finding_ids"), f) {
					add("finding_ids", "%s은 %s에서 이미 판단했다. 빼고 기록하거나 그 판단을 고쳐 다시 기록한다", f, k.entry.Str("id"))
				}
			}
		}
	case "checklist.removed":
		if !b.has("items", e.Str("id")) && !b.began("items", e.Str("id")) {
			add("id", "점검 목록에 없는 항목이다")
		}
	case "build.cleared":
		if !slices.ContainsFunc(b.before.Earlier.Blockers, func(x Entry) bool { return x.Str("id") == e.Str("id") }) {
			add("id", "지난 분석의 막힌 곳이 아니다. 이번에 만난 것은 blockers에만 적는다")
		} else if e.Str("result") == "works" && !b.anyPassed(e) {
			add("evidence", "종료 코드 0으로 끝난 명령이 없다. 막혔던 일을 다시 해 성공한 번호를 적거나, 아직 안 되면 blockers에 적는다")
		}
	case "conformance.checks":
		if ids := e.Strs("problem_ids"); len(ids) > 0 && slices.Contains([]string{"partial", "different", "missing"}, e.Str("result")) {
			if !slices.ContainsFunc(ids, func(id string) bool { return b.problem(id).Str("result_item") != ItemImprovement }) {
				add("problem_ids", "약속과 다른 구현은 보강할 부분(improvement)이 아니다. error나 doc_gap인 문제를 기록하고 그 id를 적는다")
			}
		}
	case "recheck.verdicts":
		if e.Str("verdict") == VerdictWrong && len(e.Strs("locations")) == 0 && !b.tried(e) {
			add("evidence", "반박하려면 확인한 코드 위치나 끝까지 실행한 명령의 번호를 적는다")
		}
		if e.Str("verdict") == VerdictFixed {
			if field, text := b.fixed(e); text != "" {
				add(field, "%s", text)
			}
		}
	case "summary.priorities":
		var ids []string
		for _, c := range b.pack.Candidates(b.before, b.world.Outside) {
			ids = append(ids, c.Problem.Str("id"))
		}
		if len(ids) == 0 {
			add("problem_id", "먼저 볼 문제로 고를 것이 없다. 비워 둔다")
		} else if !slices.Contains(ids, e.Str("problem_id")) {
			add("problem_id", "먼저 볼 문제의 후보가 아니다. 후보에서 고른다: %s", strings.Join(ids[:min(len(ids), mostFirst)], ", "))
		}
	case "test.checks":
		// A test that passed can be shown passing: run by itself its command
		// ends with 0, whatever the rest of the suite does.
		if e.Str("result") == "pass" && !b.anyPassed(e) {
			add("evidence", "통과로 끝난 명령이 없다. 그 테스트만 따로 돌려 종료 코드 0으로 끝난 번호를 적거나 result를 고친다")
		} else if b.wholeOnly(e, "") {
			add("evidence", "테스트 전체를 돌린 번호뿐이다. 이 항목의 테스트만 따로 돌린 번호를 적는다")
		}
	case "test.suites":
		for _, k := range b.lists[listChecks] {
			if b.wholeOnly(k.entry, e.Str("command_id")) {
				add("command_id", "%s은 점검 항목 %s의 근거로 적은 번호다. 테스트 전체를 돌린 번호만 여기에 적는다", e.Str("command_id"), k.entry.Str("checklist_id"))
			}
		}
	}
	if id := e.Str("command_id"); id != "" {
		c, _ := b.command(id)
		if e.Str("result") == "pass" && !c.passed() {
			add("result", "%s은 %s. pass로 적을 수 없다", id, c.how())
		}
		if e.Str("result") == "" && !c.Finished {
			add("command_id", "%s은 끝나지 않은 명령이다. 끝난 뒤에 기록한다", id)
		}
		out = append(out, b.figures(c, e)...)
	}
	return out
}

// anyPassed reports an entry with a command that passed among its evidence.
func (b *Book) anyPassed(e Entry) bool {
	return slices.ContainsFunc(e.Strs("evidence"), func(id string) bool { c, _ := b.command(id); return c.passed() })
}

// wholeOnly reports a tried check whose evidence is nothing but runs of the
// whole suite, those recorded and more: such a run says little of one item.
func (b *Book) wholeOnly(check Entry, more string) bool {
	if r := check.Str("result"); r != "pass" && r != "fail" {
		return false
	}
	return !slices.ContainsFunc(check.Strs("evidence"), func(id string) bool {
		return id != more && !slices.ContainsFunc(b.lists[listSuites], func(k kept) bool { return k.entry.Str("command_id") == id })
	})
}

func (c Command) how() string {
	switch {
	case c.Finished && c.ExitCode != nil:
		return fmt.Sprintf("종료 코드 %d로 끝났다", *c.ExitCode)
	case c.Finished:
		return "신호를 받고 끝났다"
	}
	return "아직 끝나지 않았거나 도중에 멈췄다"
}

// figures looks for the numbers of an entry in the output of the command it
// cites: a number is copied, not made. A zero may be missing there, because
// many tools leave out what did not happen.
func (b *Book) figures(c Command, e Entry) []Fault {
	var fields []string
	for _, name := range sortedKeys(e) {
		if n, ok := e.Num(name); ok && n != 0 {
			fields = append(fields, name)
		}
	}
	if len(fields) == 0 {
		return nil
	}
	var text string
	if b.world.Output != nil {
		text = b.world.Output(c.ID)
	}
	numbers := numbersIn(c.Line + "\n" + text)
	var out []Fault
	for _, name := range fields {
		n, _ := e.Num(name)
		if !holds(numbers, n, strings.HasSuffix(name, "_ms")) {
			out = append(out, Fault{name, fmt.Sprintf("%s의 출력에 %s이 없다. 출력에 있는 수만 옮기고, 없으면 필드를 뺀다", c.ID, strconv.FormatFloat(n, 'f', -1, 64))})
		}
	}
	return out
}

var numberForm = regexp.MustCompile(`[0-9][0-9,]*(?:\.[0-9]+)?`)

func numbersIn(text string) []float64 {
	var out []float64
	for _, m := range numberForm.FindAllString(text, -1) {
		if n, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", ""), 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// holds reports n among numbers, as it is or rounded to n's own decimals. A
// time in milliseconds may be printed in seconds.
func holds(numbers []float64, n float64, milliseconds bool) bool {
	text := strconv.FormatFloat(n, 'f', -1, 64)
	scale := 1.0
	if _, decimals, ok := strings.Cut(text, "."); ok {
		scale = math.Pow(10, float64(len(decimals)))
	}
	near := func(x float64) bool { return math.Abs(math.Round(x*scale)-math.Round(n*scale)) < 0.5 }
	return slices.ContainsFunc(numbers, func(x float64) bool { return near(x) || milliseconds && near(x*1000) })
}

// sharesField reports whether the stage hands out the list the field names.
func (h *Hand) sharesField(field string) bool {
	lists := map[string]string{"checklist_id": ".items", "promise_id": ".promises", "problem_id": "." + listProblems}
	return slices.ContainsFunc(h.book.stage.Each, func(l string) bool { return strings.HasSuffix(l, lists[field]) })
}

func (b *Book) command(id string) (Command, bool) {
	if b.world.Command == nil {
		return Command{}, false
	}
	return b.world.Command(id)
}

func (b *Book) lines(p string) (int, bool) {
	if b.world.Files == nil {
		return 0, false
	}
	return b.world.Files.Lines(p)
}

type addFault func(field, format string, args ...any)

func (b *Book) checkPlace(at, value string, add addFault) {
	p, ok := ParsePlace(value)
	if !ok || outside(p.Path) {
		add(at, "프로젝트 안의 경로:줄이어야 한다: %s", value)
		return
	}
	n, ok := b.lines(p.Path)
	switch {
	case !ok:
		add(at, "프로젝트에 없는 파일이다: %s. 파일 목록에서 본 경로를 적는다", p.Path)
	case p.End < p.Start:
		add(at, "끝 줄이 첫 줄보다 앞이다: %s", value)
	case p.End > n:
		add(at, "%s은 %d줄까지 있다. 파일 읽기에서 본 줄을 적는다", p.Path, n)
	}
}

func (b *Book) checkFile(at, value string, add addFault) {
	if outside(value) {
		add(at, "프로젝트 안의 경로여야 한다: %s", value)
		return
	}
	if _, ok := b.lines(value); ok || b.world.Files != nil && b.world.Files.Dir(strings.TrimSuffix(value, "/")) {
		return
	}
	add(at, "프로젝트에 없는 경로다: %s", value)
}

func outside(p string) bool { return path.IsAbs(p) || slices.Contains(strings.Split(p, "/"), "..") }

func (b *Book) checkID(at, value, list, name string, add addFault) {
	stage, own, _ := strings.Cut(list, ".")
	if stage == b.stage.ID && b.has(own, value) {
		return
	}
	entries := b.before.List(list)
	if slices.ContainsFunc(entries, func(e Entry) bool { return e.Str("id") == value }) {
		return
	}
	if len(entries) == 0 && stage != b.stage.ID {
		add(at, "%s이 비어 있어 적을 id가 없다. 필드를 뺀다", name)
		return
	}
	add(at, "%s에 없는 id다: %s", name, value)
}

func (b *Book) has(list, id string) bool {
	return slices.ContainsFunc(b.lists[list], func(k kept) bool { return k.entry.Str("id") == id })
}

// problem finds a problem of this stage, of one before it or of an earlier
// analysis.
func (b *Book) problem(id string) Entry {
	for _, k := range b.lists[listProblems] {
		if k.entry.Str("id") == id {
			return k.entry
		}
	}
	for _, s := range b.pack.Sequence() {
		if s.ID == b.stage.ID {
			break
		}
		for _, e := range b.before.List(s.ID + "." + listProblems) {
			if e.Str("id") == id {
				return e
			}
		}
	}
	if c := b.before.carried(id); c != nil {
		return c.Entry
	}
	return nil
}

func (b *Book) earlierProblem(id string) string {
	for _, s := range b.pack.Sequence() {
		if s.ID == b.stage.ID {
			break
		}
		for _, e := range b.before.List(s.ID + "." + listProblems) {
			if e.Str("id") == id {
				return s.ID
			}
		}
	}
	return ""
}

// visit calls f with every text of an entry: where it stands and the name of
// the field that holds it.
func visit(v any, at string, f func(at, field, value string)) {
	var in func(v any, at, field string)
	in = func(v any, at, field string) {
		switch v := v.(type) {
		case string:
			f(at, field, v)
		case []any:
			for i, x := range v {
				in(x, fmt.Sprintf("%s[%d]", at, i), field)
			}
		case map[string]any:
			for _, k := range sortedKeys(v) {
				in(v[k], join(at, k), k)
			}
		}
	}
	if e, ok := v.(Entry); ok {
		v = map[string]any(e)
	}
	in(v, at, "")
}
