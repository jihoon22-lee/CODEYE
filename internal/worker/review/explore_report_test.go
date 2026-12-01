package review

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// An exploring run reaches the report through the real decoders: the
// exploring calls carry their tool fields, code_review.exploration counts
// the reads from the records, a finding citing a served range keeps its
// evidence, the lead follow-up is counted as replaced, and the report and
// its code-free export validate. It holds for an investigation whose
// citation of unserved lines failed and for a verify ended past the budget
// (tool calls served, no answer). TC-384, TC-386
func TestExplorationReachesTheReport(t *testing.T) {
	for _, c := range []struct {
		name     string
		caller   *exploringCaller
		verified bool
	}{
		{"accepted", &exploringCaller{}, true},
		{"unserved citation", &exploringCaller{unserved: true}, false},
		{"verify past the budget", &exploringCaller{cut: true}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := exploreJob(t)
			j.RunID, j.AttemptID = "0195f3a0-0000-7000-8000-000000000e01", "0195f3a0-0000-7000-8000-000000000e02"
			pinExampleSnapshot(t, &j)
			c.caller.script = validScript(t)
			h, err := discovery.Wrap(Handler{Static: vetStub{}, Caller: c.caller}, discovery.Config{Observer: exampleObserver{t: t}})
			if err != nil {
				t.Fatal(err)
			}
			plan, err := h.Plan(t.Context(), j)
			if err != nil {
				t.Fatal(err)
			}
			results := map[string]analysis.TaskResult{}
			for _, task := range plan {
				results[task.Key] = h.Run(t.Context(), j, task, nil)
			}
			r, err := report.Build(exampleInput(t, j, h, plan, results, &exampleIDs{n: 0xe00}), report.DefaultRegistry())
			if err != nil {
				t.Fatal(err)
			}
			for _, lim := range r.Limitations {
				if strings.HasPrefix(lim, report.LimReviewLineage) || strings.HasPrefix(lim, "artifact_rejected:review") || strings.HasPrefix(lim, "unrecognized_artifact") {
					t.Fatalf("limitation %s in %v", lim, r.Limitations)
				}
			}
			if err := report.ValidateReport(r); err != nil {
				t.Fatal(err)
			}
			if err := report.ValidateReport(report.Project(r, false)); err != nil {
				t.Fatalf("code-free export: %v", err)
			}
			x := r.CodeReview.Exploration
			if x == nil || x.Run.ReadsServed == 0 || x.Run.ReadsRefused == 0 || x.Refusals[record.ToolWithheld] == 0 || x.Run.LinesRead == 0 {
				t.Fatalf("exploration %+v", x)
			}
			calls := 0
			for _, call := range r.Coverage.ReviewCalls {
				if call.Turns > 0 {
					calls++
					if call.ToolCalls != 2 || len(call.ToolDigest) != 64 || (call.Role != record.StageInvestigate && call.Role != record.StageVerify) {
						t.Fatalf("exploring call %+v", call)
					}
				}
			}
			if calls != x.Run.Calls {
				t.Fatalf("%d exploring calls, %d counted", calls, x.Run.Calls)
			}
			// A failed investigation leaves its follow-up a dependency
			// failure, as before.
			replaced := record.ReasonLeadsReplaced
			if c.name == "unserved citation" {
				replaced = "dependency_failed"
			}
			if res := results[record.TaskLeads]; res.Status != domain.TaskSkippedPolicy || res.Reason != replaced {
				t.Fatalf("lead follow-up %+v", res)
			}
			if l := r.CodeReview.LeadFollowups; l == nil || l.TasksNotRun[replaced] == 0 {
				t.Fatalf("lead follow-ups %+v", l)
			}
			// The investigation's finding cites the served range.
			cited := false
			for _, f := range r.Findings {
				for _, e := range f.Evidence {
					cited = cited || (e.Location != nil && e.Location.Path == "svc/b/charge.go")
				}
			}
			if cited != (c.name != "unserved citation") {
				t.Fatalf("finding citing the served range: %v", cited)
			}
			if verified := results["review.verify"].Status == domain.TaskSucceeded; verified != c.verified {
				t.Fatalf("verify %+v", results["review.verify"])
			}
			md := string(report.RenderMarkdown(r, strings.Repeat("0", 64), report.Korean))
			if !strings.Contains(md, "읽기 전용 탐색") || !strings.Contains(md, "비밀정보 검사로 제외된 파일") {
				t.Fatal("the Markdown report does not show the exploration")
			}
		})
	}
}
