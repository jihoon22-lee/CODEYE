package report

import (
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"slices"
	"testing"
)

func TestReportRequiresBothObservedCommands(t *testing.T) {
	for _, mode := range []string{"complete", "no_trail", "different_problem", "different_trigger", "same_outcome", "control_failed", "one_command", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			s := newStagesRun(t)
			s.judgment, s.peer = mode != "legacy", mode != "legacy"
			problem := s.entry(t, "test", "problems", "id", limitProblem)
			v := s.entry(t, "recheck", "verdicts", "problem_id", limitProblem)
			v["evidence"] = []any{"C31", "C32"}
			if mode == "one_command" {
				v["evidence"] = []any{"C31"}
			}
			s.amend = func(d *stagedoc.Document) {
				if d.Stage != "test" || mode == "no_trail" {
					return
				}
				c := &d.Conversations[0]
				c.Role, c.WorkKey = "functional", "test.functional.1"
				proof := stagedoc.Trial{ProblemID: limitProblem, Condition: problem["condition"].(string), Expected: "left=1", Actual: "left=2", Control: "한도 안에서 빌림", ControlExpected: "left=0", ControlActual: "left=0", Normal: "C31", Experiment: "C32", PlannedAt: c.StartedAt}
				switch mode {
				case "different_problem":
					proof.ProblemID = "unrelated"
				case "different_trigger":
					proof.Condition = "다른 상황"
				case "same_outcome":
					proof.Actual = proof.Expected
				case "control_failed":
					proof.ControlActual = "left=4"
				}
				c.Trials = []stagedoc.Trial{proof}
			}
			r := s.build(t)
			f := r.finding(t, "problem_"+limitProblem)
			want := mode == "complete" || mode == "legacy"
			if (f.Problem.Verdict == VerdictReproduced) != want {
				t.Errorf("unsupported reproduction for %s, got %s", mode, f.Problem.Verdict)
			}
			if s.judgment {
				idx := slices.IndexFunc(r.Analysis.Stages, func(row AnalysisStage) bool { return row.ID == "recheck" })
				if idx < 0 || r.Analysis.Stages[idx].Counts.Conversations != 2 {
					t.Fatal("lost primary or additional judgment")
				}
			}
		})
	}
}
