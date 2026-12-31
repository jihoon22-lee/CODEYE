package stages

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// Only new confirmed claims with independently cited implementation
// lines may be compared. A carried finding keeps its existing identity.
func (a *attempt) reviewedClaims(decisions []guide.Entry) map[string]stagedoc.ReviewedClaim {
	byID := map[string]guide.Entry{}
	for _, v := range decisions {
		byID[v.Str("problem_id")] = v
	}
	claims := map[string]stagedoc.ReviewedClaim{}
	for _, p := range a.guide.Problems(a.before) {
		id := p.Str("id")
		v := byID[id]
		at := guide.Stand(p, v)
		if !at.Confirmed() || a.change.outside(p) {
			continue
		}
		lines := stagedoc.ImplementationLines(p.Strs("locations"), v.Strs("locations"))
		if len(lines) > 0 {
			claims[id] = stagedoc.ReviewedClaim{
				Standing: at, Lines: lines, FromQA: a.initial != nil && !a.initial.original[id],
				BrokenPromise: v.Str("broken_promise"), UserHarm: v.Str("user_harm"),
			}
		}
	}
	return claims
}

func citeSpans(lines []guide.Place) string {
	var citations []string
	for _, p := range lines {
		s := fmt.Sprintf("%s:%d", p.Path, p.Start)
		if p.End > p.Start {
			s += fmt.Sprintf("-%d", p.End)
		}
		citations = append(citations, s)
	}
	return strings.Join(citations, ",")
}

// Across separate assignments, overlapping confirmed claims can be compared
// even without a shared signature. Keep both readers blind to the votes.
func (a *attempt) comparisonRows(out outcome) []guide.Entry {
	batch := map[string]int{}
	for _, c := range out.talks {
		if c.Role == "verdict" && !c.Discarded && c.Finish != nil {
			for _, id := range c.Share {
				batch[id] = c.Number
			}
		}
	}
	claims := a.reviewedClaims(out.lists[listVerdicts])
	selected := map[string]bool{}
	across := false
	for id, x := range claims {
		for other, y := range claims {
			if id < other && batch[id] > 0 && batch[other] > 0 && x.Overlaps(y) {
				across = across || batch[id] != batch[other]
				selected[id], selected[other] = true, true
			}
		}
	}
	if !across {
		clear(selected)
	}
	a.includeSharedCauses(out, selected, claims)
	return a.matchRows(selected, claims)
}

// Two claims in one assignment can describe the same behavior even if
// they have different priorities. An explicit common cause, trigger, effect
// and line may request independent readings. They cannot settle a claim.
// QA and publication rebuild reviewedClaims from the actual verdicts.
func (a *attempt) includeSharedCauses(out outcome, selected map[string]bool, claims map[string]stagedoc.ReviewedClaim) {
	accepted := stagedoc.AcceptedCauses(out.talks)
	if len(accepted) < 2 {
		return
	}
	for suggestion, issue := range stagedoc.MatchingSuggestions(out.talks, accepted, claims) {
		selected[suggestion], selected[issue] = true, true
	}
	problems, decisions := map[string]guide.Entry{}, map[string]guide.Entry{}
	for _, p := range a.guide.Problems(a.before) {
		problems[p.Str("id")] = p
	}
	for _, v := range out.lists[listVerdicts] {
		decisions[v.Str("problem_id")] = v
	}
	type match struct{ location, signature, item string }
	for _, c := range out.talks {
		if c.Role != "verdict" || c.Discarded || c.Finish == nil || c.Finish.Status != guide.StatusDone || len(c.Causes) < 2 {
			continue
		}
		first := map[match]string{}
		for _, cause := range c.Causes {
			id := cause.ProblemID
			p, v := problems[id], decisions[id]
			if p == nil || cause.Signature == "" || accepted[id] != cause || !slices.Contains(c.Share, id) ||
				!cause.Within(p.Strs("locations")) || !cause.Within(v.Strs("locations")) {
				continue
			}
			at := guide.Stand(p, v)
			point, ok := guide.ParsePlace(cause.Location)
			if at.Item == guide.ItemImprovement || !ok || stagedoc.DocumentPath(point.Path) {
				continue
			}
			if _, confirmed := claims[id]; !confirmed {
				// A referee may have deferred the primary judgment to QA.
				if v.Str("verdict") != guide.VerdictUnconfirmed || a.change.outside(p) {
					continue
				}
				claims[id] = stagedoc.ReviewedClaim{Standing: at, Lines: []guide.Place{point}}
			}
			key := match{cause.Location, cause.Signature, claims[id].Standing.Item}
			if other := first[key]; other != "" && other != id {
				selected[id], selected[other] = true, true
			}
			first[key] = id
		}
	}
}

