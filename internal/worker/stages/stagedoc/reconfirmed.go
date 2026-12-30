package stagedoc

import (
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

type comparisonRound struct {
	sessions []Conversation
	verdicts map[string]guide.Entry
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
