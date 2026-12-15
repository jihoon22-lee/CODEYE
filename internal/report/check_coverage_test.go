package report

import (
	"strings"
	"testing"
)

// A "none found" sentence follows how far its check ran: every task
// completed, some, or none with the state of the check (TC-1398).
func TestCheckCoverageReadsTaskStatuses(t *testing.T) {
	ok := checkOutcome{status: "succeeded", accepted: true}
	o := func(status string) checkOutcome { return checkOutcome{status: status, accepted: true} }
	for _, c := range []struct {
		name string
		in   []checkOutcome
		want string
	}{
		{"every task completed", []checkOutcome{ok, ok}, CheckAll},
		{"some completed", []checkOutcome{ok, o("failed")}, CheckSome},
		{"completed beside unsupported", []checkOutcome{ok, o("unsupported")}, CheckSome},
		{"no task is not run", nil, CheckNotRun},
		{"failed", []checkOutcome{o("failed")}, CheckFailed},
		{"timed out is a failure", []checkOutcome{o("timed_out")}, CheckFailed},
		{"failure comes before unsupported", []checkOutcome{o("unsupported"), o("failed")}, CheckFailed},
		{"failure comes before cancelled", []checkOutcome{o("cancelled"), o("failed")}, CheckFailed},
		{"a result that did not reach the report", []checkOutcome{{status: "succeeded"}}, CheckFailed},
		{"cancelled", []checkOutcome{o("cancelled")}, CheckCancelled},
		{"unsupported", []checkOutcome{o("unsupported")}, CheckUnsupported},
		{"unsupported before skipped", []checkOutcome{o("skipped_policy"), o("unsupported")}, CheckUnsupported},
		{"skipped", []checkOutcome{o("skipped_policy")}, CheckNotRun},
		{"still running", []checkOutcome{o("running"), o("failed")}, CheckRunning},
	} {
		if got := checkCoverage(c.in); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// setToolStatus sets the status of the analyzer row key in every language.
func setToolStatus(r *Report, key, status string) {
	for i := range r.StaticAnalysis.Languages {
		for j := range r.StaticAnalysis.Languages[i].Tools {
			if tool := &r.StaticAnalysis.Languages[i].Tools[j]; tool.TaskKey == key {
				tool.TaskStatus = status
			}
		}
	}
}

// The secrets section's empty table says a clean scan only when every scan
// task completed, in the screen's export of both details and both formats
// (TC-1398).
func TestSecretsEmptySentenceFollowsTheScan(t *testing.T) {
	base := exampleReport(t)
	base.Secrets.Detections, base.Secrets.WithheldDetections = nil, nil
	for _, c := range []struct {
		name, want string
		statuses   []string
	}{
		{"every scan task completed", "찾은 비밀정보가 없습니다.", []string{"succeeded"}},
		{"some scan tasks completed", "검사한 범위에서 찾은 비밀정보가 없습니다.", []string{"succeeded", "failed"}},
		{"no scan task completed", "검사하지 못했습니다.", []string{"failed"}},
		{"the scan is unsupported", "이 검사는 지원하지 않습니다.", []string{"unsupported"}},
		{"the scan was skipped", "검사하지 않았습니다.", []string{"skipped_policy"}},
	} {
		r := base
		r.Secrets = new(SecretsSection)
		*r.Secrets = *base.Secrets
		r.StaticAnalysis = new(StaticAnalysisSection)
		*r.StaticAnalysis = *base.StaticAnalysis
		r.StaticAnalysis.Languages = append([]StaticLanguage(nil), base.StaticAnalysis.Languages...)
		for i := range r.StaticAnalysis.Languages {
			r.StaticAnalysis.Languages[i].Tools = append([]StaticTool(nil), base.StaticAnalysis.Languages[i].Tools...)
		}
		r.Secrets.TaskKeys = nil
		for i, status := range c.statuses {
			key := "gitleaks"
			if i > 0 {
				key = "gitleaks.extra"
				r.Tasks = append(append([]Task(nil), base.Tasks...), Task{ID: "t-extra", Key: key, Status: status})
			}
			r.Secrets.TaskKeys = append(r.Secrets.TaskKeys, key)
			setToolStatus(&r, key, status)
		}
		for _, detail := range []string{DetailFull, DetailSummary} {
			md := string(RenderMarkdownAt(r, "", Korean, detail))
			page, err := RenderHTMLAt(r, "", Korean, detail)
			if err != nil {
				t.Fatal(err)
			}
			for format, out := range map[string]string{"markdown": md, "html": string(page)} {
				want, clean, partial := c.want, "찾은 비밀정보가 없습니다.", "검사한 범위에서 찾은 비밀정보가 없습니다."
				if format == "markdown" {
					want, clean, partial = mdText(want), mdText(clean), mdText(partial)
				}
				if !strings.Contains(out, want) {
					t.Errorf("%s, %s %s: lacks %q", c.name, detail, format, want)
				}
				if want != clean && strings.Contains(strings.ReplaceAll(out, partial, ""), clean) {
					t.Errorf("%s, %s %s: says the clean sentence", c.name, detail, format)
				}
			}
		}
	}
}

// The items to check first say none found only of what the run analyzed
// (TC-1398).
func TestNoneFirstFollowsTheAnalysis(t *testing.T) {
	r := exampleReport(t)
	l := Korean
	for _, c := range []struct {
		name   string
		status string
		ai     string
		want   string
	}{
		{"all analyzers and the AI review completed", "succeeded", AIReviewPerformed, CheckAll},
		{"the AI review was partial", "succeeded", AIReviewPartial, CheckSome},
		{"the AI review was not requested", "succeeded", AIReviewNotRequested, CheckAll},
		{"no analyzer completed and no AI review", "failed", AIReviewNotRequested, CheckFailed},
		{"no analyzer completed, the AI review did", "failed", AIReviewPerformed, CheckSome},
	} {
		x := r
		x.StaticAnalysis = &StaticAnalysisSection{Stage: r.StaticAnalysis.Stage}
		for _, lang := range r.StaticAnalysis.Languages {
			tools := append([]StaticTool(nil), lang.Tools...)
			for i := range tools {
				tools[i].TaskStatus, tools[i].Result = c.status, DiscoveryAccepted
			}
			x.StaticAnalysis.Languages = append(x.StaticAnalysis.Languages, StaticLanguage{Ecosystem: lang.Ecosystem, Tools: tools})
		}
		x.Coverage.AIReview.Status = c.ai
		got := AnalysisCoverage(x)
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		text := noneText(l, "actions.none_first", got)
		if (got == CheckAll) != (text == l.Label("actions.none_first")) {
			t.Errorf("%s: %q", c.name, text)
		}
	}
}
