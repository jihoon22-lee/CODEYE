package stages

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

func cleanRuffResult() obsdoc.Document {
	d := obsdoc.Document{Analyzer: obsdoc.Analyzer{ID: "python.ruff"}, Outcome: obsdoc.Outcome{TaskStatus: domain.TaskSucceeded, ExitClass: obsdoc.ExitSuccessWithoutFindings}}
	d.Parse.OK = true
	return d
}

// TC-1962. The reviewer always records only a successful ruff check
// and proposes done, even when a module or another tool is missing.
func TestBasicChecksReconcileWorkerResults(t *testing.T) {
	for _, tc := range []struct {
		name, key    string
		task         domain.TaskStatus
		want, result string
	}{
		{"all modules", "ruff.m02", domain.TaskSucceeded, "done", "ran"},
		{"another tool missing", "mypy", domain.TaskUnsupported, "partial", "missing"},
		{"one module failed", "ruff.m02", domain.TaskFailed, "partial", "ran"},
		{"reading failed", "ruff.m02", domain.TaskSucceeded, "partial", "ran"},
		{"tool did not run", "ruff", domain.TaskUnsupported, "not_done", "missing"},
		{"previous workflow", "mypy", domain.TaskUnsupported, "done", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, analyse)
			if tc.name != "previous workflow" {
				r.peer()
			}
			w := r.h.attempt(r.job).tools
			if tc.key != "ruff" {
				putTask(t, w, "ruff.m01", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, cleanRuffResult())
			}
			var doc any
			if tc.name == "all modules" {
				doc = cleanRuffResult()
			}
			reason := ""
			if tc.task != domain.TaskSucceeded {
				reason = "tool_not_configured"
			}
			putTask(t, w, tc.key, domain.StageStaticAnalysis, tc.task, reason, analysis.MediaObservations, doc)
			const stage = "static_analysis"
			r.run(stageTask(stage))
			p, d := r.parts[stage], r.docs[stage]
			if p.Status != tc.want || r.result[stage].RecordStatus != tc.want || r.h.attempt(r.job).before.Stages[stage].Status != tc.want {
				t.Fatalf("saved, progress or next stage differs: %+v %+v", p, r.result[stage].RecordStatus)
			}
			var got string
			for _, e := range p.Lists["tools"] {
				if e["name"] == toolName(tc.key) {
					got = e["result"].(string)
				}
			}
			if got != tc.result {
				t.Fatalf("worker results: %+v", p.Lists)
			}
			if tc.want != "done" && (d.Why != guide.WhyIncomplete || len(d.Changes) == 0 || !strings.Contains(p.Reason, toolName(tc.key)) || p.Unblock == "") {
				t.Errorf("incomplete check: %+v %+v", p, d.Changes)
			}
		})
	}
}

func TestBasicChecksSeparateRetries(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		c.tools()
		c.use("run", object{"command": "ruff check .", "purpose": "준비한 사본에서 다시 확인한다"})
		c.record("tools", object{"name": "ruff", "result": "ran", "note": "작업 사본에서 확인", "evidence": []string{"C1"}})
		return c.finish("done", "", "")
	})
	r.peer()
	w := r.h.attempt(r.job).tools
	putTask(t, w, "ruff", domain.StageStaticAnalysis, domain.TaskUnsupported, "tool_not_configured", "", nil)
	r.run(stageTask("static_analysis"))
	p := r.parts["static_analysis"]
	rows := p.Lists["tools"]
	if p.Status != "partial" || len(rows) != 2 || rows[0]["result"] != "ran" || len(guide.Entry(rows[0]).Strs("evidence")) != 1 || rows[1]["result"] != "missing" || rows[1]["evidence"] != nil {
		t.Fatalf("lost either original or retry: %+v", p)
	}
}

