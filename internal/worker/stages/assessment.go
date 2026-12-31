package stages

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// The first judgment is a sealed input. QA may contribute observations
// about it, never edit it in place or reopen every case indiscriminately.
type assessment struct {
	first           outcome
	original        map[string]bool
	requests        []trialRequest
	trials          []stagedoc.Trial
	causes          map[string]stagedoc.Cause
	representatives map[string]string
}

type trialRequest struct {
	Item    string      `json:"checklist_id"`
	Stage   string      `json:"stage"`
	Problem guide.Entry `json:"problem"`
	Basis   string      `json:"reason"`
}

// A present key with an empty stage requests automatic routing. Additional
// coverage selected by the platform is not a requirement of the reviewer.
func requestedTrials(talks []stagedoc.Conversation) map[string]string {
	stages := map[string]string{}
	for _, c := range talks {
		if c.Discarded || c.Finish == nil {
			continue
		}
		for _, id := range c.NeedsTrial {
			stages[id] = c.TrialStages[id]
		}
	}
	return stages
}

// A repeat after a failed control can still supply a valid comparison.
// Keep contradictory observations distinct from missing evidence.
func trialResults(p guide.Entry, observations []stagedoc.Trial) (matched, differed bool) {
	for _, t := range observations {
		if t.ProblemID != p.Str("id") || !t.Observed() || t.Condition != normalized(p.Str("condition")) || t.ControlActual != t.ControlExpected {
			continue
		}
		if t.Actual == t.Expected {
			matched = true
		} else {
			differed = true
		}
	}
	return matched, differed
}

// Resolve conflicts before comparing causes or asking another reader to
// confirm a usage path. A passing experiment is not proof of an exclusion.
func (a *attempt) checkTrialDecisions(out *outcome, subject string, shares []guide.Share) {
	talks := out.talks
	if a.initial != nil {
		talks = a.initial.first.talks
	}
	requested := requestedTrials(talks)
	problems := map[string]guide.Entry{}
	for _, share := range shares {
		for _, p := range share[subject] {
			problems[p.Str("id")] = p
		}
	}
	for i, v := range out.lists[listVerdicts] {
		id := v.Str("problem_id")
		p := problems[id]
		s := guide.Stand(p, v)
		if p == nil || !s.Confirmed() || s.Item == guide.ItemImprovement {
			continue
		}
		_, required := requested[id]
		observations := a.initial.observations(id)
		matched, differed := trialResults(p, observations)
		var why string
		switch {
		case matched && differed:
			why = "같은 조건에서 실행 결과가 엇갈렸다"
		case matched:
			why = "문제 조건과 정상 대조가 모두 기대대로 동작해 코드 판단과 일치하지 않는다"
		case required && !differed && len(observations) > 0:
			why = "정상 대조가 성립하지 않아 요청한 실행으로는 문제를 확인하지 못했다"
		case required && !differed:
			why = "이 조건의 판정에는 정상 입력과의 실행 대조가 필요하다"
		default:
			continue
		}
		held := maps.Clone(v)
		held["verdict"] = guide.VerdictUnconfirmed
		held["reason"] = why + ". 검토 의견 · " + short(v.Str("reason"), 1200)
		delete(held, "broken_promise")
		delete(held, "user_harm")
		out.lists[listVerdicts][i] = held
	}
}

