package stages

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// A negative verdict can remove a problem from this and future reports.
// Keep it provisional until a separate conversation checks the same case.
// Both conversations share the original time allowance for the problem.
type refutation struct {
	problem, proposed guide.Entry
	promiseLocation   string
	remaining         time.Duration
	decision          guide.Entry
	doubt             string
}

// Bind the second reader to this run's source passage, not the wording
// chosen by the first judge. A missing link cannot support an exclusion.
func (r *refutation) linkPromise(before *guide.Result) {
	id := r.problem.Str("promise_id")
	if id == "" {
		return
	}
	for _, p := range before.List("documents.promises") {
		if p.Str("id") == id {
			r.promiseLocation = p.Str("location")
			return
		}
	}
}

func excludesProblem(v string) bool {
	return v == guide.VerdictWrong || v == guide.VerdictFixed
}

func proposedExclusion(problem guide.Entry, book *guide.Book, turn talked, allowance time.Duration) *refutation {
	for _, v := range book.Lists()[listVerdicts] {
		if v.Str("problem_id") == problem.Str("id") && excludesProblem(v.Str("verdict")) {
			left := allowance - turn.record.EndedAt.Sub(turn.record.StartedAt)
			if !completeReview(turn) {
				left = 0
			}
			return &refutation{problem: problem, proposed: v, remaining: left}
		}
	}
	return nil
}

func completeReview(t talked) bool {
	return t.turn.Finish != nil && t.turn.Finish.Status == guide.StatusDone &&
		!t.uncertain && t.broken == nil && t.failed == "" && t.stop == ""
}

// A repository path can be followed by a line number, a sentence ending,
// a call arrow or a Korean particle. Reject prefixes of other filenames.
func pathRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) ||
		strings.ContainsRune("/\\._-+@~", r)
}

