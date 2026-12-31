package stages

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func (a *attempt) assignment(st *guide.Stage, role string) (*guide.Stage, bool) {
	common, text := a.guide.Roles["common"], a.guide.Roles[role]
	if common == "" || text == "" {
		return nil, false
	}
	copy := *st
	switch role {
	case "checks", "architecture", "flow", "recovery", "editor", "writer", stagedoc.ByEffect, stagedoc.ByRemedy:
		copy.Text = text
	case "functional", "journey_qa", "resilience":
		copy.Text = strings.Join([]string{text, a.guide.Roles["experiment"]}, "\n\n")
	case "contract_scan", "behavior_scan", "state_scan", "boundary_scan":
		copy.Text = strings.Join([]string{text, a.guide.Roles["discovery"]}, "\n\n")
		copy.Receives = slices.DeleteFunc(slices.Clone(st.Receives), func(s string) bool {
			return strings.HasSuffix(s, ".problems") || s == "structure.risks" || role == "behavior_scan" && s == "documents.promises"
		})
	case "trace", "counterexample":
		subject := "detail"
		if st.ID == "conformance" {
			subject = "contract"
		}
		copy.Text = strings.Join([]string{text, a.guide.Roles[subject]}, "\n\n")
	case "verdict", "usage":
		copy.Text = text
	case "referee":
		copy.Text = text + "\n\n" + a.guide.Roles["verdict"]
	case "clauses", "journey":
		copy.Text = strings.Join([]string{st.Text, text, a.guide.Roles["requirements"]}, "\n\n")
	default:
		copy.Text = strings.Join([]string{st.Text, text}, "\n\n")
	}
	return &copy, true
}

func (k *kept) userCheck(id string) bool {
	if k == nil {
		return false
	}
	_, ok := k.start.Own[id]
	return ok
}

// Attach provenance only for the current batch. The copied text is part
// of both the prompt and the work input hash, including on a resumed turn.
func (a *attempt) checklistContext(st *guide.Stage, share guide.Share) *guide.Stage {
	if a.job.Revision == nil || st.Per != guide.PerChecklistBatch {
		return st
	}
	var owned []string
	for _, item := range share["checklist.items"] {
		if id := item.Str("id"); a.kept.userCheck(id) {
			owned = append(owned, id)
		}
	}
	copy := *st
	copy.Text = strings.Join([]string{st.Text, a.guide.Roles["expectations"],
		"이번 몫에서 사람이 작성하거나 편집한 항목의 ID · [" + strings.Join(owned, ", ") + "]"}, "\n\n")
	return &copy
}

// An earlier automatic list may use "기대:" after a sentence. Mixed
// markers can describe multiple operations. Leave those entries intact.
func withoutProposedAnswer(method string) (string, bool) {
	var question string
	for _, boundary := range []string{"\n기대 결과 · ", ". 기대 결과 · ", ". 기대: "} {
		start, expected, ok := strings.Cut(method, boundary)
		if !ok {
			continue
		}
		if question != "" || strings.TrimSpace(start) == "" || strings.TrimSpace(expected) == "" || strings.Contains(expected, boundary) {
			return "", false
		}
		if boundary[0] == '.' {
			start += "."
		}
		question = strings.TrimSpace(start)
	}
	return question, question != ""
}

// One reader derives the expected outcome from the project. Its partner
// gets the complete proposal. Do not infer a boundary in unstructured prose,
// or edit the shared assignment used by QA, the saved list and the report.
func (a *attempt) reviewQuestions(st *guide.Stage, share guide.Share) guide.Share {
	if a.job.Revision == nil || st.ID != "code_review" || a.role != "trace" {
		return share
	}
	const list = "checklist.items"
	var questions []guide.Entry
	for i, item := range share[list] {
		if a.kept.userCheck(item.Str("id")) {
			continue
		}
		question, ok := withoutProposedAnswer(item.Str("how_to_check"))
		if !ok {
			continue
		}
		if questions == nil {
			questions = slices.Clone(share[list])
		}
		questions[i] = maps.Clone(item)
		questions[i]["how_to_check"] = question
	}
	if questions == nil {
		return share
	}
	out := maps.Clone(share)
	out[list] = questions
	return out
}

