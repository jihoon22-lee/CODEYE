package stages

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

type article struct {
	card     guide.Entry
	standing guide.Standing
}

// A publication assignment contains only evidence that survived judgment.
// Neither the editor nor the detail writers get the project or a tool log.
func (a *attempt) articles() []guide.Entry {
	decisions := map[string]guide.Entry{}
	for _, v := range a.before.List("recheck.verdicts") {
		decisions[v.Str("problem_id")] = v
	}
	var list []article
	grouped := map[string]bool{}
	add := func(p, prior guide.Entry) {
		id := p.Str("id")
		v := decisions[id]
		if v == nil {
			v = prior
		}
		s := guide.Stand(p, v)
		if !s.Confirmed() || a.change.outside(p) {
			return
		}
		var source string
		for _, location := range slices.Concat(v.Strs("locations"), p.Strs("locations")) {
			if _, ok := guide.ParsePlace(location); ok {
				source = location
				break
			}
		}
		if source == "" {
			for _, c := range slices.Concat(v.Strs("evidence"), p.Strs("evidence")) {
				if cmd, ok := a.evidence.command(c); ok && (cmd.Ready || cmd.Finished()) {
					source = c
					break
				}
			}
		}
		if source == "" {
			return
		}
		// The builder still decides which records belong together. Avoid
		// commissioning duplicate prose only for an exact confirmed cause.
		if a.initial != nil && prior == nil && s.Item != guide.ItemImprovement {
			if head, compared := a.initial.representatives[id]; compared {
				if id != head {
					return
				}
			} else if c := a.initial.causes[id]; c.Signature != "" && c.Within(p.Strs("locations")) && c.Within(v.Strs("locations")) {
				key := inputHash(c.Signature, c.Location, s.Severity, s.Occurs, s.Item)
				if grouped[key] {
					return
				}
				grouped[key] = true
			}
		}
		row := guide.Entry{"id": id, "source": source, "title": short(p.Str("title"), 180),
			"condition": short(p.Str("condition"), 360), "impact": short(p.Str("impact"), 400),
			"action": short(p.Str("fix"), 400), "expected": short(v.Str("broken_promise"), 260),
			"user": short(v.Str("user_harm"), 260), "basis": short(v.Str("reason"), 480),
			"result": s.Verdict, "severity": s.Severity, "category": s.Item}
		for _, t := range a.initial.observations(id) {
			if t.Supports(id, v.Strs("evidence")) {
				row["comparison"] = guide.Entry{"expected": t.Expected, "observed": t.Actual, "control": t.Control, "control_result": t.ControlActual}
				break
			}
		}
		list = append(list, article{card: row, standing: s})
	}
	for _, e := range a.guide.Problems(a.before) {
		add(e, nil)
	}
	for _, e := range a.before.Earlier.Problems {
		if !e.Hidden {
			add(e.Entry, e.Verdict)
		}
	}
	slices.SortStableFunc(list, func(x, y article) int {
		return cmp.Or(x.standing.Compare(y.standing), strings.Compare(x.card.Str("id"), y.card.Str("id")))
	})
	var rows []guide.Entry
	for _, record := range list {
		rows = append(rows, record.card)
	}
	return rows
}

func writerCount(cards []guide.Entry) int {
	var size int
	paths := map[string]bool{}
	for _, card := range cards {
		size += len(jsonLine(card))
		paths[pathOf(card.Str("source"))] = true
	}
	switch {
	case len(cards) > 16 || size > 34000 || len(paths) > 10:
		return 2
	case len(cards) > 8 || size > 17000 || len(paths) > 6:
		return 1
	default:
		return 0
	}
}

func writerJobs(cards []guide.Entry, authors int) []reader {
	if len(cards) == 0 || authors < 1 {
		return nil
	}
	rows := slices.Clone(cards)
	slices.SortStableFunc(rows, func(x, y guide.Entry) int { return strings.Compare(pathOf(x.Str("source")), pathOf(y.Str("source"))) })
	count := min(authors, len(rows))
	jobs := make([]reader, count)
	for i := range count {
		jobs[i].role = "writer"
		for part := range slices.Chunk(rows[i*len(rows)/count:(i+1)*len(rows)/count], 5) {
			jobs[i].shares = append(jobs[i].shares, guide.Share{detailAssignments: part})
		}
	}
	return jobs
}

func (a *attempt) compose(ctx context.Context, st *guide.Stage, runner executor.Runner) outcome {
	cards := a.articles()
	return a.editReport(ctx, st, runner, cards, writerCount(cards))
}