// Compare new QA claims first. Revisit a broken match only with enough
// room for every remaining peer, without the earlier votes or rankings.
func (a *attempt) trialComparisons(first map[string]string, claims map[string]stagedoc.ReviewedClaim, post outcome) []guide.Entry {
	selected := map[string]bool{}
	for id, q := range claims {
		if !q.FromQA {
			continue
		}
		for other, p := range claims {
			if id == other || (first[other] != "" && first[other] != other) || !q.Overlaps(p) {
				continue
			}
			selected[id], selected[other] = true, true
		}
	}
	rows := a.matchRows(selected, claims)
	include := func(ids []string) {
		if len(ids) == 0 {
			return
		}
		expanded := maps.Clone(selected)
		for _, id := range ids {
			expanded[id] = true
		}
		if len(expanded) == len(selected) {
			return
		}
		next := a.matchRows(expanded, claims)
		jobs := comparisonJobs(next, a.limits.PromptBytes)
		if len(jobs) > 0 && len(jobs[0].shares) == 1 && len(jobs[0].shares[0][comparisonClaims]) == len(expanded) {
			selected, rows = expanded, next
		}
	}
	early := a.initial.first
	if len(selected) > 0 {
		notes := stagedoc.TrialSuggestions(first, early.talks, post.talks, claims)
		include(slices.Collect(maps.Keys(notes)))
	}
	for _, ids := range stagedoc.RemainingClaims(first, early.talks, claims, early.lists[listVerdicts], post.lists[listVerdicts]) {
		include(ids)
	}
	return rows
}

func (a *attempt) matchRows(selected map[string]bool, claims map[string]stagedoc.ReviewedClaim) []guide.Entry {
	if len(selected) == 0 {
		return nil
	}
	var rows []guide.Entry
	for _, p := range a.guide.Problems(a.before) {
		id := p.Str("id")
		if !selected[id] {
			continue
		}
		rows = append(rows, guide.Entry{"id": id, "locations": citeSpans(claims[id].Lines), "title": p.Str("title"),
			"condition": p.Str("condition"), "impact": p.Str("impact")})
	}
	slices.SortStableFunc(rows, func(x, y guide.Entry) int {
		return cmp.Or(strings.Compare(x.Str("locations"), y.Str("locations")), strings.Compare(x.Str("id"), y.Str("id")))
	})
	return rows
}

func comparisonJobs(rows []guide.Entry, limit int) []reader {
	jobs := []reader{{role: stagedoc.ByEffect}, {role: stagedoc.ByRemedy}}
	add := func(part []guide.Entry) {
		if len(part) < 2 {
			return
		}
		for i := range jobs {
			ordered := slices.Clone(part)
			if i == 1 {
				slices.Reverse(ordered)
			}
			jobs[i].shares = append(jobs[i].shares, guide.Share{comparisonClaims: ordered})
		}
	}
	const framing = 8 << 10
	start, used := 0, framing
	for i, row := range rows {
		n := len(comparisonLine(i+1, row)) + 1
		if n+used > limit || i-start >= 100 {
			add(rows[start:i])
			start, used = i, framing
		}
		used += n
	}
	add(rows[start:])
	if len(jobs[0].shares) == 0 {
		return nil
	}
	return jobs
}

// Supplemental readers have no commands or authority to resettle the
// stage. Their receipts and any uncertain cleanup still belong to it.
func (a *attempt) appendReading(out *outcome, r submission) {
	if r.reason == nodeRecovery {
		a.halted = ReasonStopped
		out.status, out.reason = domain.TaskFailed, nodeRecovery
	}
	out.stopped = append(out.stopped, r.stopped...)
	out.limitations = uniqueStrings(append(out.limitations, r.limitations...))
	for _, c := range r.talks {
		c.Number = len(out.talks) + 1
		out.talks = append(out.talks, c)
		out.begun = append(out.begun, out.first)
	}
}

// A missing receipt, disagreement or timeout cannot remove a claim. Only
// completed annotations are incorporated into the stage document.
func (a *attempt) compareJudgments(ctx context.Context, st *guide.Stage, runner executor.Runner, out *outcome) {
	if a.currentTask == stagedoc.JudgmentTask {
		a.requestAgreement(ctx, st, runner, out, a.comparisonRows(*out))
	}
}

func (a *attempt) requestAgreement(ctx context.Context, st *guide.Stage, runner executor.Runner, out *outcome, rows []guide.Entry) {
	if out.status != domain.TaskSucceeded || a.halted != "" || ctx.Err() != nil {
		return
	}
	jobs := comparisonJobs(rows, a.limits.PromptBytes)
	if len(jobs) == 0 {
		return
	}
	received := 0
	for batch := range slices.Chunk(jobs, planReview(a.before).judges) {
		if time.Until(a.deadline) < a.limits.closing()+shortestMessage || ctx.Err() != nil || out.reason == nodeRecovery {
			break
		}
		for _, r := range a.readers(ctx, st, facts{}, runner, batch) {
			a.appendReading(out, r)
			for _, c := range r.talks {
				if c.Equivalence != nil {
					received++
				}
			}
		}
	}
	if received < 2*len(jobs[0].shares) {
		out.incompleteTrial("사용자 영향과 수정 범위를 모두 대조하지 못한 지적은 따로 남겼다")
	}
}
