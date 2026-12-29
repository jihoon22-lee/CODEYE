package report

import (
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func (s *stagesRead) readJudgments() {
	row := s.states[stagedoc.JudgmentTask]
	if row == nil || row.rejected || row.stage == nil || row.stage.doc.Revision == nil {
		return
	}
	first := row.stage
	final := s.records["recheck"]
	if final == nil {
		// A stopped run may keep its earlier evidence, but the absent
		// follow-up is visible even if no case would have required it.
		view := *first
		if status := domain.InitialJudgmentResult(first.part.Status); status != first.part.Status {
			view.part.Status = status
			view.part.Reason = "실행 뒤 최종 판정 기록을 확인하지 못했다"
		}
		s.records["recheck"] = &view
		return
	}
	view := *final
	view.doc.StartedAt = first.doc.StartedAt
	view.doc.Conversations = slices.Concat(first.doc.Conversations, final.doc.Conversations)
	for i := range view.doc.Conversations {
		view.doc.Conversations[i].Number = i + 1
	}
	s.records["recheck"] = &view
}

func (s *stagesRead) observationSaved(stage string, conversation int, id string) bool {
	at, ok := s.commands[id]
	return ok && at.stage == stage && at.c.Conversation == conversation && at.observed() && at.c.Output != nil &&
		s.artifact[stage][stagedoc.MediaOutput+"\x00"+at.c.Output.SHA256] != ""
}

func (s *stagesRead) reproduction(problem, decision entry) bool {
	if s.states[stagedoc.JudgmentTask] == nil {
		return slices.ContainsFunc(problem.strs("evidence"), s.observed) || slices.ContainsFunc(decision.strs("evidence"), s.observed)
	}
	if problem.str("result_item") == guide.ItemImprovement {
		return false
	}
	for _, stage := range []string{"test", "app", "load"} {
		record := s.records[stage]
		if record == nil {
			continue
		}
		for _, c := range record.doc.Conversations {
			if c.Discarded {
				continue
			}
			for _, t := range c.Trials {
				if t.Condition != strings.Join(strings.Fields(problem.str("condition")), " ") || !t.Supports(problem.str("id"), decision.strs("evidence")) {
					continue
				}
				if s.observationSaved(stage, c.Number, t.Normal) && s.observationSaved(stage, c.Number, t.Experiment) {
					return true
				}
			}
		}
	}
	return false
}
