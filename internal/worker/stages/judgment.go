package stages

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

func (a *attempt) judge(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner, shares []guide.Share, over []guide.Entry) outcome {
	jobs := judgingReaders(st, a.before, shares, a.planReview().judges, min(4, a.limits.Batch))
	if len(jobs) == 0 {
		return a.nothing(st, f)
	}
	a.disputeNotes(st, jobs)
	replies := a.readers(ctx, st, f, runner, jobs)
	out := a.settleJudgments(ctx, st, f, runner, shares, over, replies)
	a.checkTrialDecisions(&out, st.Each[0], shares)
	a.compareJudgments(ctx, st, runner, &out)
	a.checkUse(ctx, st, runner, &out)
	return out
}

func (a *attempt) disputeNotes(st *guide.Stage, jobs []reader) {
	for i, job := range jobs {
		for _, part := range job.shares {
			for _, p := range part[st.Each[0]] {
				id := p.Str("id")
				for _, t := range a.initial.observations(id) {
					jobs[i].instructions = append(jobs[i].instructions, "실행 관측 · "+jsonLine(t))
				}
				for _, note := range a.disputes[id] {
					jobs[i].instructions = append(jobs[i].instructions, fmt.Sprintf("판단이 엇갈린 문제 %s · %s", id, note))
				}
			}
		}
	}
}

func (a *attempt) settleJudgments(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner, shares []guide.Share, over []guide.Entry, replies []submission) outcome {
	m := a.newMerge(st, f, replies)
	done := map[string]bool{}
	eachSubmission(replies, listVerdicts, func(_ int, v guide.Entry) {
		id := v.Str("problem_id")
		if !done[id] && m.put(listVerdicts, v) {
			done[id] = true
		}
	})
	// A challenged exclusion has already been checked in a separate
	// session. Never open another debate about the same evidence.
	reviewed := map[string]bool{}
	recovering := false
	for _, s := range replies {
		if s.reason == nodeRecovery {
			recovering = true
		}
		for _, t := range s.talks {
			if t.Role == "verify" {
				for _, id := range t.Share {
					reviewed[id] = true
				}
			}
		}
	}
	primary := map[string]guide.Entry{}
	for _, v := range m.book.Lists()[listVerdicts] {
		primary[v.Str("problem_id")] = v
	}
	var follow []guide.Share
	for _, share := range shares {
		for _, p := range share[st.Each[0]] {
			id := p.Str("id")
			v := primary[id]
			if v == nil || reviewed[id] || excludesProblem(v.Str("verdict")) {
				continue
			}
			high := slices.Contains([]string{"critical", "high"}, p.Str("severity")) || slices.Contains([]string{"critical", "high"}, v.Str("severity"))
			if len(a.disputes[id]) > 0 || high && v.Str("verdict") == guide.VerdictUnconfirmed {
				follow = append(follow, guide.Share{st.Each[0]: {p}})
			}
		}
	}
	reconsidered := map[string]guide.Entry{}
	if len(follow) > 0 && ctx.Err() == nil && !recovering && time.Until(a.judgmentDeadline()) > shortestMessage {
		more := judgingReaders(st, a.before, follow, a.planReview().judges, min(4, a.limits.Batch))
		for i := range more {
			more[i].role = "referee"
		}
		a.disputeNotes(st, more)
		checks := a.readers(ctx, st, f, runner, more)
		replies = append(replies, checks...)
		for _, check := range checks {
			check.collectOpinions(reconsidered)
		}
	}
	for _, s := range follow {
		id := s[st.Each[0]][0].Str("id")
		v := reconsidered[id]
		if v == nil {
			m.omitted++
		}
		m.put(listVerdicts, settleChallenge(primary[id], v))
	}
	// Leave a visible, inconclusive result for every unreachable case.
	// A previous decision keeps its own evidence until reviewed again.
	pending := func(e guide.Entry, why string) {
		id := e.Str("id")
		if done[id] || a.earlier.problem(id) != nil {
			return
		}
		m.put(listVerdicts, guide.Entry{"problem_id": id, "verdict": guide.VerdictUnconfirmed, "occurs": e.Str("occurs"), "reason": why})
		m.omitted++
	}
	for _, share := range shares {
		for _, p := range share[st.Each[0]] {
			pending(p, "담당자가 판정 근거를 남기지 못했다")
		}
	}
	for _, p := range over {
		pending(p, "검토 가능한 범위를 넘었다")
	}
	return a.joinReaders(st, f, replies, m.book.Lists(), m.omitted)
}

// A reader can return several batches. Keep each accepted, individually
// checked opinion, including a stated uncertainty, even when the reader
// cannot finish another case. Never infer a decision from its share alone.
func (s submission) finishedShares(role string) map[string]string {
	finished := map[string]string{}
	for _, c := range s.talks {
		if c.Role != role || c.Discarded || c.Ended != "" || c.Records == 0 || c.Finish == nil ||
			(c.Finish.Status != guide.StatusDone && c.Finish.Status != guide.StatusPartial) {
			continue
		}
		for _, id := range c.Share {
			finished[id] = c.Finish.Status
		}
	}
	return finished
}

func (s submission) collectOpinions(dst map[string]guide.Entry) {
	finished := s.finishedShares("referee")
	for _, v := range s.lists[listVerdicts] {
		if id := v.Str("problem_id"); finished[id] != "" && !excludesProblem(v.Str("verdict")) {
			dst[id] = v
		}
	}
}

func settleChallenge(first, other guide.Entry) guide.Entry {
	add := "다른 검토를 마치지 못해 이견이 남았다"
	if other != nil {
		add = other.Str("reason")
	}
	out := reconcileOpinions(first, other)
	out["reason"] = fmt.Sprintf("첫 판단 · %s / 독립 검토 · %s", short(first.Str("reason"), 1200), short(add, 1200))
	return out
}

// The referee and the usage reader apply the same rules to the decision
// and its evidence. Each caller identifies its own contribution to the text.
func reconcileOpinions(first, other guide.Entry) guide.Entry {
	out := maps.Clone(first)
	positive := func(e guide.Entry) bool {
		return e.Str("verdict") == guide.VerdictReproduced || e.Str("verdict") == guide.VerdictByCode
	}
	switch {
	case positive(other):
		if !positive(first) {
			out = maps.Clone(other)
		} else {
			unionFields(out, other, "locations", "evidence")
		}
	default:
		out["verdict"] = guide.VerdictUnconfirmed
		delete(out, "broken_promise")
		delete(out, "user_harm")
		if other != nil {
			unionFields(out, other, "locations", "evidence")
		}
	}
	return out
}
