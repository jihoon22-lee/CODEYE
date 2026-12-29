package stages

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

func (a *attempt) assignment(st *guide.Stage, role string) (*guide.Stage, bool) {
	common, text := a.guide.Roles["common"], a.guide.Roles[role]
	if common == "" || text == "" {
		return nil, false
	}
	copy := *st
	switch role {
	case "checks":
		copy.Text = text
	case "clauses", "journey":
		copy.Text = strings.Join([]string{st.Text, text, a.guide.Roles["requirements"]}, "\n\n")
	default:
		copy.Text = strings.Join([]string{st.Text, text}, "\n\n")
	}
	return &copy, true
}

// A round shares the frozen inputs and admission history. Each reader has
// a different session, record book and directory. Only the coordinator
// may start a command, update earlier stages or publish the combined result.
type reader struct {
	role   string
	shares []guide.Share
}
type submission struct {
	role string
	outcome
	citations *documentReader
}

func (a *attempt) readers(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner, jobs []reader) []submission {
	results := make([]submission, len(jobs))
	var group sync.WaitGroup
	for i, job := range jobs {
		group.Go(func() {
			// A failing adapter must not tear down the other readers.
			r := &results[i]
			r.role = job.role
			child := *a
			child.role, child.tell = job.role, nil
			defer func() {
				if recover() != nil {
					r.outcome = child.without(st, f, conditionOf(ReasonWorkQueue), guide.StatusNotDone)
					r.status, r.reason = domain.TaskFailed, nodeRecovery
				}
			}()
			stage, ok := child.assignment(st, job.role)
			if !ok {
				r.outcome = child.without(st, f, conditionOf(ReasonWorkQueue), guide.StatusNotDone)
				return
			}
			if st.ID == "documents" {
				r.citations = newDocumentReader(job.role, child.view)
				child.citations = r.citations
			}
			data := f
			data.Sections = slices.Clone(f.Sections)
			shares := job.shares
			if len(shares) == 0 {
				shares = []guide.Share{nil}
			}
			stage.Commands = guide.CommandsNone
			r.outcome = child.hold(ctx, stage, data, runner, slices.Clone(shares), nil, false, "")
		})
	}
	group.Wait()
	return results
}

// Join in assignment order. Completion order and count of votes are
// deliberately absent from the decision. A missing reader is a coverage gap.
func (a *attempt) joinReaders(st *guide.Stage, f facts, results []submission, lists map[string][]guide.Entry, omitted int) outcome {
	out := outcome{status: domain.TaskSucceeded, first: len(a.evidence.commands()), lists: lists}
	var incomplete []string
	var failures int
	for _, r := range results {
		for _, t := range r.talks {
			t.Number = len(out.talks) + 1
			out.talks = append(out.talks, t)
			out.begun = append(out.begun, out.first)
			if t.Messages > 0 {
				a.answered = true
			}
		}
		out.turns = append(out.turns, r.turns...)
		out.stopped = append(out.stopped, r.stopped...)
		for _, lim := range r.limitations {
			if !slices.Contains(out.limitations, lim) {
				out.limitations = append(out.limitations, lim)
			}
		}
		if r.Status != guide.StatusDone && r.Status != guide.StatusNotApplicable {
			if r.Reason != "" && !slices.Contains(incomplete, r.Reason) {
				incomplete = append(incomplete, r.Reason)
			}
		}
		if r.status == domain.TaskFailed {
			failures++
			if out.reason == "" || r.reason == nodeRecovery {
				out.reason = r.reason
			}
			if r.reason == nodeRecovery {
				a.halted = ReasonStopped
			}
		}
	}
	if len(out.turns) == 0 {
		for _, r := range results {
			if r.reason == nodeRecovery {
				return r.outcome
			}
		}
		return results[0].outcome
	}
	if failures == len(results) || out.reason == nodeRecovery {
		out.status = domain.TaskFailed
	} else {
		out.reason = ""
	}
	record := guide.Records{Lists: lists, Turns: out.turns, Findings: f.Order, Narrowed: a.change != nil}
	out.Settled = a.guide.Settle(st, a.change.before(st.ID, a.before), record)
	if omitted > 0 {
		incomplete = append(incomplete, fmt.Sprintf("양식에 담지 못한 기록 %d건", omitted))
	}
	if len(incomplete) > 0 && out.Status != guide.StatusNotDone {
		out.Status, out.Why = guide.StatusPartial, guide.WhyIncomplete
		if out.Reason != "" && !slices.Contains(incomplete, out.Reason) {
			incomplete = append([]string{out.Reason}, incomplete...)
		}
		out.Reason = strings.Join(incomplete, ". ")
	}
	return out
}

// Distinct records must not replace one another when independent authors
// happen to choose the same id.
func uniqueRecordID(used map[string]bool, id string) string {
	if !used[id] {
		return id
	}
	for i := 2; ; i++ {
		next := fmt.Sprintf("%s-%d", id, i)
		if !used[next] {
			return next
		}
	}
}
