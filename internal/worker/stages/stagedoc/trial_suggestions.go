package stagedoc

import (
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

type reproducedPair struct {
	issue string
	trial string
}

// TrialSuggestions nominates an earlier suggestion when its companion
// error was reproduced together with a new QA finding on the same line.
// The two judgments can describe the cause differently. Neither establishes
// that all three records describe the same change.
func TrialSuggestions(first map[string]string, initial, final []Conversation, claims map[string]ReviewedClaim) map[string]reproducedPair {
	if len(initial) == 0 || len(final) == 0 {
		return nil
	}
	before, after := AcceptedCauses(initial), AcceptedCauses(final)
	prior, observed := jointCauses(initial, before), jointCauses(final, after)
	eligible := map[string]reproducedPair{}
	for id, cause := range prior {
		note := claims[id]
		if note.FromQA || note.Standing.Item != guide.ItemImprovement || note.Standing.Verdict != guide.VerdictByCode ||
			strings.TrimSpace(note.UserHarm) == "" || strings.TrimSpace(note.BrokenPromise) == "" {
			continue
		}
		issue := cause.ProblemID
		trial, ok := observed[issue]
		if !ok || trial.Location != cause.Location || first[id] != "" || first[issue] != "" || first[trial.ProblemID] != "" {
			continue
		}
		// A rejudged suggestion or an earlier identity cannot be joined
		// through the new observation.
		if _, changed := after[id]; changed {
			continue
		}
		if _, existed := before[trial.ProblemID]; existed {
			continue
		}
		a, b := claims[issue], claims[trial.ProblemID]
		if a.FromQA || !b.FromQA || a.Standing.Item != "error" || a.Standing.Verdict != guide.VerdictReproduced ||
			a.Standing != b.Standing || note.Standing.Severity != a.Standing.Severity || note.Standing.Occurs != a.Standing.Occurs ||
			strings.TrimSpace(a.BrokenPromise) == "" || a.BrokenPromise != b.BrokenPromise ||
			strings.TrimSpace(a.UserHarm) == "" || a.UserHarm != b.UserHarm {
			continue
		}
		if note.cites(cause.Location) && a.cites(cause.Location) && b.cites(cause.Location) {
			eligible[id] = reproducedPair{issue: issue, trial: trial.ProblemID}
		}
	}
	return eligible
}

// Both readers must explicitly group exactly these three records in one
// completed submission each. Never infer agreement from overlapping pairs.
func (p reproducedPair) agreed(note string, sessions []Conversation) bool {
	member := func(id string) bool { return id == note || id == p.issue || id == p.trial }
	effect, remedy := 0, 0
	for _, c := range sessions {
		if c.Role != ByEffect && c.Role != ByRemedy || c.Discarded || !slices.ContainsFunc(c.Share, member) {
			continue
		}
		if c.Finish == nil || c.Finish.Status != guide.StatusDone || c.Equivalence == nil || !c.Equivalence.Valid(c.Share) {
			return false
		}
		if !slices.ContainsFunc(c.Equivalence.Groups, func(group []string) bool {
			return len(group) == 3 && member(group[0]) && member(group[1]) && member(group[2])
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
