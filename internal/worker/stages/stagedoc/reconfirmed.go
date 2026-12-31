package stagedoc

import (
	"reflect"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

type comparisonRound struct {
	sessions []Conversation
	verdicts map[string]guide.Entry
}

func aliases(first map[string]string) map[string][]string {
	out := map[string][]string{}
	for id, head := range first {
		if id != head {
			out[head] = append(out[head], id)
		}
	}
	return out
}

// RemainingClaims nominates the complete sets of unchanged code findings
// left when QA makes part of a match uncertain. The second readers must
// reach their own agreement before any of these can share a representative.
func RemainingClaims(first map[string]string, initial []Conversation, claims map[string]ReviewedClaim, before, after []guide.Entry) [][]string {
	if len(first) < 3 || len(before) < 3 || len(after) < 3 || len(claims) < 2 {
		return nil
	}
	early := comparisonRound{initial, verdictIndex(before)}
	return early.remaining(first, aliases(first), claims, verdictIndex(after))
}

func (early comparisonRound) remaining(first map[string]string, prior map[string][]string, claims map[string]ReviewedClaim, after map[string]guide.Entry) [][]string {
	unconfirmed := func(id string) bool { return after[id].Str("verdict") == guide.VerdictUnconfirmed }
	var groups [][]string
	for _, c := range early.sessions {
		if c.Role != ByEffect || c.Discarded || c.Equivalence == nil {
			continue
		}
		for _, original := range c.Equivalence.Groups {
			if len(original) < 3 || !slices.ContainsFunc(original, unconfirmed) {
				continue
			}
			kept := early.unchanged(original, first, prior, claims, after)
			if len(kept) >= 2 && len(kept) < len(original) && agreedGroup(original, early.sessions) {
				groups = append(groups, kept)
			}
		}
	}
	return groups
}

func (early comparisonRound) unchanged(original []string, first map[string]string, prior map[string][]string, claims map[string]ReviewedClaim, after map[string]guide.Entry) []string {
	var kept []string
	var common []guide.Place
	item := ""
	for i, id := range original {
		old, now := early.verdicts[id], after[id]
		if first[id] != id || len(prior[id]) > 0 || old.Str("verdict") != guide.VerdictByCode {
			return nil
		}
		lines := implementationPlaces(old.Strs("locations"))
		if i == 0 {
			common = lines
		} else {
			common = intersect(common, lines)
		}
		if len(common) == 0 {
			return nil
		}
		q, found := claims[id]
		if now.Str("verdict") == guide.VerdictUnconfirmed && !found {
			continue
		}
		// An identical verdict label can hide a new trigger, location or
		// explanation. Only an untouched decision qualifies here.
		if !found || q.FromQA || q.Standing.Verdict != guide.VerdictByCode || !reflect.DeepEqual(old, now) {
			return nil
		}
		if (q.Standing.Item != "error" && q.Standing.Item != "doc_gap") || (item != "" && item != q.Standing.Item) {
			return nil
		}
		item = q.Standing.Item
		common = intersect(common, q.Lines)
		if len(common) == 0 {
			return nil
		}
		kept = append(kept, id)
	}
	return kept
}

// A previously agreed group loses its representative if one finding becomes
// unconfirmed. Keep that finding separate. The remaining code findings must
// all be compared again, directly, with a new reproduction of the same error.
func reconfirmedGroup(ids []string, first map[string]string, prior map[string][]string, claims map[string]ReviewedClaim, early, late comparisonRound) bool {
	if len(ids) < 3 || len(late.verdicts) == 0 || !agreedGroup(ids, late.sessions) {
		return false
	}
	var kept []string
	for _, id := range ids {
		c := claims[id]
		if c.Standing.Item != "error" || late.verdicts[id].Str("verdict") != c.Standing.Verdict {
			return false
		}
		if c.FromQA {
			if _, exists := early.verdicts[id]; exists || first[id] != "" || c.Standing.Verdict != guide.VerdictReproduced {
				return false
			}
		} else if c.Standing.Verdict == guide.VerdictByCode {
			kept = append(kept, id)
		} else {
			return false
		}
	}
	if len(kept) < 2 || len(kept) == len(ids) {
		return false
	}
	original := early.effectGroup(kept[0])
	if len(original) <= len(kept) || !agreedGroup(original, early.sessions) {
		return false
	}
	// No earlier representative or alias may be split off. Require every
	// missing peer to have an explicit, unresolved post-QA decision.
	common := claims[ids[0]].Lines
	for _, id := range ids[1:] {
		common = intersect(common, claims[id].Lines)
	}
	matched := 0
	for _, id := range original {
		v := early.verdicts[id]
		if first[id] != id || len(prior[id]) != 0 || v.Str("verdict") != guide.VerdictByCode {
			return false
		}
		common = intersect(common, implementationPlaces(v.Strs("locations")))
		if len(common) == 0 {
			return false
		}
		if slices.Contains(kept, id) {
			matched++
		} else if late.verdicts[id].Str("verdict") != guide.VerdictUnconfirmed {
			return false
		}
	}
	return matched == len(kept)
}

func (r comparisonRound) effectGroup(id string) []string {
	for _, c := range r.sessions {
		if c.Role != ByEffect || c.Discarded || c.Equivalence == nil {
			continue
		}
		for _, ids := range c.Equivalence.Groups {
			if slices.Contains(ids, id) {
				return ids
			}
		}
	}
	return nil
}

func verdictIndex[T ~map[string]any](decisions []T) map[string]guide.Entry {
	out := make(map[string]guide.Entry, len(decisions))
	for _, row := range decisions {
		v := guide.Entry(row)
		id := v.Str("problem_id")
		if _, repeated := out[id]; repeated {
			out[id] = nil
		} else {
			out[id] = v
		}
	}
	return out
}

// Each reader must submit the exact set in one completed comparison.
// Overlapping pairs or a larger group on either side do not qualify.
func agreedGroup(ids []string, sessions []Conversation) bool {
	member := func(id string) bool { return slices.Contains(ids, id) }
	effect, remedy := 0, 0
	for _, c := range sessions {
		if c.Role != ByEffect && c.Role != ByRemedy || c.Discarded || !slices.ContainsFunc(c.Share, member) {
			continue
		}
		if c.Finish == nil || c.Finish.Status != guide.StatusDone || c.Equivalence == nil || !c.Equivalence.Valid(c.Share) {
			return false
		}
		if !slices.ContainsFunc(c.Equivalence.Groups, func(group []string) bool {
			if len(group) != len(ids) {
				return false
			}
			for _, id := range group {
				if !member(id) {
					return false
				}
			}
			return true
		}) {
			return false
		}
		if c.Role == ByEffect {
			effect++
		} else {
			remedy++
		}
	}
	return effect == 1 && remedy == 1
}
