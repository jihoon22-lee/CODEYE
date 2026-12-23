package stages

import (
	"fmt"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// tellCandidates hands the summary the problems it chooses the ones to see
// first from, in the order to see them and as the recheck left them.
func (a *attempt) tellCandidates(stage string, f *facts) {
	if domain.Stage(stage) != domain.StageSummary {
		return
	}
	var lines []string
	for _, c := range a.guide.Candidates(a.before, a.change.outside) {
		line := map[string]any{"problem_id": c.Problem.Str("id"), "title": c.Problem.Str("title"), "result_item": c.Item, "severity": c.Severity, "verdict": c.Verdict}
		if c.Occurs != "" { // an older analysis did not say
			line["occurs"] = c.Occurs
		}
		lines = append(lines, jsonLine(line))
	}
	if len(lines) == 0 {
		f.add("먼저 볼 문제의 후보", "고를 문제가 없다. 먼저 볼 문제는 비워 둔다.")
		return
	}
	f.add(fmt.Sprintf("먼저 볼 문제의 후보 %d개. 볼 순서대로다. 이 안에서만 고른다", len(lines)), lines...)
}
