package stages

import (
	"cmp"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

// A negative verdict can remove a problem from this and future reports.
// Keep it provisional until a separate conversation checks the same case.
// Both conversations share the original time allowance for the problem.
type refutation struct {
	problem, proposed guide.Entry
	remaining         time.Duration
	decision          guide.Entry
	doubt             string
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
func mentions(text string, files map[string]bool) (firstEnd, lastStart int) {
	firstEnd, lastStart = len(text)+1, -1
	for file := range files {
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
	for file := range starts {
		if ends[file] {
			return true
		}
	}
	callerEnd, callerStart := mentions(path, starts)
	guardEnd, guardStart := mentions(path, ends)
	return callerEnd <= guardStart || guardEnd <= callerStart
}

// comparison belongs to the recording tool only. The path and observation
// are screened and validated as part of the ordinary verdict's reason.
type comparison struct {
	Condition string `json:"condition"`
	Impact    string `json:"impact"`
	Path      string `json:"path"`
	Observed  string `json:"observed"`
}

func (r *refutation) compare(raw json.RawMessage, c comparison) (json.RawMessage, bool) {
	var v guide.Entry
	if domain.DecodeStrict(raw, &v) != nil {
		return nil, false
	}
	if !excludesProblem(v.Str("verdict")) {
		return raw, true
	}
	trim := strings.TrimSpace
	if trim(c.Condition) == "" || trim(c.Impact) == "" ||
		trim(c.Condition) != trim(r.problem.Str("condition")) || trim(c.Impact) != trim(r.problem.Str("impact")) ||
		trim(c.Path) == "" || !linkedPlaces(c.Path, r.problem.Strs("locations"), v.Strs("locations")) ||
		trim(c.Observed) == "" || trim(c.Observed) == trim(c.Impact) || trim(v.Str("reason")) == "" {
		return nil, false
	}
	v["reason"] = trim(v.Str("reason")) + "\n확인 경로: " + trim(c.Path) + "\n확인한 결과: " + trim(c.Observed)
	b, err := json.Marshal(v)
	return b, err == nil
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
			r.doubt = "두 번의 판정이 일치하지 않는다"
		}
	}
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
