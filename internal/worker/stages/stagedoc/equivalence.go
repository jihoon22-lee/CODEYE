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
	return intersect(implementationPlaces(claim), implementationPlaces(decision))
}

func implementationPlaces(rows []string) []guide.Place {
	var out []guide.Place
	for _, row := range rows {
		at, ok := guide.ParsePlace(row)
		if ok && at.Start > 0 && at.End >= at.Start && !DocumentPath(at.Path) {
			out = append(out, at)
		}
	}
	return out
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
	FromQA                  bool
	Standing                guide.Standing
	Lines                   []guide.Place
	BrokenPromise, UserHarm string
}

func (c ReviewedClaim) Overlaps(other ReviewedClaim) bool {
	if c.Standing.Item == guide.ItemImprovement || c.Standing.Item != other.Standing.Item {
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

// MatchingSuggestions nominates a suggestion only when a single reviewer
// explicitly identified the same operation, trigger and effect as one error.
// The independent impact and remedy readings still have to agree on this
// exact pair. Recheck the original evidence against the final claims.
func MatchingSuggestions(sessions []Conversation, stable map[string]Cause, claims map[string]ReviewedClaim) map[string]string {
	pairs := make(map[string]string)
	for note, other := range jointCauses(sessions, stable) {
		if claims[note].Standing.Item == guide.ItemImprovement && claims[note].sameCorrection(claims[other.ProblemID], other.Location) {
			pairs[note] = other.ProblemID
		}
	}
	return pairs
}

// Each side points to its only peer in the same completed judgment.
// Sharing a line or obtaining matching digests in separate sessions is insufficient.
func jointCauses(sessions []Conversation, stable map[string]Cause) map[string]Cause {
	pairs := make(map[string]Cause)
	if len(stable) < 2 {
		return pairs
	}
	type key struct{ signature, location string }
	records := make(map[key][]string)
	for id, c := range stable {
		if c.Signature != "" && c.ProblemID == id {
			k := key{c.Signature, c.Location}
			records[k] = append(records[k], id)
		}
	}
	for _, c := range sessions {
		if c.Role != "verdict" || c.Discarded || c.Finish == nil || c.Finish.Status != guide.StatusDone {
			continue
		}
		for _, cause := range c.Causes {
			id := cause.ProblemID
			if stable[id] != cause {
				continue
			}
			ids := records[key{cause.Signature, cause.Location}]
			if len(ids) != 2 {
				continue
			}
			peer := ids[0]
			if peer == id {
				peer = ids[1]
			}
			if slices.Contains(c.Share, id) && slices.Contains(c.Share, peer) && slices.Contains(c.Causes, stable[peer]) {
				pairs[id] = stable[peer]
			}
		}
	}
	return pairs
}

func (note ReviewedClaim) sameCorrection(issue ReviewedClaim, location string) bool {
	if issue.Standing.Item != "error" || note.FromQA || issue.FromQA ||
		note.Standing.Verdict != guide.VerdictByCode || issue.Standing.Verdict != guide.VerdictByCode ||
		note.Standing.Severity != issue.Standing.Severity || note.Standing.Occurs != issue.Standing.Occurs ||
		strings.TrimSpace(note.BrokenPromise) == "" || note.BrokenPromise != issue.BrokenPromise ||
		strings.TrimSpace(note.UserHarm) == "" || note.UserHarm != issue.UserHarm {
		return false
	}
	return note.cites(location) && issue.cites(location)
}

func (c ReviewedClaim) cites(location string) bool {
	at, ok := guide.ParsePlace(location)
	if !ok || at.Start <= 0 || at.Start != at.End || DocumentPath(at.Path) {
		return false
	}
	includes := func(span guide.Place) bool {
		return span.Path == at.Path && span.Start <= at.Start && at.Start <= span.End
	}
	return slices.ContainsFunc(c.Lines, includes)
}

// CodeRepresentatives can attach corroborating suggestions to the issue they
// describe. This is not used to establish usage, or to bridge QA results.
func CodeRepresentatives(sessions []Conversation, claims map[string]ReviewedClaim, stable map[string]Cause) map[string]string {
	return representatives(sessions, claims, MatchingSuggestions(sessions, stable, claims), nil)
}

// Representatives intersects two independent partitions. There is no
// transitive merge through a third, ambiguous claim. A split vote keeps
// each claim and takes precedence over a matching phrase in a smaller batch.
// A changed or missing judgment can invalidate the entire original match.
func Representatives(sessions []Conversation, claims map[string]ReviewedClaim) map[string]string {
	return representatives(sessions, claims, nil, nil)
}

func representatives(sessions []Conversation, claims map[string]ReviewedClaim, suggestions map[string]string, pending map[string]reproducedPair) map[string]string {
	type vote struct{ effect, remedy int }
	exactPair := map[int]bool{}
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
			if len(suggestions) > 0 && len(group) == 2 {
				exactPair[groupIndex] = true
			}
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
		// Resolve the reproduced errors on their own merits. Disagreement
		// about an optional suggestion must not split an agreed error pair.
		if _, ok := pending[id]; ok {
			continue
		}
		result[id] = id
		if v.effect > 0 && v.remedy > 0 {
			groups[v] = append(groups[v], id)
		}
	}
	for v, ids := range groups {
		if len(ids) == 2 && exactPair[v.effect] && exactPair[v.remedy] {
			if suggestions[ids[0]] == ids[1] {
				result[ids[0]] = ids[1]
				continue
			}
			if suggestions[ids[1]] == ids[0] {
				result[ids[1]] = ids[0]
				continue
			}
		}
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

// Only a claim explicitly left open and first proved by its own trial is
// new evidence. A missing judgment, an earlier match or even a split vote
// must not be treated as a deferral.
func (r comparisonRound) firstReproductions(claims map[string]ReviewedClaim) map[string]bool {
	fresh := make(map[string]bool)
	for id, verdict := range r.verdicts {
		c := claims[id]
		if c.FromQA || c.Standing.Item != "error" || c.Standing.Verdict != guide.VerdictReproduced {
			continue
		}
		fresh[id] = verdict.Str("verdict") == guide.VerdictUnconfirmed
	}
	for _, c := range r.sessions {
		if c.Role == ByEffect || c.Role == ByRemedy {
			for _, id := range c.Share {
				delete(fresh, id)
			}
		}
		for _, cause := range c.Causes {
			delete(fresh, cause.ProblemID)
		}
	}
	return fresh
}

// A QA observation can extend a single accepted group. It cannot act as
// a bridge between earlier decisions, or detach an individual member from
// its group. Recheck the shared implementation line across every member.
func TrialRepresentatives[T ~map[string]any](first map[string]string, initial, sessions []Conversation, claims map[string]ReviewedClaim, before, after []T) map[string]string {
	notes := TrialSuggestions(first, initial, sessions, claims)
	later := representatives(sessions, claims, nil, notes)
	if len(later) == 0 {
		return first
	}
	result := maps.Clone(first)
	if result == nil {
		result = map[string]string{}
	}
	prior := aliases(first)
	groups := map[string][]string{}
	for id, head := range later {
		if claims[id].FromQA {
			result[id] = id
		}
		groups[head] = append(groups[head], id)
	}
	early := comparisonRound{initial, verdictIndex(before)}
	late := comparisonRound{sessions, verdictIndex(after)}
	deferred := early.firstReproductions(claims)
	for _, ids := range groups {
		if len(ids) < 2 {
			continue
		}
		// Both readers must have directly grouped the deferred claim with
		// a separately reproduced QA finding. A code opinion is insufficient.
		reproduced := slices.ContainsFunc(ids, func(id string) bool {
			return claims[id].FromQA && claims[id].Standing.Verdict == guide.VerdictReproduced
		})
		existing := ""
		conflict := false
		for _, id := range ids {
			if claims[id].FromQA || reproduced && deferred[id] && first[id] == "" {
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
		} else if reproduced && reconfirmedGroup(ids, first, prior, claims, early, late) {
			joinClaims(result, ids, claims)
		}
	}
	// A second exact match can stand on its own without a new QA finding.
	// Never infer a smaller match by subtracting the uncertain peers from
	// an earlier vote or by intersecting two different later groups.
	for _, ids := range early.remaining(first, prior, claims, late.verdicts) {
		if agreedGroup(ids, sessions) {
			joinClaims(result, ids, claims)
		}
	}
	for note, pair := range notes {
		if head := result[pair.issue]; head != "" && result[pair.trial] == head && agreedGroup([]string{note, pair.issue, pair.trial}, sessions) {
			result[note] = head
		}
	}
	return result
}
