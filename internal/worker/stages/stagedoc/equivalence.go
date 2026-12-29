package stagedoc

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

const (
	ByEffect = "effect_match"
	ByRemedy = "remedy_match"
)

// Equivalence is a partition of part of one assignment. Omitted IDs stand
// alone. A reader can only link existing claims, never change a judgment.
type Equivalence struct {
	Groups [][]string `json:"groups"`
}

func (e Equivalence) Valid(share []string) bool {
	if e.Groups == nil || len(share) < 2 {
		return false
	}
	available := make(map[string]bool, len(share))
	for _, id := range share {
		if id == "" || available[id] {
			return false
		}
		available[id] = true
	}
	for _, g := range e.Groups {
		if len(g) < 2 {
			return false
		}
		for _, id := range g {
			if !available[id] {
				return false
			}
			delete(available, id)
		}
	}
	return true
}

// A shared location only makes the claims eligible for a comparison.
// It does not establish a cause. Require a single implementation line
// present both in the original claim and in the independent judgment.
func ImplementationLines(claim, decision []string) []guide.Place {
	parse := func(rows []string) []guide.Place {
		var out []guide.Place
		for _, row := range rows {
			at, ok := guide.ParsePlace(row)
			if ok && at.Start > 0 && at.End >= at.Start && !DocumentPath(at.Path) {
				out = append(out, at)
			}
		}
		return out
	}
	return intersect(parse(claim), parse(decision))
}

func intersect(a, b []guide.Place) []guide.Place {
	var out []guide.Place
	for _, left := range a {
		for _, right := range b {
			start, end := max(left.Start, right.Start), min(left.End, right.End)
			if left.Path == right.Path && start <= end {
				out = append(out, guide.Place{Path: left.Path, Start: start, End: end})
			}
		}
	}
	// A broad citation can include several narrower ones. Coalesce ranges
	// before intersecting the next record, without enumerating their lines.
	slices.SortFunc(out, func(x, y guide.Place) int {
		return cmp.Or(strings.Compare(x.Path, y.Path), cmp.Compare(x.Start, y.Start), cmp.Compare(x.End, y.End))
	})
	spans := out[:0]
	for _, p := range out {
		if n := len(spans); n > 0 && spans[n-1].Path == p.Path && spans[n-1].End >= p.Start {
			spans[n-1].End = max(spans[n-1].End, p.End)
			continue
		}
		spans = append(spans, p)
	}
	return spans
}

type ReviewedClaim struct {
	FromQA   bool
	Standing guide.Standing
	Lines    []guide.Place
}

func (c ReviewedClaim) Overlaps(other ReviewedClaim) bool {
	if c.Standing.Item != other.Standing.Item {
		return false
	}
	for _, l := range c.Lines {
		for _, r := range other.Lines {
			if l.Path == r.Path && l.Start <= r.End && r.Start <= l.End {
				return true
			}
		}
	}
	return false
}

// Representatives intersects two independent partitions. There is no
// transitive merge through a third, ambiguous claim. A split vote keeps
// each claim and takes precedence over a matching phrase in a smaller batch.
// A changed or missing judgment can invalidate the entire original match.
func Representatives(sessions []Conversation, claims map[string]ReviewedClaim) map[string]string {
	type vote struct{ effect, remedy int }
	votes := map[string]vote{}
	groupIndex := 0
	for _, c := range sessions {
		if c.Equivalence == nil || c.Discarded || c.Finish == nil || c.Finish.Status != guide.StatusDone ||
			(c.Role != ByEffect && c.Role != ByRemedy) || !c.Equivalence.Valid(c.Share) {
			continue
		}
		answers := map[string]int{}
		for _, group := range c.Equivalence.Groups {
			groupIndex++
			for _, id := range group {
				answers[id] = groupIndex
			}
		}
		for _, id := range c.Share {
			row := votes[id]
			dest := &row.effect
			if c.Role == ByRemedy {
				dest = &row.remedy
			}
			if *dest != 0 || answers[id] == 0 {
				// No affirmative answer, or overlapping receipt scopes.
				*dest = -1
			} else {
				*dest = answers[id]
			}
			votes[id] = row
		}
	}
	result := map[string]string{}
	groups := map[vote][]string{}
	for id, v := range votes {
		result[id] = id
		if v.effect > 0 && v.remedy > 0 {
			groups[v] = append(groups[v], id)
		}
	}
	for _, ids := range groups {
		joinClaims(result, ids, claims)
	}
	return result
}

func joinClaims(result map[string]string, ids []string, claims map[string]ReviewedClaim) {
	if len(ids) < 2 {
		return
	}
	first := claims[ids[0]]
	lines := first.Lines
	for _, id := range ids {
		q, ok := claims[id]
		if !ok || !q.Standing.Confirmed() || q.Standing.Item == guide.ItemImprovement || q.Standing.Item != first.Standing.Item {
			return
		}
		lines = intersect(lines, q.Lines)
		if len(lines) == 0 {
			return
		}
	}
	// Existing priority rules pick the representative. No severity or
	// occurrence is synthesized from an average or assigned by either reader.
	head := slices.MinFunc(ids, func(x, y string) int {
		return cmp.Or(claims[x].Standing.Compare(claims[y].Standing), strings.Compare(x, y))
	})
	for _, id := range ids {
		result[id] = head
	}
}

// A QA observation can extend a single accepted group. It cannot act as
// a bridge between earlier decisions, or detach an individual member from
// its group. Recheck the shared implementation line across every member.
func TrialRepresentatives(first map[string]string, sessions []Conversation, claims map[string]ReviewedClaim) map[string]string {
	later := Representatives(sessions, claims)
	if len(later) == 0 {
		return first
	}
	result := maps.Clone(first)
	if result == nil {
		result = map[string]string{}
	}
	prior := map[string][]string{}
	for id, head := range first {
		if id != head {
			prior[head] = append(prior[head], id)
		}
	}
	groups := map[string][]string{}
	for id, head := range later {
		if claims[id].FromQA {
			result[id] = id
		}
		groups[head] = append(groups[head], id)
	}
	for _, ids := range groups {
		if len(ids) < 2 {
			continue
		}
		existing := ""
		conflict := false
		for _, id := range ids {
			if claims[id].FromQA {
				continue
			}
			if existing != "" || (first[id] != "" && first[id] != id) {
				conflict = true
				break
			}
			existing = id
		}
		if !conflict {
			joinClaims(result, append(ids, prior[existing]...), claims)
		}
	}
	return result
}
