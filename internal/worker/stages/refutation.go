package stages

import (
	"cmp"
	"encoding/json"
	"strings"
	"time"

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

// When the check is in a different file, make both ends of the claimed
// call path explicit. The hand checks the cited files and line ranges.
func linkedPlaces(path string, from, to []string) bool {
	if len(from) == 0 || len(to) == 0 {
		return true
	}
	for _, a := range from {
		start, ok := guide.ParsePlace(a)
		if !ok {
			continue
		}
		for _, b := range to {
			end, ok := guide.ParsePlace(b)
			if ok && (start.Path == end.Path || strings.Contains(path, start.Path) && strings.Contains(path, end.Path)) {
				return true
			}
		}
	}
	return false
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