// A round shares the frozen inputs and admission history. Each reader has
// a different session, record book and directory. Only the coordinator
// may start a command, update earlier stages or publish the combined result.
type reader struct {
	role         string
	shares       []guide.Share
	scope        *guide.Result
	instructions []string
}
type submission struct {
	role   string
	halted string
	outcome
	citations *documentReader
}

func (a *attempt) readers(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner, jobs []reader) []submission {
	// A seat whose process may still be alive stays reserved. Stop the
	// other readers of this round so a queued reader cannot keep the
	// coordinator from reporting the attempt for recovery.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make([]submission, len(jobs))
	var group sync.WaitGroup
	for i, job := range jobs {
		group.Go(func() {
			// A failing adapter must not tear down the other readers.
			r := &results[i]
			r.role = job.role
			child := *a
			child.role, child.tell = job.role, nil
			child.partition = i + 1
			if job.scope != nil {
				child.before = job.scope
			}
			defer func() {
				if recover() != nil {
					r.outcome = child.without(st, f, conditionOf(ReasonWorkQueue), guide.StatusNotDone)
					r.status, r.reason = domain.TaskFailed, nodeRecovery
				}
				if r.reason == nodeRecovery {
					cancel()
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
			data.add("이 역할이 맡은 범위", job.instructions...)
			shares := job.shares
			if len(shares) == 0 {
				shares = []guide.Share{nil}
			}
			stage.Commands = guide.CommandsNone
			r.outcome = child.hold(ctx, stage, data, runner, slices.Clone(shares), nil, false, "")
			r.halted = child.halted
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
	if len(results) == 0 {
		return a.nothing(st, f)
	}
	// An unavailable provider should not be retried indefinitely on every
	// new assignment. One healthy lane still gets to continue.
	if a.halted == "" && !slices.ContainsFunc(results, func(r submission) bool { return r.halted == "" }) {
		a.halted = results[0].halted
	}
	if len(out.turns) == 0 {
		for _, r := range results {
			if r.reason == nodeRecovery {
				return r.outcome
			}
		}
		// Keep the starting records even if none of the sessions opened.
		closed := results[0].outcome
		closed.lists = lists
		return closed
	}
	if failures == len(results) || out.reason == nodeRecovery {
		out.status = domain.TaskFailed
	} else {
		out.reason = ""
	}
	record := guide.Records{Lists: lists, Turns: out.turns, Findings: f.Order, Narrowed: a.change != nil}
	out.Settled = a.guide.Settle(st, a.change.before(st.ID, a.before), record)
	if omitted > 0 {
		incomplete = append(incomplete, fmt.Sprintf("확인하지 못했거나 양식에 담지 못한 기록 %d건", omitted))
	}
	if len(incomplete) > 0 && out.Status != guide.StatusNotDone {
		out.Status, out.Why = guide.StatusPartial, guide.WhyIncomplete
		out.Reason = coverageReason(out.Reason, incomplete)
	}
	return out
}

// Settle may already have joined several readers' reasons. Keep the
// platform's explanation and each reader's additional detail once.
func coverageReason(combined string, readers []string) string {
	const sep = " / "
	contains := func(group, reason string) bool {
		return strings.Contains(sep+group+sep, sep+reason+sep)
	}
	var parts []string
	for _, reason := range append([]string{combined}, readers...) {
		reason = strings.TrimSpace(reason)
		if reason == "" || slices.ContainsFunc(parts, func(p string) bool { return contains(p, reason) }) {
			continue
		}
		// Do not split a reader's own text (e.g. a quantity like 10 / 10).
		parts = slices.DeleteFunc(parts, func(p string) bool { return contains(reason, p) })
		parts = append(parts, reason)
	}
	return short(strings.Join(parts, sep), 1200)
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
