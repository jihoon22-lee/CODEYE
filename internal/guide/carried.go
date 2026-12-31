package guide

import (
	"maps"
	"slices"
	"strings"
)

// Carried is a problem an earlier analysis found and none has found wrong or
// fixed since, with its places where this source has them.
type Carried struct {
	// Entry is the problem as the stage that found it recorded it, and Verdict
	// the last one of the recheck, nil for none. How often it happens is the
	// same in both (checklist.Problem). Neither names a command: this analysis
	// gives the same numbers to commands of its own.
	Entry, Verdict Entry
	// Again: the recheck argues it again. Otherwise its verdict stands.
	Again bool
	// Hidden: a person put it aside.
	Hidden bool
	Fix    FixScope
}

// FixScope says where a change can show that this problem was fixed. It is
// part of the input to an agent, including when a previous verdict stands.
type FixScope uint8

const (
	FixNowhere FixScope = iota
	FixInChanges
	FixAnywhere
)

// carried is the problem of an earlier analysis with that id, nil for none.
func (r *Result) carried(id string) *Carried {
	for i, c := range r.Earlier.Problems {
		if c.Entry.Str("id") == id {
			return &r.Earlier.Problems[i]
		}
	}
	return nil
}

// stand is where the last verdict left the problem.
func (c Carried) stand() Standing { return Stand(c.Entry, c.Verdict) }

// handed is the problem as the recheck is given it: the entry of the stage
// that found it, standing where the last verdict left it.
func (c Carried) handed() Entry {
	e, at := maps.Clone(c.Entry), c.stand()
	e["result_item"], e["severity"] = at.Item, at.Severity
	if at.Occurs != "" {
		e["occurs"] = at.Occurs
	}
	return e
}

// alike reports a new problem that may be c: of the same kind, as it was found
// or as the last verdict left it, on lines of one file that overlap. Where
// neither has a place the checklist item stands for it.
func (c Carried) alike(e Entry) bool {
	if item := e.Str("result_item"); item != c.Entry.Str("result_item") && item != c.stand().Item {
		return false
	}
	mine, its := e.Strs("locations"), slices.Concat(c.Entry.Strs("locations"), c.Verdict.Strs("locations"))
	if len(mine)+len(its) == 0 {
		return e.Str("checklist_id") != "" && e.Str("checklist_id") == c.Entry.Str("checklist_id")
	}
	return slices.ContainsFunc(mine, func(a string) bool {
		p, _ := ParsePlace(a)
		return slices.ContainsFunc(its, func(b string) bool {
			q, _ := ParsePlace(b)
			return p.Path == q.Path && p.Start <= q.End && q.Start <= p.End
		})
	})
}

// known asks once whether a new problem is one of an earlier analysis.
func (h *Hand) known(e Entry) []Fault {
	if h.book.has(listProblems, e.Str("id")) {
		return nil
	}
	var same []string
	for _, c := range h.book.before.Earlier.Problems {
		if id := c.Entry.Str("id"); !h.asked[id] && c.alike(e) {
			h.asked[id] = true
			same = append(same, id+"("+c.Entry.Str("title")+")")
		}
	}
	if same == nil {
		return nil
	}
	return []Fault{{"", "지난 분석에서 같은 곳에 같은 종류로 찾은 문제가 있다: " + strings.Join(same, ", ") +
		". 같은 문제면 적지 않고, 결과의 problem_ids나 problem_id에 그 id를 적는다. 다른 문제면 그대로 다시 기록한다"}}
}

// fixed is why a verdict that a problem is fixed is not taken: only what an
// earlier analysis found and what changed since can be, and the change or a
// command has to show it.
func (b *Book) fixed(e Entry) (field, text string) {
	c := b.before.carried(e.Str("problem_id"))
	switch {
	case c == nil:
		return "verdict", "이번 분석에서 찾은 문제다. 일어나지 않으면 fixed가 아니라 증거와 함께 wrong으로 적는다"
	case c.Fix == FixNowhere:
		return "verdict", "지난 분석 뒤 이 문제에 걸린 코드가 바뀌지 않았으니 고쳐진 것이 아니다. 일어나지 않는다는 증거가 있으면 wrong, 모자라면 unconfirmed로 적는다"
	}
	changed := slices.ContainsFunc(e.Strs("locations"), func(at string) bool {
		p, _ := ParsePlace(at)
		return c.Fix == FixAnywhere || c.Fix == FixInChanges && b.before.Earlier.ChangedFiles[p.Path]
	})
	if changed || b.tried(e) {
		return "", ""
	}
	return "locations", "고쳐졌다는 근거가 모자란다. 지난 분석 뒤 바뀐 파일에서 고친 줄을 적거나, 문제를 재현하던 일을 다시 해 보아 일어나지 않은 명령의 번호를 evidence에 적는다. 둘 다 없으면 unconfirmed로 적는다"
}

func (b *Book) tried(e Entry) bool {
	return slices.ContainsFunc(e.Strs("evidence"), func(id string) bool {
		c, _ := b.command(id)
		return c.Ready || c.Finished && c.ExitCode != nil
	})
}

// ownSeverity puts the severity the last verdict gave a problem in a new one
// that does not change it: a verdict without one is as severe as the stage
// that found the problem said.
func (b *Book) ownSeverity(e Entry) {
	c := b.before.carried(e.Str("problem_id"))
	if c == nil || e.Str("severity") != "" {
		return
	}
	if last := c.stand().Severity; last != c.Entry.Str("severity") {
		e["severity"] = last
	}
}