// A lead with no confirmed cases still needs the subject of the review.
// Supply functional descriptions and outstanding checks, never the text
// of rejected claims, a checkout path, or a transcript of the run.
func editorialScope(f *facts, before *guide.Result) {
	var areas, remaining []string
	seen := make(map[string]bool)
	for _, id := range []string{"environment", "structure"} {
		entry := before.Stages[id]
		if entry == nil || entry.Status != guide.StatusDone && entry.Status != guide.StatusPartial {
			continue
		}
		list := "components"
		if id == "structure" {
			list = "modules"
		}
		for _, e := range entry.Lists[list] {
			if role := short(e.Str("role"), 320); role != "" && !seen[role] {
				areas = append(areas, jsonLine(guide.Entry{"role": role}))
				seen[role] = true
			}
		}
		if len(areas) > 0 {
			break
		}
	}
	for _, id := range []string{"build", "static_analysis", "code_review", "conformance", "test", "app", "load", "recheck"} {
		entry := before.Stages[id]
		if entry == nil || entry.Status != guide.StatusPartial && entry.Status != guide.StatusNotDone {
			continue
		}
		if note := short(entry.Unblock, 280); note != "" {
			remaining = append(remaining, jsonLine(guide.Entry{"stage": id, "next": note}))
		}
	}
	f.add("분석 대상의 역할 · 확인한 동작과 구분한다", areas...)
	f.add("확인하지 못한 범위를 다시 볼 조건", remaining...)
}

// Writer sessions release their seats before the editor joins. A slow
// author cannot spend the time reserved for the final overview.
func (a *attempt) editReport(ctx context.Context, st *guide.Stage, runner executor.Runner, cards []guide.Entry, authors int) outcome {
	var replies []submission
	work := guide.Share{}
	var f facts
	var coverage []string
	for _, s := range a.guide.Sequence() {
		if r := a.before.Stages[s.ID]; r != nil {
			coverage = append(coverage, jsonLine(guide.Entry{"stage": s.ID, "status": r.Status, "limitations": short(r.Reason, 400)}))
		}
	}
	f.add("확인 범위와 한계", coverage...)
	if authors > 0 {
		group := *a
		group.deadline = group.deadline.Add(-min(a.limits.closing(), max(0, time.Until(a.deadline)/3)))
		replies = group.readers(ctx, st, f, runner, writerJobs(cards, authors))
		drafts := map[string]stagedoc.Note{}
		for _, r := range replies {
			if r.reason == nodeRecovery {
				return a.editorialResult(st, replies, cards)
			}
			for _, t := range r.talks {
				if e := t.Editorial; e != nil {
					for _, n := range e.Notes {
						drafts[n.ProblemID] = n
					}
				}
			}
		}
		// Send concise headlines and the real anchors. Coverage of all
		// important issues is constructed by the report builder.
		for _, p := range cards {
			id := p.Str("id")
			n, ok := drafts[id]
			if !ok && len(work[detailAssignments]) < 3 {
				work[detailAssignments] = append(work[detailAssignments], p)
			} else if len(work[leadSources]) < 16 {
				work[leadSources] = append(work[leadSources], guide.Entry{"id": id, "source": p.Str("source"), "title": p.Str("title"), "user": p.Str("user"), "action": p.Str("action"), "heading": n.Heading, "impact": n.Impact})
			}
		}
	} else if len(cards) > 0 {
		work[detailAssignments] = cards
	}
	if ctx.Err() == nil {
		editorialScope(&f, a.before)
		jobs := []reader{{role: "editor", shares: []guide.Share{work}}}
		replies = append(replies, a.readers(ctx, st, f, runner, jobs)...)
	}
	return a.editorialResult(st, replies, cards)
}

func (a *attempt) editorialResult(st *guide.Stage, replies []submission, cards []guide.Entry) outcome {
	out := outcome{status: domain.TaskSucceeded, first: len(a.evidence.commands()), lists: map[string][]guide.Entry{"texts": {}, "priorities": {}}}
	out.Status, out.Why = guide.StatusDone, guide.WhyModel
	ready := map[string]bool{}
	incomplete := false
	var lead *stagedoc.Lead
	for _, r := range replies {
		if r.reason == nodeRecovery {
			out.status, out.reason, a.halted = domain.TaskFailed, nodeRecovery, ReasonStopped
		}
		out.stopped = append(out.stopped, r.stopped...)
		out.limitations = uniqueStrings(append(out.limitations, r.limitations...))
		for _, c := range r.talks {
			c.Number = len(out.talks) + 1
			out.talks = append(out.talks, c)
			out.begun = append(out.begun, out.first)
			if c.Editorial == nil {
				continue
			}
			if c.Finish == nil || c.Finish.Status != guide.StatusDone {
				incomplete = true
			}
			for _, note := range c.Editorial.Notes {
				ready[note.ProblemID] = true
			}
			if c.Role == "editor" {
				lead = c.Editorial.Lead
			}
		}
	}
	if lead != nil {
		out.lists["texts"] = []guide.Entry{{"item": "overview", "text": lead.Body}}
	}
	if lead == nil || len(ready) < len(cards) || incomplete {
		out.Status, out.Why = guide.StatusPartial, guide.WhyIncomplete
		out.Reason = "전체 소견 또는 상세 설명의 편집을 마치지 못했다"
		if missing := len(cards) - len(ready); missing > 0 {
			out.Reason += fmt.Sprintf(". 상세 항목 %d건은 분석 기록으로 표시한다", missing)
		}
		if lead == nil && len(ready) == 0 {
			out.Status, out.Why = guide.StatusNotDone, guide.WhyNoRecords
			out.Unblock = "편집에 사용할 모델 연결과 남은 시간을 확인한다"
		}
	}
	return out
}