func TestBasicChecksDoNotCountBuildAsRetry(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		if c.stage != "static_analysis" {
			return analyse(c)
		}
		c.tools()
		c.record("tools", object{"name": "ruff", "result": "ran", "note": "작업 사본에서 확인", "evidence": []string{"C1"}})
		return c.finish("done", "", "")
	})
	r.peer()
	r.run(stageTask("environment"))
	r.run(stageTask("build"))
	putTask(t, r.h.attempt(r.job).tools, "ruff", domain.StageStaticAnalysis, domain.TaskUnsupported, "tool_not_configured", "", nil)
	r.run(stageTask("static_analysis"))
	if p := r.parts["static_analysis"]; p.Status != "not_done" || len(p.Lists["tools"]) != 1 || p.Lists["tools"][0]["result"] != "missing" {
		t.Fatalf("build counted as a separate check: %+v", p)
	}
}

func TestBasicChecksSeparateTestsFromCollection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		task   domain.TaskStatus
		counts resultdoc.Counts
		want   string
	}{
		{"all passed", domain.TaskSucceeded, resultdoc.Counts{Passed: 2}, "done"},
		{"failed assertions", domain.TaskFailed, resultdoc.Counts{Failed: 1}, "done"},
		{"collection failed", domain.TaskFailed, resultdoc.Counts{}, "partial"},
		{"interrupted", domain.TaskFailed, resultdoc.Counts{Passed: 1}, "partial"},
		{"only skipped", domain.TaskUnsupported, resultdoc.Counts{Skipped: 2}, "partial"},
		{"some skipped", domain.TaskSucceeded, resultdoc.Counts{Passed: 1, Skipped: 2}, "partial"},
		{"no artifact", domain.TaskSucceeded, resultdoc.Counts{}, "partial"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, analyse)
			r.peer()
			w := r.h.attempt(r.job).tools
			putTask(t, w, "ruff", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, cleanRuffResult())
			var d any
			if tc.counts.Total() > 0 {
				d = resultdoc.Document{Runner: "pytest", Counts: tc.counts}
			}
			why := ""
			if tc.task == domain.TaskFailed {
				why = "test_command_failed"
			}
			if tc.task == domain.TaskUnsupported {
				why = "no_tests_executed"
			}
			putTask(t, w, "test.python", domain.StageStaticAnalysis, tc.task, why, resultdoc.MediaType, d)
			r.run(stageTask("static_analysis"))
			p := r.parts["static_analysis"]
			tools := p.Lists["tools"]
			ran := tc.counts.Passed+tc.counts.Failed > 0
			if len(tools) != 2 || tools[1]["name"] != "test.python" || (tools[1]["result"] == "ran") != ran {
				t.Fatalf("missing automated suite %+v", tools)
			}
			if !ran && tc.counts.Skipped > 0 && !strings.Contains(tools[1]["note"].(string), "모두 건너뛰었다") {
				t.Errorf("skip counts: %+v", tools)
			}
			if p.Status != tc.want || (tc.want == "partial") != strings.Contains(p.Reason, "test.python") {
				t.Fatalf("suite status: %+v", p)
			}
		})
	}
}