func (a *attempt) assess(out outcome) *assessment {
	h := &assessment{first: out, original: map[string]bool{}}
	decisions := map[string]guide.Entry{}
	for _, v := range out.lists[listVerdicts] {
		decisions[v.Str("problem_id")] = v
	}
	h.causes = stagedoc.AcceptedCauses(out.talks)
	h.representatives = stagedoc.CodeRepresentatives(out.talks, a.reviewedClaims(out.lists[listVerdicts]), h.causes)
	stages := requestedTrials(out.talks)
	checks := a.before.List("checklist.items")
	seen := map[string]bool{}
	for _, e := range a.guide.JudgmentCandidates(a.before) {
		id := e.Str("id")
		h.original[id] = true
		v := decisions[id]
		s := guide.Stand(e, v)
		if excludesProblem(s.Verdict) || s.Item == guide.ItemImprovement {
			continue
		}
		high := s.Severity == "high" || s.Severity == "critical"
		if _, requested := stages[id]; len(a.disputes[id]) == 0 && !requested && !high && s.Verdict != guide.VerdictUnconfirmed {
			continue
		}
		if head, compared := h.representatives[id]; compared {
			if seen[head] {
				continue
			}
			seen[head] = true
		} else if c := h.causes[id]; c.Signature != "" && s.Confirmed() && c.Within(e.Strs("locations")) && c.Within(v.Strs("locations")) {
			key := inputHash(c.Signature, c.Location, s.Severity, s.Occurs, s.Item)
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		item := targetOf(e, checks)
		phase := trialStage(a.before, stages[id], item)
		h.requests = append(h.requests, trialRequest{Item: item.Str("id"), Stage: phase, Problem: e, Basis: short(v.Str("reason"), 700)})
	}
	return h
}

// A request for a service exercise cannot make an inapplicable load
// test applicable. A library can still have a local regression test.
func trialStage(before *guide.Result, want string, item guide.Entry) string {
	if executionStage(want) {
		if ok, known := before.Applies(want); ok || !known && want != "load" {
			return want
		}
	}
	if item.Str("kind") == "screen" {
		if app, known := before.Applies("app"); app || !known {
			return "app"
		}
	}
	return "test"
}

// A single declaration often handles more than one operation. Prefer the
// explicit item, then the cited implementation and matching operation.
// This is an assignment hint only. It never merges claims.
func targetOf(p guide.Entry, items []guide.Entry) guide.Entry {
	var best guide.Entry
	score := 0
	words := strings.Split(p.Str("id"), "-")
	for _, e := range items {
		if p.Str("checklist_id") == e.Str("id") {
			return e
		}
		at, ok := guide.ParsePlace(e.Str("location"))
		if !ok {
			continue
		}
		for _, v := range p.Strs("locations") {
			l, ok := guide.ParsePlace(v)
			if !ok || l.Path != at.Path {
				continue
			}
			fit := 1
			if !stagedoc.DocumentPath(l.Path) {
				fit += 100
			}
			if l.Start <= at.End && at.Start <= l.End {
				fit += 20
			}
			for _, token := range uniqueStrings(strings.Split(e.Str("id"), "-")) {
				if len(token) >= 2 && slices.Contains(words, token) {
					fit++
				}
			}
			if fit > score {
				best, score = e, fit
			}
		}
	}
	return best
}

func (o *outcome) incompleteTrial(reason string) {
	if o.Status == guide.StatusDone || o.Status == guide.StatusPartial {
		o.Status, o.Why = guide.StatusPartial, guide.WhyIncomplete
		o.Reason = strings.TrimSpace(strings.Join([]string{o.Reason, reason}, " "))
	}
}

func (h *assessment) complete(stage string, out *outcome) {
	left := map[string]bool{}
	for _, q := range h.requests {
		if q.Stage == stage {
			left[q.Problem.Str("id")] = true
		}
	}
	for _, c := range out.talks {
		for _, t := range c.Trials {
			if t.Observed() && t.ControlActual == t.ControlExpected {
				delete(left, t.ProblemID)
			} else {
				left[t.ProblemID] = true
			}
		}
	}
	if len(left) > 0 {
		out.incompleteTrial(fmt.Sprintf("정상 대조까지 확인하지 못한 실행 조건 %d건", len(left)))
	}
}

func dropUnsaved(sessions []stagedoc.Conversation, commands []stagedoc.Command) bool {
	saved := map[string]bool{}
	for _, c := range commands {
		saved[c.ID] = c.Output != nil && !c.Output.Cut && c.Output.SavedBytes > 0 && c.Output.NotSaved == ""
	}
	lost := false
	for index, c := range sessions {
		kept := c.Trials[:0]
		for i, t := range c.Trials {
			if t.Observed() && (!saved[t.Normal] || !saved[t.Experiment]) {
				lost = true
				// A missing control cannot establish a failed control in
				// the stored document. A later identical plan still has its
				// own timestamp and its own independently saved commands.
				if slices.ContainsFunc(c.Trials[i+1:], func(next stagedoc.Trial) bool {
					return next.ProblemID == t.ProblemID && next.Condition == t.Condition && next.Expected == t.Expected &&
						next.Control == t.Control && next.ControlExpected == t.ControlExpected
				}) {
					continue
				}
				t.Normal, t.ControlActual, t.Experiment, t.Actual = "", "", "", ""
			}
			kept = append(kept, t)
		}
		sessions[index].Trials = kept
	}
	return lost
}

func (h *assessment) collect(out outcome) {
	for _, c := range out.talks {
		if !c.Discarded {
			h.trials = append(h.trials, c.Trials...)
		}
	}
}

func (h *assessment) work(st *guide.Stage, share guide.Share, f facts, batch int, unlinked map[string]int) (facts, map[string]guide.Entry) {
	if h == nil || !executionStage(st.ID) {
		return f, nil
	}
	assigned := map[string]guide.Entry{}
	var lines []string
	for _, q := range h.requests {
		if q.Stage != st.ID || q.Item == "" && unlinked[q.Problem.Str("id")] != batch {
			continue
		}
		if q.Item != "" && share != nil && !slices.ContainsFunc(share["checklist.items"], func(item guide.Entry) bool { return item.Str("id") == q.Item }) {
			continue
		}
		assigned[q.Problem.Str("id")] = q.Problem
		lines = append(lines, jsonLine(q))
	}
	f.Sections = slices.Clone(f.Sections)
	if len(lines) > 0 {
		f.Sections = append([]section{{Title: "실행으로 대조할 조건과 연결할 문제", Lines: lines}}, f.Sections...)
	}
	return f, assigned
}

// Select targeted additional tests. Without a previous hypothesis,
// sample entry points in different files for independent discovery.
func (h *assessment) additional(before *guide.Result, limit int) ([]guide.Share, []guide.Entry) {
	limit = max(1, limit)
	var selected, rest []guide.Entry
	requested := map[string]int{}
	volume := 0
	for _, q := range h.requests {
		if q.Stage == "test" {
			if q.Item == "" {
				volume++
			} else {
				requested[q.Item]++
			}
		}
	}
	paths := map[string]bool{}
	for _, item := range before.List("checklist.items") {
		path := pathOf(item.Str("location"))
		if requested[item.Str("id")] > 0 || len(requested) == 0 && !paths[path] && len(selected) < limit {
			selected = append(selected, item)
			volume += min(limit, requested[item.Str("id")])
			paths[path] = true
		} else {
			rest = append(rest, item)
		}
	}
	// One item can require several independent experiments, each with
	// its own control. Keep an item whole, even if it alone exceeds the
	// target. Leave enough items for batches carrying unlinked requests.
	wanted := min(len(selected), (volume+limit-1)/limit)
	var shares []guide.Share
	for len(selected) > 0 {
		count, weight := 1, requested[selected[0].Str("id")]
		reserve := max(0, wanted-len(shares)-1)
		for count < min(limit, len(selected)-reserve) {
			next := requested[selected[count].Str("id")]
			if weight+next > limit {
				break
			}
			weight += next
			count++
		}
		shares = append(shares, guide.Share{"checklist.items": selected[:count:count]})
		selected = selected[count:]
	}
	return shares, rest
}

func (h *assessment) observations(id string) []stagedoc.Trial {
	if h == nil {
		return nil
	}
	var out []stagedoc.Trial
	for _, trial := range h.trials {
		if trial.ProblemID == id && trial.Observed() {
			out = append(out, trial)
		}
	}
	return out
}

// The post-QA pass receives only new findings or requested issues with
// freshly observed evidence. Stable decisions retain their original text.
func (a *attempt) afterTrials(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner) outcome {
	h := a.initial
	var changed []guide.Entry
	for _, p := range a.guide.JudgmentCandidates(a.before) {
		id := p.Str("id")
		if !h.original[id] || len(h.observations(id)) > 0 {
			changed = append(changed, p)
		}
	}
	base := h.first
	base.first = len(a.evidence.commands())
	base.begun, base.talks, base.stopped = nil, nil, nil
	base.turns = nil
	if len(changed) == 0 {
		return base
	}
	other := *a
	other.before = judgingScope(a.before, changed)
	other.disputes = maps.Clone(a.disputes)
	// These objections already had a referee. Do not repeat that same
	// conversation unless the newly reported evidence remains inconclusive.
	for _, p := range changed {
		delete(other.disputes, p.Str("id"))
	}
	post := other.decide(ctx, st, f, runner)
	h.causes = stagedoc.AcceptedCauses(h.first.talks, post.talks)
	if other.halted != "" {
		a.halted = other.halted
	}
	if other.answered {
		a.answered = true
	}
	m := a.newMerge(st, f, nil)
	seen := map[string]guide.Entry{}
	for _, v := range base.lists[listVerdicts] {
		seen[v.Str("problem_id")] = v
		m.put(listVerdicts, v)
	}
	done := map[string]bool{}
	for _, v := range post.lists[listVerdicts] {
		id := v.Str("problem_id")
		if old := seen[id]; old != nil {
			v = maps.Clone(v)
			v["reason"] = "코드 검토 · " + short(old.Str("reason"), 1000) + " / 실행 뒤 판정 · " + short(v.Str("reason"), 1400)
		}
		if m.put(listVerdicts, v) {
			done[id] = true
		}
	}
	for _, p := range changed {
		id := p.Str("id")
		if done[id] || a.earlier.problem(id) != nil {
			continue
		}
		why := "실행 뒤 근거를 판정하지 못했다"
		if v := seen[id]; v != nil {
			why += ". 앞선 의견 · " + short(v.Str("reason"), 1000)
		}
		m.put(listVerdicts, guide.Entry{"problem_id": id, "occurs": p.Str("occurs"), "verdict": guide.VerdictUnconfirmed, "reason": why})
		m.omitted++
	}
	post.lists = m.book.Lists()
	claims := a.reviewedClaims(post.lists[listVerdicts])
	first := stagedoc.CodeRepresentatives(h.first.talks, claims, h.causes)
	a.requestAgreement(ctx, st, runner, &post, a.trialComparisons(first, claims, post.talks))
	h.representatives = stagedoc.TrialRepresentatives(first, h.first.talks, post.talks, claims,
		h.first.lists[listVerdicts], post.lists[listVerdicts])
	post.limitations = uniqueStrings(append(slices.Clone(base.limitations), post.limitations...))
	var gaps []string
	for _, r := range []outcome{base, post} {
		if r.Status == guide.StatusPartial || r.Status == guide.StatusNotDone {
			if r.Reason != "" {
				gaps = append(gaps, r.Reason)
			}
		}
	}
	if m.omitted > 0 {
		gaps = append(gaps, "실행 결과 일부를 판정하지 못했다")
	}
	if len(gaps) > 0 && len(post.lists[listVerdicts]) > 0 {
		post.Status, post.Why, post.Reason = guide.StatusPartial, guide.WhyIncomplete, strings.Join(uniqueStrings(gaps), ". ")
		post.Unblock, post.condition = "", ""
	}
	return post
}