func pathEndsHere(rest string) bool {
	if strings.HasPrefix(rest, "->") {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	if unicode.Is(unicode.Hangul, r) {
		for _, particle := range []string{"에서는", "에서", "으로", "까지", "부터", "에", "의", "은", "는", "이", "가", "을", "를", "로", "와", "과"} {
			if tail, ok := strings.CutPrefix(rest, particle); ok {
				rest = tail
				break
			}
		}
	}
	r, _ = utf8.DecodeRuneInString(strings.TrimPrefix(rest, "."))
	return !pathRune(r)
}

// Two files must be mentioned separately. A single occurrence of
// "old inventory.go" cannot establish a call to "inventory.go" as well.
// Keeping just the outermost positions lets us accept either order.
func mentions(text, file string) (firstEnd, lastStart int) {
	firstEnd, lastStart = len(text)+1, -1
	for off := 0; off < len(text); {
		start := strings.Index(text[off:], file)
		if start == -1 {
			break
		}
		start += off
		off = start + len(file)
		left, _ := utf8.DecodeLastRuneInString(strings.TrimSuffix(text[:start], "./"))
		if !pathRune(left) && pathEndsHere(text[off:]) {
			firstEnd = min(firstEnd, off)
			lastStart = max(lastStart, start)
		}
	}
	return firstEnd, lastStart
}

func citedFiles(places []string) map[string]bool {
	files := make(map[string]bool, len(places))
	for _, at := range places {
		if place, ok := guide.ParsePlace(at); ok && place.Path != "" {
			files[place.Path] = true
		}
	}
	return files
}

// When the check is in a different file, make both ends of the claimed
// call path explicit. The hand checks the cited files and line ranges.
func linkedPlaces(path string, from, to []string) bool {
	if len(from) == 0 || len(to) == 0 {
		return true
	}
	starts, ends := citedFiles(from), citedFiles(to)
	if len(starts) == 0 || len(ends) == 0 {
		return false
	}
	// Quoting the caller as well as a guard must not make the guard's
	// file optional. Each new file needs its own mention.
	for file := range starts {
		delete(ends, file)
	}
	if len(ends) == 0 {
		return true
	}
	callerEnd, callerStart := len(path)+1, -1
	for file := range starts {
		end, start := mentions(path, file)
		callerEnd, callerStart = min(callerEnd, end), max(callerStart, start)
	}
	for file := range ends {
		guardEnd, guardStart := mentions(path, file)
		if callerEnd > guardStart && guardEnd > callerStart {
			return false
		}
	}
	return true
}

// reviewEvidence belongs to the second conversation only. A quotation
// from the proposed verdict is not evidence that the reviewer inspected it.
// Keep line ranges and command numbers, never a second copy of the text.
type reviewEvidence struct {
	problem         guide.Entry
	promiseLocation string
	differed        bool
	mu              sync.Mutex
	lines           map[string][]stagetools.LineRange
	commands        map[string]bool
}

func newReviewEvidence(problem guide.Entry) *reviewEvidence {
	return &reviewEvidence{problem: problem, lines: map[string][]stagetools.LineRange{}, commands: map[string]bool{}}
}

func (r *reviewEvidence) note(result stagetools.Result) {
	if result.IsError {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, span := range result.Shown {
		r.lines[span.Path] = append(r.lines[span.Path], span)
	}
	if result.CheckedCommand != "" {
		r.commands[result.CheckedCommand] = true
	}
}

// saw accepts adjacent reads in either order, but never bridges a gap
// (including a line withheld or cut short). The caller holds mu.
func (r *reviewEvidence) saw(location string) bool {
	at, ok := guide.ParsePlace(location)
	if !ok {
		return false
	}
	spans := r.lines[at.Path]
	slices.SortFunc(spans, func(a, b stagetools.LineRange) int { return cmp.Compare(a.Start, b.Start) })
	next := at.Start
	for _, span := range spans {
		if span.Start > next {
			break
		}
		if span.End >= at.End {
			return true
		}
		next = max(next, span.End+1)
	}
	return false
}

func (r *reviewEvidence) checked(v guide.Entry, path string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	from, to := r.problem.Strs("locations"), v.Strs("locations")
	// A verdict may cite code, commands or both. No single citation
	// establishes that the reviewer also checked the other ones.
	commands := v.Strs("evidence")
	for _, id := range commands {
		if !r.commands[id] {
			return false
		}
	}
	if len(to) == 0 {
		return len(commands) > 0
	}
	for _, at := range to {
		if !r.saw(at) {
			return false
		}
	}
	// Problems tied only to a checklist item need no caller in the source.
	if len(from) == 0 {
		return true
	}
	var callers []string
	for _, at := range from {
		if r.saw(at) {
			callers = append(callers, at)
		}
	}
	return len(callers) > 0 && linkedPlaces(path, callers, to)
}

// Keep the initial instructions and retry advice in agreement.
const reviewCitations = "코드 위치나 명령 결과, 또는 둘 다 근거로 쓸 수 있다. 위치를 인용하면 이 대화에서 원래 문제의 한 위치(있으면)와 인용할 모든 줄을 read_file이나 search로 확인한다. evidence에는 이 대화에서 결과를 확인한 명령 번호만 적는다."

// comparison belongs to the recording tool only. The path and observation
// are screened and validated as part of the ordinary verdict's reason.
type comparison struct {
	Condition    string            `json:"condition"`
	Impact       string            `json:"impact"`
	Path         string            `json:"path"`
	Observed     string            `json:"observed"`
	Behavior     string            `json:"behavior"`
	RuleLocation string            `json:"rule_location"`
	RuleQuote    string            `json:"rule_quote"`
	Document     *comparedDocument `json:"document"`
}

// A second rule can describe the implementation perfectly while the
// original instructions still contradict it. Require the original rule
// itself, or evidence of the limits on that rule's applicability.
type comparedDocument struct {
	Relation      string `json:"relation"`
	Location      string `json:"location"`
	Quote         string `json:"quote"`
	ScopeLocation string `json:"scope_location"`
	ScopeQuote    string `json:"scope_quote"`
}

func (r *reviewEvidence) inPromise(location string) bool {
	term, ok := guide.ParsePlace(r.promiseLocation)
	at, valid := guide.ParsePlace(location)
	if !ok || !valid || term.Start < 1 || term.Path != at.Path || at.Start < term.Start || at.End > term.End {
		return false
	}
	// A promise can span several clauses. If the finding cited a narrower
	// part of it, a neighbouring clause alone is not the disputed passage.
	cited := false
	for _, source := range r.problem.Strs("locations") {
		where, ok := guide.ParsePlace(source)
		if !ok || where.Path != term.Path || where.Start > term.End || where.End < term.Start {
			continue
		}
		cited = true
		if at.Start >= where.Start && at.End <= where.End {
			return true
		}
	}
	return !cited
}

func (d *documentReader) linkedRuleGap(v guide.Entry, c comparison) string {
	doc := c.Document
	if doc == nil || d.seen.promiseLocation == "" {
		return "연결된 약속의 원문 위치와 comparison.document의 대조가 필요하다."
	}
	switch doc.Relation {
	case "matches":
		if !d.seen.inPromise(c.RuleLocation) {
			return "matches에는 원래 지적한 약속 안에서 같은 동작을 명시한 rule_location이 필요하다."
		}
		return ""
	case "limited":
		places := v.Strs("locations")
		if !d.seen.inPromise(doc.Location) || !slices.Contains(places, doc.Location) {
			return "document.location과 entry.locations에는 원래 지적한 약속 안의 위치를 적는다."
		}
		if _, ok := d.verifyPassage(doc.Location, doc.Quote, normalized); !ok {
			return "document.quote는 이 대화에서 직접 읽은 원래 약속의 구절이어야 한다."
		}
		at, _ := guide.ParsePlace(doc.Location)
		scope, ok := guide.ParsePlace(doc.ScopeLocation)
		if !ok || scope.Path != at.Path && !stagedoc.DocumentPath(scope.Path) || !slices.Contains(places, doc.ScopeLocation) {
			return "document.scope_location과 entry.locations에 원래 약속의 적용 범위를 한정하는 문서 위치가 필요하다."
		}
		scopeQuote := comparableQuote(doc.ScopeQuote)
		if _, ok := d.verifyPassage(doc.ScopeLocation, doc.ScopeQuote, normalized); !ok ||
			overlappingQuotes(comparableQuote(doc.Quote), scopeQuote) || overlappingQuotes(comparableQuote(c.RuleQuote), scopeQuote) {
			return "document.scope_quote에는 원래 약속과 다른 규칙의 결과를 반복하지 말고 적용을 한정하는 구절을 직접 읽고 인용한다."
		}
		return ""
	default:
		return "문서가 서로 다르거나 적용할 조건을 확인하지 못했다. 구현이 의도대로 동작해도 안내의 차이는 남긴다."
	}
}

// Whether the behavior happens and whether it is intended are separate
// questions. An implementation cannot by itself specify its own intent.
func (d *documentReader) exclusionGap(v guide.Entry, c comparison) string {
	switch c.Behavior {
	case "absent":
		if d.seen.differed {
			return "정상 대조가 맞고 원래 조건에서 차이가 관측됐다. absent로 제외할 수 없다. 관측한 동작이 명세와 같다면 present로 해당 규칙을 인용한다."
		}
		if c.RuleLocation != "" || c.RuleQuote != "" || c.Document != nil {
			return "원래 동작이 일어나지만 약속에 맞는다는 근거라면 comparison.behavior는 present다. absent에는 rule_location과 rule_quote를 쓰지 않는다."
		}
		return ""
	case "present":
		if v.Str("verdict") != guide.VerdictWrong {
			return "같은 동작이 남아 있으면 fixed로 제외할 수 없다."
		}
	case "unknown":
		return "원래 동작이 생기는지 모르므로 제외할 수 없다."
	default:
		return "comparison.behavior에는 원래 주장한 동작이 같은 입력에서 생기면 present, 생기지 않으면 absent, 알 수 없으면 unknown을 적는다."
	}
	if !slices.Contains(v.Strs("locations"), c.RuleLocation) {
		return "그 입력과 결과를 명시한 약속의 위치를 comparison.rule_location과 entry.locations에 모두 적는다."
	}
	// Keep quotation marks and operators. They can distinguish two
	// expected values (a number and its string representation, for instance).
	if _, ok := d.verifyPassage(c.RuleLocation, c.RuleQuote, normalized); !ok {
		return "comparison.rule_quote에는 그 위치에서 이번에 직접 읽은 약속의 원문이 필요하다."
	}
	if len(stagedoc.ImplementationLines(d.seen.problem.Strs("locations"), []string{c.RuleLocation})) != 0 {
		return "지적된 구현 자체는 의도한 동작의 근거가 아니다. 해당 입력과 결과를 명시한 독립적인 약속이 필요하다."
	}
	if d.seen.problem.Str("promise_id") != "" {
		return d.linkedRuleGap(v, c)
	}
	if c.Document != nil {
		return "연결된 약속이 없으면 comparison.document를 쓰지 않는다."
	}
	return ""
}

const reviewComparison = "wrong이나 fixed로 제외하려면 comparison에 원래 condition과 impact를 그대로 쓰고, 같은 입력이 근거에 닿는 path와 그때의 결과 observed를 적는다. 서로 다른 파일을 잇는 path에는 원래 파일과 추가로 인용한 각 파일의 경로를 적는다. " + reviewCitations + " 다른 입력이거나 근거가 부족하면 unconfirmed로 남긴다"

func (r *reviewEvidence) compare(raw json.RawMessage, c comparison, rules *documentReader) (json.RawMessage, string) {
	var v guide.Entry
	if domain.DecodeStrict(raw, &v) != nil {
		return nil, reviewComparison
	}
	if !excludesProblem(v.Str("verdict")) {
		return raw, ""
	}
	trim := strings.TrimSpace
	if trim(c.Condition) == "" || trim(c.Impact) == "" ||
		trim(c.Condition) != trim(r.problem.Str("condition")) || trim(c.Impact) != trim(r.problem.Str("impact")) ||
		trim(c.Path) == "" || !r.checked(v, c.Path) ||
		trim(c.Observed) == "" || trim(c.Observed) == trim(c.Impact) || trim(v.Str("reason")) == "" {
		return nil, reviewComparison
	}
	reason := trim(v.Str("reason")) + "\n확인 경로: " + trim(c.Path) + "\n확인한 결과: " + trim(c.Observed)
	if rules != nil {
		if why := rules.exclusionGap(v, c); why != "" {
			return nil, why + " 반박할 근거가 없으면 unconfirmed에 확인한 동작과 남은 의문을 기록한다."
		}
		if c.Behavior == "present" {
			reason += "\n같은 동작을 정한 약속: " + c.RuleLocation
			if c.Document != nil && c.Document.Relation == "limited" {
				reason += "\n원래 약속과 적용 범위: " + c.Document.Location + " · " + c.Document.ScopeLocation
			}
		}
	}
	v["reason"] = reason
	b, err := json.Marshal(v)
	if err != nil {
		return nil, reviewComparison
	}
	return b, ""
}

func (r *refutation) finish(book *guide.Book, result talked) {
	if !completeReview(result) {
		return
	}
	for _, v := range book.Lists()[listVerdicts] {
		if v.Str("problem_id") != r.problem.Str("id") {
			continue
		}
		switch v.Str("verdict") {
		case r.proposed.Str("verdict"):
			r.decision = v
		case guide.VerdictUnconfirmed:
			r.doubt = v.Str("reason")
		default:
			// Both reviews finished. Keep their explanations distinct without
			// adopting either verdict or its disputed evidence as fact.
			r.doubt = "두 검토의 판단이 달라 문제를 제외하지 않았다.\n첫 검토 의견 — " +
				reviewReason(r.proposed) + "\n재검토 의견 — " + reviewReason(v)
		}
	}
}

// Limit each explanation separately so that one cannot crowd out the other.
func reviewReason(v guide.Entry) string {
	return shorter(strings.Join(strings.Fields(v.Str("reason")), " "), maxWhy)
}

func (r *refutation) verdict(previous *carried) guide.Entry {
	if r.decision != nil {
		return r.decision
	}
	why := "반박 근거가 원래 조건에서 같은 문제를 막는지 확인하지 못했다"
	if r.remaining < shortestMessage {
		why = "반박을 다시 확인할 시간이나 완료된 판정이 없다"
	}
	var old guide.Entry
	if previous != nil {
		old = previous.Verdict
	}
	v := guide.Entry{"problem_id": r.problem.Str("id"), "verdict": guide.VerdictUnconfirmed,
		"occurs": cmp.Or(old.Str("occurs"), r.problem.Str("occurs"), guide.OccursUsual), "reason": cmp.Or(r.doubt, why)}
	if severity := old.Str("severity"); severity != "" {
		v["severity"] = severity
	}
	return v
}