func TestBasicChecksDescribePytestFailurePhases(t *testing.T) {
	const key = "test.python.m01"
	for _, tc := range []struct {
		name   string
		counts resultdoc.Counts
		errors analysis.PytestErrors
		want   string
	}{
		{"mixed", resultdoc.Counts{Passed: 5, Failed: 4, Skipped: 2}, analysis.PytestErrors{Setup: 2, Teardown: 1}, "실패 기록 중 시험 준비 오류 2건, 시험 정리 오류 1건"},
		{"setup only", resultdoc.Counts{Failed: 2}, analysis.PytestErrors{Setup: 2}, "실패 기록 중 시험 준비 오류 2건"},
		{"cleanup only", resultdoc.Counts{Passed: 1, Failed: 1}, analysis.PytestErrors{Teardown: 1}, "실패 기록 중 시험 정리 오류 1건"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, analyse)
			r.peer()
			w := r.h.attempt(r.job).tools
			putTask(t, w, "ruff", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, cleanRuffResult())
			putTask(t, w, key, domain.StageStaticAnalysis, domain.TaskFailed, "test_command_failed", resultdoc.MediaType, resultdoc.Document{Runner: "pytest", Counts: tc.counts})
			result := w.results[key]
			result.PytestErrors = tc.errors
			w.put(analysis.TaskSpec{Key: key, Stage: domain.StageStaticAnalysis}, result)
			r.run(stageTask("static_analysis"))
			p := r.parts["static_analysis"]
			tools := p.Lists["tools"]
			if p.Status != "partial" || !strings.Contains(p.Reason, tc.want) || strings.Count(p.Reason, key) != 1 || len(tools) != 2 || tools[1]["result"] != "ran" {
				t.Fatalf("missing scope: %+v", p)
			}
			note := tools[1]["note"].(string)
			if !strings.HasSuffix(note, tc.want) || tc.name == "mixed" && !strings.Contains(note, "통과 5, 실패 4, 건너뜀 2") {
				t.Fatalf("unexpected failure total: %s", note)
			}
			for _, text := range []string{r.model.chats[0].texts[0], w.of("code_review").text(), w.of("test").text(), w.of("app").text()} {
				if strings.Count(text, tc.want) != 1 {
					t.Errorf("expected one breakdown for %q in %s", key, text)
				}
			}
		})
	}
}

func TestPytestFailurePhasesRequireMatchingTotals(t *testing.T) {
	task := work{result: analysis.TaskResult{Status: domain.TaskFailed, PytestErrors: analysis.PytestErrors{Setup: 1, Teardown: 1}}}
	for _, d := range []resultdoc.Document{
		{},
		{Runner: "pytest", Counts: resultdoc.Counts{Failed: 1}},
		{Runner: "unittest", Counts: resultdoc.Counts{Failed: 2}},
	} {
		if note := pytestFailurePhases(task, d); note != "" {
			t.Errorf("reported errors without matching totals: %s", note)
		}
	}
}

func TestBasicChecksPreserveMissingFilesAlongsideAssertions(t *testing.T) {
	const key = "test.javascript-unit"
	const gap = "개별 시험 결과 없이 실패한 파일 2개"
	for _, tc := range []struct {
		name   string
		counts resultdoc.Counts
		note   string
	}{
		{"no tests collected", resultdoc.Counts{}, "실행 결과 미확인"},
		{"skipped", resultdoc.Counts{Skipped: 3}, "건너뜀 3"},
		{"passed", resultdoc.Counts{Passed: 4}, "통과 4, 실패 0"},
		{"also failed", resultdoc.Counts{Passed: 4, Failed: 1}, "통과 4, 실패 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, analyse)
			r.peer()
			w := r.h.attempt(r.job).tools
			putTask(t, w, "ruff", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, cleanRuffResult())
			var doc any
			if tc.counts.Total() > 0 {
				doc = resultdoc.Document{Runner: "vitest", Counts: tc.counts}
			}
			putTask(t, w, key, domain.StageStaticAnalysis, domain.TaskFailed, resultdoc.ReasonSuiteFailed, resultdoc.MediaType, doc)
			result := w.results[key]
			result.UncollectedSuites = 2
			w.put(analysis.TaskSpec{Key: key, Stage: domain.StageStaticAnalysis}, result)
			r.run(stageTask("static_analysis"))
			p := r.parts["static_analysis"]
			tools := p.Lists["tools"]
			if p.Status != "partial" || !strings.Contains(p.Reason, key) || len(tools) != 2 {
				t.Fatalf("missing scope: %+v", p)
			}
			note := tools[1]["note"].(string)
			if !strings.Contains(note, tc.note) || !strings.Contains(note, gap) || strings.Contains(note, "모두 건너") {
				t.Fatalf("incorrect case or file totals: %s", note)
			}
			if !strings.Contains(r.model.chats[0].texts[0], gap) {
				t.Fatal("the reviewer was not told about the missing test files")
			}
		})
	}
}
