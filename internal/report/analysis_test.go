package report

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func (r Report) finding(t *testing.T, id string) Finding {
	t.Helper()
	i := slices.IndexFunc(r.Findings, func(f Finding) bool { return f.ID == id })
	if i < 0 {
		t.Fatalf("no finding %s", id)
	}
	return r.Findings[i]
}

func (r Report) observation(t *testing.T, id string) Observation {
	t.Helper()
	i := slices.IndexFunc(r.Observations, func(o Observation) bool { return o.ID == id })
	if i < 0 {
		t.Fatalf("no observation %s", id)
	}
	return r.Observations[i]
}

// TC-1718: the example of a stages run is what the builder writes; the
// bundle checks and the web read it. CODEYE_UPDATE_EXAMPLES=1 rewrites it.
func TestStagesExample(t *testing.T) {
	r := newStagesRun(t).build(t)
	got, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	const name = "../../examples/report-stages.json"
	if os.Getenv("CODEYE_UPDATE_EXAMPLES") == "1" {
		if err := os.WriteFile(name, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is not what the builder writes; rerun with CODEYE_UPDATE_EXAMPLES=1", name)
	}
	if _, err := Unmarshal(want); err != nil {
		t.Fatal(err)
	}
}

// TC-1797, TC-1825: a limitation a stage's record carries is one of the
// report's, told once however many stages have it.
func TestStageLimitationsReachTheReport(t *testing.T) {
	const pictures = "stage_held_without_pictures:model_request_refused"
	s := newStagesRun(t)
	s.limits = map[string][]string{"environment": {"opencode_version_untested"}, "documents": {"opencode_version_untested"}, "app": {"stage_held_without_commands", pictures}, "recheck": {pictures}}
	r := s.build(t)
	for _, code := range []string{"opencode_version_untested", "stage_held_without_commands", pictures} {
		n := 0
		for _, l := range r.Limitations {
			if l == code {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s is told %d times: %v", code, n, r.Limitations)
		}
	}
	// TC-1833: the exports give the reason behind the limitation in words.
	words := Korean.Codes["model_request_refused"]
	html, err := RenderHTML(r, strings.Repeat("a", 64), Korean)
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"HTML": string(html), "Markdown": string(RenderMarkdown(r, strings.Repeat("a", 64), Korean))} {
		if !strings.Contains(out, words) && !strings.Contains(out, mdText(words)) || strings.Contains(out, "(model_request_refused)") || strings.Contains(out, mdText("(model_request_refused)")) {
			t.Errorf("%s does not word the reason of %s", name, pictures)
		}
	}
}

// TC-1657: every stage is in the report whatever became of it. A stage
// without a record says so, and nothing it would have counted is a success.
func TestStagesWithoutARecord(t *testing.T) {
	s := newStagesRun(t)
	s.noRecord["load"], s.noRecord["app"] = true, true
	s.status["load"], s.status["app"] = "failed", "succeeded"
	r := s.build(t)
	if r.Status != StatusPartial || len(r.Analysis.Stages) != 13 {
		t.Fatalf("status %s with %d stages", r.Status, len(r.Analysis.Stages))
	}
	for _, i := range []int{9, 10} {
		if x := r.Analysis.Stages[i]; x.Recorded || x.Status != StageNotDone || x.DecidedBy != StageRecordMissing || x.Reason != textStageRecordMissing || x.Title != fixtureStages[i].title {
			t.Fatalf("%+v", x)
		}
	}
	for _, id := range []string{"app", "load"} {
		if !slices.ContainsFunc(r.Analysis.Results.NotDone.Parts, func(p AnalysisUndone) bool { return p.Stage == id && p.Kind == UndoneStage }) {
			t.Fatalf("%s is not among the undone parts", id)
		}
	}
	for _, c := range r.Analysis.Checklist {
		if c.App.Result != ResultNotTried {
			t.Fatalf("%s was used in the app: %+v", c.ID, c.App)
		}
	}
	if r.Coverage.AIReview.Status != AIReviewPartial {
		t.Fatalf("AI review %s", r.Coverage.AIReview.Status)
	}

	// A record another task or run wrote is no record.
	s = newStagesRun(t)
	s.input(t)
	for i, a := range s.in.Artifacts {
		if a.MediaType == stagedoc.MediaType {
			b := bytes.Replace(s.in.Bodies[a.ID], []byte(`"title":"환경 파악"`), []byte(`"title":"환경 파악","x":1`), 1)
			s.replaceBody(t, i, b)
			break
		}
	}
	r = build(t, s.in, mustRegistry(t))
	if x := r.Analysis.Stages[0]; x.Recorded || x.Reason != textStageRecordUnreadable || !slices.Contains(r.Limitations, LimArtifactRejected+":stage.environment") {
		t.Fatalf("%+v, limitations %v", x, r.Limitations)
	}
}

// TC-1776: how many tool results the static analysis stage judged is told of
// the results it had to judge: a stage that held no conversation, or left no
// record, judged none of them, which is not a project without any.
func TestToolResultsNobodyRead(t *testing.T) {
	looked := func(s *stagesRun, line string) AnalysisLookedAt {
		t.Helper()
		r := s.build(t)
		if md := string(RenderMarkdown(r, strings.Repeat("0", 64), Korean)); !strings.Contains(md, line) {
			t.Errorf("no %q in the export", line)
		}
		for _, item := range []AnalysisProblems{r.Analysis.Results.Error, r.Analysis.Results.Vulnerability, r.Analysis.Results.Improvement} {
			if item.LookedAt[0] != r.Analysis.Results.Error.LookedAt[0] {
				t.Fatalf("%+v and %+v", item.LookedAt[0], r.Analysis.Results.Error.LookedAt[0])
			}
		}
		return r.Analysis.Results.Error.LookedAt[0]
	}
	tools := func(done, total int) AnalysisLookedAt {
		return AnalysisLookedAt{Stage: "static_analysis", Unit: "tool_results", Done: done, Total: total}
	}
	if got := looked(newStagesRun(t), "정적 분석 도구 결과 6/6"); got != tools(6, 6) {
		t.Errorf("a stage that judged them: %+v", got)
	}
	// Without a model the record still names what would have been handed over.
	unread := newStagesRun(t)
	unread.condition["static_analysis"], unread.why["static_analysis"] = "opencode_not_configured", "opencode_not_configured"
	unread.set("static_analysis", "status", "not_done")
	unread.set("static_analysis", "reason", "모델이 설정되어 있지 않다")
	unread.set("static_analysis", "judgements", []any{})
	if got := looked(unread, "정적 분석 도구 결과 0/6"); got != tools(0, 6) {
		t.Errorf("a stage without a model: %+v", got)
	}
	// Without a record the report's own results say it: the ones on the
	// default list, the pattern scan's and the found secrets.
	lost := newStagesRun(t)
	lost.noRecord["static_analysis"], lost.status["static_analysis"] = true, "failed"
	if got := looked(lost, "정적 분석 도구 결과 0/6"); got != tools(0, 6) {
		t.Errorf("a stage without a record: %+v", got)
	}
	none := newStagesRun(t)
	none.rows, none.findings = map[string][]fixtureRow{}, map[string]stagedoc.Finding{}
	none.set("static_analysis", "judgements", []any{})
	if got := looked(none, "정적 분석 도구 결과 없음"); got != tools(0, 0) {
		t.Errorf("a project without tool results: %+v", got)
	}
	none.noRecord["static_analysis"] = true
	if got := looked(none, "정적 분석 도구 결과 없음"); got != tools(0, 0) {
		t.Errorf("no tool results and no record: %+v", got)
	}
	many := Report{}
	for range HandedSecrets + 1 {
		many.Observations = append(many.Observations, Observation{TaskKey: "gitleaks", Location: &ObservationLocation{Path: "a.env"}})
	}
	if got := handedResults(&many); got != HandedSecrets {
		t.Errorf("%d of %d results are handed over, not %d", got, len(many.Observations), HandedSecrets)
	}
}

// TC-1718: the platform's own test tasks of a stages run are read as in the
// with-tests profile, and how they ended is the test stage's to say: a failed
// one is no missing required work.
func TestPlatformTestsOfAStagesRun(t *testing.T) {
	read := func(profile string) Report {
		f := newTestFailureFixture(t)
		f.in.Run.Profile = profile
		return build(t, f.in, DefaultRegistry())
	}
	with, staged := read(domain.ProfileWithTests), read(domain.ProfileStages)
	e := testExecutions(staged.Executions)["test.go"]
	if len(e.GoTestFailures) != 1 || e.GoTestFailures[0].Path != testFailureFixturePath || staged.Coverage.TestStatus != TestFailed {
		t.Fatalf("test status %s, %+v", staged.Coverage.TestStatus, e)
	}
	if !slices.Contains(with.Limitations, LimRequiredTaskIncomplete) || slices.Contains(staged.Limitations, LimRequiredTaskIncomplete) {
		t.Fatalf("limitations %v with tests, %v with stages", with.Limitations, staged.Limitations)
	}
}

// TC-1658: the recheck decides where a problem stands: confirmed ones first,
// then the unconfirmed; a wrong one is folded; one that breaks no promise
// and harms nobody is an improvement.
func TestProblemPlaces(t *testing.T) {
	const id = "review-create-loan-double-lend"
	find := func(t *testing.T, s *stagesRun) (Report, Finding) {
		r := s.build(t)
		return r, r.finding(t, "problem_"+id)
	}
	for _, c := range []struct {
		name string
		edit func(v map[string]any)
		want func(r Report, f Finding) bool
	}{
		{"confirmed", func(map[string]any) {}, func(r Report, f Finding) bool {
			return slices.Contains(r.Analysis.Results.Error.FindingIDs, f.ID) && f.Reference == "" && f.Validation == ValidationReproduced && slices.Contains(r.Overview.Opening.Actions, f.ID)
		}},
		{"unconfirmed", func(v map[string]any) { v["verdict"] = "unconfirmed" }, func(r Report, f Finding) bool {
			x := r.Analysis.Results.Error
			return slices.Contains(x.FindingIDs[len(x.FindingIDs)-2:], f.ID) && x.Unconfirmed == 2 && f.Reference == "" && f.Validation == ValidationInconclusive &&
				!slices.Contains(r.Overview.Opening.Actions, f.ID) && !slices.Contains(r.Summary.Priorities, f.ID)
		}},
		{"no answer", func(v map[string]any) { v["problem_id"] = "another-problem" }, func(r Report, f Finding) bool {
			return f.Problem.Verdict == VerdictUnconfirmed && f.Problem.VerdictReason == "" && f.Validation == ValidationInconclusive
		}},
		{"wrong", func(v map[string]any) { v["verdict"] = "wrong" }, func(r Report, f Finding) bool {
			x := r.Analysis.Results.Error
			return !slices.Contains(x.FindingIDs, f.ID) && slices.Contains(x.WrongFindingIDs, f.ID) && f.Reference == RefRecheckRefuted && f.Validation == ValidationRefuted
		}},
		{"nobody is harmed", func(v map[string]any) { delete(v, "broken_promise"); delete(v, "user_harm") }, func(r Report, f Finding) bool {
			return slices.Contains(r.Analysis.Results.Improvement.FindingIDs, f.ID) && !slices.Contains(r.Analysis.Results.Error.FindingIDs, f.ID) &&
				f.Problem.RecordedItem == ItemError && f.Category == "maintainability" && !slices.Contains(r.Overview.Opening.Actions, f.ID)
		}},
		{"another severity", func(v map[string]any) { v["severity"] = "low" }, func(r Report, f Finding) bool {
			return f.Severity == "low" && f.Problem.RecordedSeverity == "high" && f.SeverityReason == textStageSeverityAgain
		}},
		{"reproduced by an unknown command", func(v map[string]any) { v["evidence"] = []any{"C999"} }, func(r Report, f Finding) bool {
			return f.Problem.Verdict == VerdictUnconfirmed && f.Validation == ValidationInconclusive
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newStagesRun(t)
			// The problem itself cites the code only, so the verdict's
			// command alone can reproduce it.
			delete(s.entry(t, "code_review", "problems", "id", id), "evidence")
			c.edit(s.entry(t, "recheck", "verdicts", "problem_id", id))
			r, f := find(t, s)
			if !c.want(r, f) {
				t.Fatalf("%+v\nproblem %+v\nerror %+v", f, f.Problem, r.Analysis.Results.Error)
			}
		})
	}
}

// placeOfProblem is the item a problem stands in and the part of its list:
// confirmed, unconfirmed and folded in the order they are read, or wrong,
// hidden and outside.
func placeOfProblem(r Report, id string) string {
	for _, item := range ProblemItems {
		x := r.Analysis.Results.Of(item)
		open := x.Count - x.Folded
		switch i := slices.Index(x.FindingIDs, "problem_"+id); {
		case i >= open:
			return item + " folded"
		case i >= open-x.Unconfirmed:
			return item + " unconfirmed"
		case i >= 0:
			return item + " confirmed"
		}
		for part, ids := range map[string][]string{"wrong": x.WrongFindingIDs, "hidden": x.HiddenFindingIDs, "outside": x.OutsideFindingIDs} {
			if slices.Contains(ids, "problem_"+id) {
				return item + " " + part
			}
		}
	}
	return "nowhere"
}

// TC-1908: the problems of an item are read confirmed ones first, then the
// ones that were not confirmed, then folded the ones that are rare or do not
// happen now, and in each the severe ones, the ones that break a promise and
// the ones that happen often come first.
func TestOrderOfTheProblemsOfAnItem(t *testing.T) {
	r := newStagesRun(t).build(t)
	for item, want := range map[string]struct {
		ids                 []string
		unconfirmed, folded int
	}{
		ItemError: {[]string{"problem_static-return-loan-undefined-name", "problem_review-create-loan-double-lend", "problem_app-list-books-narrow-title-hidden",
			"problem_test-create-loan-limit", "problem_review-import-books-partial-save"}, 1, 0},
		ItemVulnerability: {[]string{"problem_review-delete-book-any-member"}, 0, 0},
		ItemDocGap:        {[]string{"problem_doc-overdue-mail-missing", "problem_doc-import-encoding-cp949"}, 0, 0},
		ItemImprovement:   {[]string{"problem_load-list-books-slow", "problem_review-list-books-page-over-end", "problem_test-import-books-untested"}, 0, 2},
	} {
		x := r.Analysis.Results.Of(item)
		if !slices.Equal(x.FindingIDs, want.ids) || x.Count != len(want.ids) || x.Unconfirmed != want.unconfirmed || x.Folded != want.folded {
			t.Errorf("%s: %v, %d unconfirmed, %d folded", item, x.FindingIDs, x.Unconfirmed, x.Folded)
		}
	}
	for id, want := range map[string]string{"static-return-loan-undefined-name": "usual", "test-create-loan-limit": "sometimes", "review-list-books-page-over-end": "rare", "static-book-sort-query-injection": "none"} {
		if got := r.finding(t, "problem_"+id).Problem.Occurs; got != want {
			t.Errorf("%s happens %q, the recheck says %s", id, got, want)
		}
	}
}

// TC-1908: an improvement is argued again like every other problem, and its
// verdict decides where it stands.
func TestVerdictOnAnImprovement(t *testing.T) {
	const id = "load-list-books-slow"
	for _, c := range []struct {
		name       string
		edit       func(v map[string]any)
		place      string
		verdict    string
		validation string
		refuted    int
	}{
		{"reproduced", func(v map[string]any) { v["verdict"], v["evidence"] = "reproduced", []any{"C49"} }, "improvement confirmed", VerdictReproduced, ValidationReproduced, 1},
		{"confirmed by the code", func(map[string]any) {}, "improvement confirmed", VerdictByCode, ValidationSupported, 1},
		{"wrong", func(v map[string]any) { v["verdict"] = "wrong" }, "improvement wrong", VerdictWrong, ValidationRefuted, 2},
		{"unconfirmed", func(v map[string]any) { v["verdict"] = "unconfirmed" }, "improvement unconfirmed", VerdictUnconfirmed, ValidationInconclusive, 1},
		{"no answer", func(v map[string]any) { v["problem_id"] = "another-problem" }, "improvement unconfirmed", VerdictUnconfirmed, ValidationInconclusive, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newStagesRun(t)
			c.edit(s.entry(t, "recheck", "verdicts", "problem_id", id))
			// Another one is confirmed and one is folded, so every part has its place.
			s.entry(t, "recheck", "verdicts", "problem_id", "test-import-books-untested")["occurs"] = "usual"
			r := s.build(t)
			f := r.finding(t, "problem_"+id)
			if got := placeOfProblem(r, id); got != c.place || f.Problem.Verdict != c.verdict || f.Validation != c.validation || f.Problem.Occurs != "sometimes" ||
				(f.Reference == RefRecheckRefuted) != (c.verdict == VerdictWrong) || f.Problem.RecordedItem != "" {
				t.Errorf("it stands %s: %+v %+v", got, f, f.Problem)
			}
			if x := r.Analysis.Results.Improvement; x.Folded != 1 || placeOfProblem(r, "test-import-books-untested") != "improvement confirmed" || placeOfProblem(r, "review-list-books-page-over-end") != "improvement folded" {
				t.Errorf("%+v", x)
			}
			if r.Summary.RefutedFindings != c.refuted || slices.Contains(r.Summary.Priorities, f.ID) || slices.Contains(r.Overview.Opening.Actions, f.ID) {
				t.Errorf("%+v, to check first %v", r.Summary, r.Overview.Opening.Actions)
			}
		})
	}
}

// TC-1908: what the recheck says of how often a problem happens and how
// severe it is decides whether it is folded. A folded one stays in the count,
// is not counted as unconfirmed again and is never one to check first.
func TestSeldomProblemsAreFolded(t *testing.T) {
	const limit, weakness = "test-create-loan-limit", "review-delete-book-any-member"
	harmless := func(v map[string]any) { v["broken_promise"], v["user_harm"] = "", "" }
	all := newStagesRun(t).build(t).Summary
	for _, c := range []struct {
		name, id string
		edit     func(p, v map[string]any)
		want     string
	}{
		{"rare", limit, func(_, v map[string]any) { v["occurs"] = "rare" }, "error folded"},
		{"not now", limit, func(_, v map[string]any) { v["occurs"] = "none" }, "error folded"},
		{"rare and severe", limit, func(_, v map[string]any) { v["occurs"], v["severity"] = "rare", "high" }, "error confirmed"},
		{"rare to the stage only", limit, func(p, _ map[string]any) { p["occurs"] = "rare" }, "error confirmed"},
		{"rare to the stage and not said again", limit, func(p, v map[string]any) { p["occurs"] = "rare"; delete(v, "occurs") }, "error folded"},
		{"rare and not confirmed", limit, func(_, v map[string]any) { v["occurs"], v["verdict"] = "rare", "unconfirmed" }, "error folded"},
		{"rare and wrong", limit, func(_, v map[string]any) { v["occurs"], v["verdict"] = "rare", "wrong" }, "error wrong"},
		{"rare and harmless", limit, func(_, v map[string]any) { v["occurs"] = "rare"; harmless(v) }, "improvement folded"},
		{"a rare weakness", weakness, func(p, v map[string]any) { p["severity"], v["occurs"] = "medium", "rare" }, "vulnerability confirmed"},
		{"a weakness nobody can use", weakness, func(p, v map[string]any) { p["severity"], v["occurs"] = "medium", "none" }, "vulnerability folded"},
		{"a rare weakness that harms nobody", weakness, func(p, v map[string]any) { p["severity"], v["occurs"] = "medium", "rare"; harmless(v) }, "improvement folded"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newStagesRun(t)
			stage := map[string]string{limit: "test", weakness: "code_review"}[c.id]
			c.edit(s.entry(t, stage, "problems", "id", c.id), s.entry(t, "recheck", "verdicts", "problem_id", c.id))
			r := s.build(t)
			if got := placeOfProblem(r, c.id); got != c.want {
				t.Fatalf("it stands %s, want %s", got, c.want)
			}
			if x := r.Analysis.Results.Error; x.Unconfirmed != 1 {
				t.Errorf("%d unconfirmed problems beside the folded ones", x.Unconfirmed)
			}
			f, folded := r.finding(t, "problem_"+c.id), strings.HasSuffix(c.want, "folded")
			first := slices.Contains(r.Summary.Priorities, f.ID) || slices.Contains(r.Overview.Opening.Actions, f.ID) || slices.Contains(r.Overview.Opening.RemainingPriorities, f.ID)
			if folded && first {
				t.Error("a folded problem is one to check first")
			}
			if confirmed := f.Validation == ValidationReproduced && f.Problem.ResultItem != ItemImprovement; confirmed && r.Summary.ActionableFindings != all.ActionableFindings {
				t.Errorf("%d problems to act on, %d with none of them folded", r.Summary.ActionableFindings, all.ActionableFindings)
			}
		})
	}
}

// TC-1908: a tool result stands where the grading put it when its problem is
// a confirmed improvement, and behind a folded problem it is no item to check
// first either. A secrets result stays one: no judgement of a model folds it.
func TestToolResultsOfSeldomProblems(t *testing.T) {
	s := newStagesRun(t)
	s.entry(t, "static_analysis", "problems", "id", "static-book-sort-query-injection")["result_item"] = ItemImprovement
	s.entry(t, "recheck", "verdicts", "problem_id", "static-book-sort-query-injection")["verdict"] = "confirmed_by_code"
	if o := s.build(t).observation(t, rowBookSort); o.Reference != RefNoisyRule {
		t.Errorf("the result of an improvement stands at %q", o.Reference)
	}

	const fee = "static-return-loan-undefined-name"
	first := func(r Report, row string) bool {
		return slices.ContainsFunc(r.Overview.Opening.Actions, func(id string) bool { return slices.Contains(r.finding(t, id).ObservationIDs, row) })
	}
	s = newStagesRun(t)
	s.entry(t, "static_analysis", "problems", "id", fee)["severity"] = "medium"
	v := s.entry(t, "recheck", "verdicts", "problem_id", fee)
	v["occurs"], v["verdict"] = "rare", "unconfirmed"
	r := s.build(t)
	if o := r.observation(t, rowFee); o.Reference != "" || placeOfProblem(r, fee) != "error folded" || first(r, rowFee) {
		t.Errorf("the result of a folded problem stands at %q, to check first %v", o.Reference, r.Overview.Opening.Actions)
	}

	const key = "static-key-in-source"
	s = newStagesRun(t)
	s.rows["gitleaks"][0].rule, s.rows["gitleaks"][0].path = "private-key", "app/auth.py"
	j := s.entry(t, "static_analysis", "judgements", "id", "test-password")
	j["verdict"], j["problem_id"] = JudgedFix, key
	s.set("static_analysis", "problems", append(s.list("static_analysis", "problems"), map[string]any{"id": key, "result_item": ItemVulnerability, "title": "소스에 키가 있다", "severity": "medium", "occurs": "none",
		"condition": "저장소를 받은 사람이 파일을 열 때", "impact": "키가 보인다", "locations": []any{"app/auth.py:14"}, "fix": "키를 바꾸고 소스에서 뺀다"}))
	s.set("recheck", "verdicts", append(s.list("recheck", "verdicts"), map[string]any{"problem_id": key, "verdict": "confirmed_by_code", "occurs": "none", "reason": "쓰는 곳이 없는 키다",
		"locations": []any{"app/auth.py:14"}, "broken_promise": "", "user_harm": "키를 다시 쓰면 새어 나간다"}))
	r = s.build(t)
	if o := r.observation(t, rowPassword); o.Reference != "" || placeOfProblem(r, key) != "vulnerability folded" || !first(r, rowPassword) {
		t.Errorf("a secrets result whose problem is %s stands at %q, to check first %v", placeOfProblem(r, key), o.Reference, r.Overview.Opening.Actions)
	}
}

// TC-1909: the records of a run that ended before a problem said how often it
// happens become a report too: nothing is folded, and an improvement nobody
// argued again is not confirmed.
func TestRecordsWithoutHowOften(t *testing.T) {
	s := newStagesRun(t)
	for _, st := range fixtureStages {
		for _, list := range []string{"problems", "verdicts"} {
			for _, e := range s.list(st.id, list) {
				delete(e.(map[string]any), "occurs")
			}
		}
	}
	s.set("recheck", "verdicts", slices.DeleteFunc(s.list("recheck", "verdicts"), func(e any) bool {
		return slices.Contains([]string{"load-list-books-slow", "test-import-books-untested"}, entry(e.(map[string]any)).str("problem_id"))
	}))
	r := s.build(t)
	for item, want := range map[string]struct {
		ids         []string
		unconfirmed int
	}{
		ItemError: {[]string{"problem_review-create-loan-double-lend", "problem_static-return-loan-undefined-name", "problem_app-list-books-narrow-title-hidden",
			"problem_test-create-loan-limit", "problem_review-import-books-partial-save"}, 1},
		ItemImprovement: {[]string{"problem_review-list-books-page-over-end", "problem_load-list-books-slow", "problem_test-import-books-untested"}, 2},
	} {
		x := r.Analysis.Results.Of(item)
		if !slices.Equal(x.FindingIDs, want.ids) || x.Unconfirmed != want.unconfirmed || x.Folded != 0 {
			t.Errorf("%s: %v, %d unconfirmed, %d folded", item, x.FindingIDs, x.Unconfirmed, x.Folded)
		}
	}
	for _, f := range r.Findings {
		if f.Problem != nil && (f.Problem.Occurs != "" || f.Problem.Verdict == "") {
			t.Errorf("%s: %+v", f.ID, f.Problem)
		}
	}
	body, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte(`"folded"`)) || bytes.Contains(body, []byte(`"occurs"`)) {
		t.Error("the report says what the records do not")
	}
	if _, err := Unmarshal(body); err != nil {
		t.Fatal(err)
	}
}

// TC-1909: a report whose folded problems are not counted, stand before the
// others or do not say how often they happen is refused, and so is one of an
// earlier builder that folds any.
func TestFoldedProblemsAreChecked(t *testing.T) {
	problem := func(r *Report, id string) *FindingProblem {
		for i := range r.Findings {
			if r.Findings[i].ID == "problem_"+id {
				x := *r.Findings[i].Problem
				r.Findings[i].Problem = &x
				return &x
			}
		}
		t.Fatalf("no problem %s", id)
		return nil
	}
	const folded, slow = "test-import-books-untested", "load-list-books-slow"
	for name, edit := range map[string]func(*Report){
		"more than it lists":        func(r *Report) { r.Analysis.Results.Improvement.Folded = 4 },
		"fewer than none":           func(r *Report) { r.Analysis.Results.Improvement.Folded = -1 },
		"one counted twice":         func(r *Report) { r.Analysis.Results.Improvement.Unconfirmed = 1 },
		"one that does not say":     func(r *Report) { problem(r, folded).Occurs = "" },
		"an unknown word":           func(r *Report) { problem(r, slow).Occurs = "often" },
		"an improvement not argued": func(r *Report) { problem(r, slow).Verdict = "" },
		"an unconfirmed one before a confirmed one": func(r *Report) {
			x := &r.Analysis.Results.Error
			x.FindingIDs[3], x.FindingIDs[4] = x.FindingIDs[4], x.FindingIDs[3]
		},
		"of an earlier builder": func(r *Report) { r.Builder.Version = "43" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newStagesRun(t).build(t)
			if err := validateAnalysis(r, nil); err != nil {
				t.Fatal(err)
			}
			edit(&r)
			if err := validateAnalysis(r, nil); err == nil {
				t.Error("accepted")
			}
		})
	}
}

// TC-1673, code problems: two problems of one file are two identities by the
// declaration each stands in, and one keeps its own when the lines move or
// the model words it another way, so a person's judgement of it carries. In
// a file whose declarations nothing names, only the file is left and the
// judgement waits for a person.
func TestProblemIdentity(t *testing.T) {
	const id = "static-book-sort-query-injection"
	s := newStagesRun(t)
	r := s.build(t)
	first, other := r.finding(t, "problem_"+id), r.finding(t, "problem_review-delete-book-any-member")
	b := first.FingerprintBasis
	if b.Rule != "candidate:security" || !slices.Equal(b.Paths, []string{"app/books.py"}) || !slices.Equal(b.Symbols, []string{"sort_clause"}) || first.Fingerprint == other.Fingerprint || !DispositionCarries(b, 1) {
		t.Fatalf("%+v and %+v", b, other.FingerprintBasis)
	}
	p := s.entry(t, "static_analysis", "problems", "id", id)
	p["title"], p["severity"], p["locations"] = "정렬 값이 질의에 이어 붙는다", "medium", []any{"app/books.py:35"}
	s.symbols["app/books.py:35"] = "sort_clause"
	if again := s.build(t).finding(t, "problem_"+id); again.Fingerprint != first.Fingerprint {
		t.Fatalf("another identity: %+v", again.FingerprintBasis)
	}
	s.symbols = nil
	r = s.build(t)
	first, other = r.finding(t, "problem_"+id), r.finding(t, "problem_review-delete-book-any-member")
	if first.Fingerprint != other.Fingerprint || DispositionCarries(first.FingerprintBasis, 1) {
		t.Fatalf("%+v and %+v", first.FingerprintBasis, other.FingerprintBasis)
	}
}

// TC-1659, TC-1737: a problem without a place in the code is known by its checklist
// item and the check that failed, or by its own id when it has none.
func TestProblemWithoutAPlace(t *testing.T) {
	s := newStagesRun(t)
	p := s.entry(t, "app", "problems", "id", "app-list-books-narrow-title-hidden")
	delete(p, "locations")
	first := s.build(t).finding(t, "problem_app-list-books-narrow-title-hidden")
	b := first.FingerprintBasis
	if len(first.Locations) != 0 || b.Rule != "check:app.fail" || !slices.Equal(b.Symbols, []string{p["checklist_id"].(string)}) || len(b.Paths) != 0 || !WeakIdentity(b) {
		t.Fatalf("%+v %+v", first.Locations, b)
	}
	// The wording, the severity and the id are the model's of the day.
	p["title"], p["severity"], p["id"] = "좁은 화면에서 책 제목이 보이지 않는다", "low", "app-title-hidden"
	for _, name := range []string{"checks", "problems"} {
		for _, e := range s.list("app", name) {
			replaceID(e.(map[string]any), "app-list-books-narrow-title-hidden", "app-title-hidden")
		}
	}
	replaceID(s.entry(t, "recheck", "verdicts", "problem_id", "app-list-books-narrow-title-hidden"), "app-list-books-narrow-title-hidden", "app-title-hidden")
	for _, e := range s.list("summary", "priorities") {
		replaceID(e.(map[string]any), "app-list-books-narrow-title-hidden", "app-title-hidden")
	}
	if again := s.build(t).finding(t, "problem_app-title-hidden"); again.Fingerprint != first.Fingerprint {
		t.Fatalf("another identity: %+v", again.FingerprintBasis)
	}

	// An item of the saved checklist is the same item in every analysis: a
	// problem known by it keeps the identity, now strong enough to carry a
	// person's judgement.
	s.saved = []string{p["checklist_id"].(string)}
	r := s.build(t)
	again := r.finding(t, "problem_app-title-hidden")
	if again.Fingerprint != first.Fingerprint || WeakIdentity(again.FingerprintBasis) || !DispositionCarries(again.FingerprintBasis, 1) {
		t.Fatalf("a problem of a saved item: %+v", again.FingerprintBasis)
	}
	for _, c := range r.Analysis.Checklist {
		if c.Saved != (c.ID == p["checklist_id"]) {
			t.Errorf("%s saved %v", c.ID, c.Saved)
		}
	}

	// A problem of the build has a command only.
	s = newStagesRun(t)
	s.set("build", "problems", []any{map[string]any{"id": "build-lock-stale", "result_item": "error", "severity": "medium", "title": "잠금 파일이 낡아 설치가 실패한다",
		"condition": "처음 받은 저장소에서 설치할 때", "evidence": []any{"C1"}, "impact": "설치할 수 없다", "fix": "잠금 파일을 다시 만든다"}})
	s.saved = []string{"build-lock-stale"}
	r = s.build(t)
	f := r.finding(t, "problem_build-lock-stale")
	if f.FingerprintBasis.Rule != "check:build.problem" || !slices.Equal(f.FingerprintBasis.Symbols, []string{"build-lock-stale"}) || !WeakIdentity(f.FingerprintBasis) || f.Evidence[0].CommandID != "C1" {
		t.Fatalf("%+v %+v", f.FingerprintBasis, f.Evidence)
	}
}

func replaceID(e map[string]any, old, id string) {
	for k, v := range e {
		switch x := v.(type) {
		case string:
			if x == old {
				e[k] = id
			}
		case []any:
			for i := range x {
				if x[i] == old {
					x[i] = id
				}
			}
		}
	}
}

// TC-1718: the static analysis stage's judgement and the recheck decide
// where a tool result stands.
func TestJudgedToolResults(t *testing.T) {
	r := newStagesRun(t).build(t)
	// F3 (ruff BLE001 in app/db.py) was read and is not worth fixing.
	o := r.observation(t, rowBroadDB)
	if o.Judgement == nil || o.Judgement.Verdict != JudgedSkip || o.Judgement.Reason == "" || o.Reference != RefNotAProblem {
		t.Fatalf("%+v %q", o.Judgement, o.Reference)
	}
	// F1 became a confirmed problem and stays; the problem stands for it
	// among the items to see first.
	if o := r.observation(t, rowFee); o.Reference != "" || o.Judgement.FindingID == "" {
		t.Fatalf("%+v %q", o.Judgement, o.Reference)
	}
	for _, id := range r.Overview.Opening.Actions {
		if slices.Contains(r.finding(t, id).ObservationIDs, rowFee) {
			t.Fatal("the tool result stands beside its problem")
		}
	}
	// A secrets result is judged and never folded for it.
	if o := r.observation(t, rowPassword); o.Reference == RefNotAProblem || o.Reference == RefRecheckRefuted {
		t.Fatalf("a secrets result was folded: %q", o.Reference)
	}

	verdict := func(t *testing.T, verdict string) Observation {
		s := newStagesRun(t)
		s.entry(t, "recheck", "verdicts", "problem_id", "static-book-sort-query-injection")["verdict"] = verdict
		return s.build(t).observation(t, rowBookSort)
	}
	for v, want := range map[string]string{"reproduced": "", "confirmed_by_code": "", "wrong": RefRecheckRefuted, "unconfirmed": RefNoisyRule} {
		if o := verdict(t, v); o.Reference != want {
			t.Fatalf("a row whose problem is %s stands at %q", v, o.Reference)
		}
	}

	// A result nobody judged and one judged worth fixing stay where the
	// grading puts them.
	s := newStagesRun(t)
	s.set("static_analysis", "judgements", []any{})
	r = s.build(t)
	for id, want := range map[string]string{rowFee: "", rowBroadDB: "", rowBookSort: RefNoisyRule} {
		if o := r.observation(t, id); o.Judgement != nil || o.Reference != want {
			t.Fatalf("%s: %+v %q", id, o.Judgement, o.Reference)
		}
	}
}

// TC-1718: a problem a person judged leaves the list, its count and the items
// to see first, and is listed as hidden. A problem only its file names keeps
// waiting for that person.
func TestJudgedProblemIsHidden(t *testing.T) {
	s := newStagesRun(t)
	before := s.build(t)
	f := before.finding(t, "problem_review-delete-book-any-member")
	if !slices.Contains(before.Analysis.Results.Vulnerability.FindingIDs, f.ID) || !slices.ContainsFunc(before.Analysis.Priorities, func(p AnalysisPriority) bool { return p.FindingID == f.ID }) {
		t.Fatalf("the example does not show %s first", f.ID)
	}
	s.in.Reviews = []ReviewFact{{Fingerprint: f.Fingerprint, Version: 1, Disposition: "false_positive"}}
	r := build(t, s.in, mustRegistry(t))
	x := r.Analysis.Results.Vulnerability
	if r.finding(t, f.ID).Disposition != "false_positive" || slices.Contains(x.FindingIDs, f.ID) || !slices.Equal(x.HiddenFindingIDs, []string{f.ID}) ||
		x.Count != before.Analysis.Results.Vulnerability.Count-1 || slices.ContainsFunc(r.Analysis.Priorities, func(p AnalysisPriority) bool { return p.FindingID == f.ID }) {
		t.Fatalf("%+v\npriorities %+v", x, r.Analysis.Priorities)
	}

	s.symbols = nil
	f = s.build(t).finding(t, f.ID)
	s.in.Reviews = []ReviewFact{{Fingerprint: f.Fingerprint, Version: 1, Disposition: "false_positive"}}
	if again := build(t, s.in, mustRegistry(t)).finding(t, f.ID); again.Disposition != "open" {
		t.Fatal("a judgement was carried to a problem only its file names")
	}
}

// TC-1718: a value broken by changes made together, or lost over a restart,
// makes the item it was seen on broken even when its test and its use passed.
// The load stage alone never says that an item works.
func TestLoadRecordsDecideTheLevel(t *testing.T) {
	const item, problem = "create-loan", "review-create-loan-double-lend"
	// passing is the example with every test and use of the item passed.
	passing := func() *stagesRun {
		s := newStagesRun(t)
		for _, e := range append(s.list("test", "checks"), s.list("app", "checks")...) {
			if m := e.(map[string]any); m["checklist_id"] == item {
				m["result"] = "pass"
				delete(m, "problem_ids")
			}
		}
		return s
	}
	together := func(s *stagesRun) map[string]any {
		return s.entry(t, "load", "concurrent_checks", "id", "same-book-together")
	}
	restart := func(s *stagesRun, result string) map[string]any {
		e := s.entry(t, "load", "restart_checks", "id", "loan-kept")
		e["result"], e["checklist_id"], e["problem_ids"] = result, item, []any{problem}
		return e
	}
	// named makes the problem of the records name that item, or none.
	named := func(s *stagesRun, id string) {
		p := s.entry(t, "code_review", "problems", "id", problem)
		if delete(p, "checklist_id"); id != "" {
			p["checklist_id"] = id
		}
	}
	for _, c := range []struct {
		name, want string
		change     func(s *stagesRun)
	}{
		{"a broken value", LevelBroken, func(*stagesRun) {}},
		{"a broken value whose problem was found wrong", LevelWorks, func(s *stagesRun) {
			s.entry(t, "recheck", "verdicts", "problem_id", problem)["verdict"] = "wrong"
		}},
		{"a broken value whose problem names the item", LevelBroken, func(s *stagesRun) {
			delete(together(s), "checklist_id")
			named(s, item)
		}},
		{"a broken value whose problem names the item and was found wrong", LevelWorks, func(s *stagesRun) {
			delete(together(s), "checklist_id")
			named(s, item)
			s.entry(t, "recheck", "verdicts", "problem_id", problem)["verdict"] = "wrong"
		}},
		{"a broken value of another item than its problem's", LevelWorks, func(s *stagesRun) {
			together(s)["checklist_id"] = "list-books"
			named(s, item)
		}},
		{"a broken value that names no item", LevelWorks, func(s *stagesRun) {
			delete(together(s), "checklist_id")
			named(s, "")
		}},
		{"lost data", LevelBroken, func(s *stagesRun) {
			s.set("load", "concurrent_checks", []any{})
			restart(s, "data_lost")
		}},
		{"lost data whose problem names the item", LevelBroken, func(s *stagesRun) {
			s.set("load", "concurrent_checks", []any{})
			delete(restart(s, "data_lost"), "checklist_id")
			named(s, item)
		}},
		{"lost data that names no item", LevelWorks, func(s *stagesRun) {
			s.set("load", "concurrent_checks", []any{})
			delete(restart(s, "data_lost"), "checklist_id")
			named(s, "")
		}},
		{"an app that did not start again", LevelWorks, func(s *stagesRun) {
			s.set("load", "concurrent_checks", []any{})
			restart(s, "did_not_restart")
		}},
		{"right values and nothing else tried", LevelUnchecked, func(s *stagesRun) {
			for _, stage := range []string{"test", "app"} {
				s.set(stage, "checks", slices.DeleteFunc(s.list(stage, "checks"), func(e any) bool { return e.(map[string]any)["checklist_id"] == item }))
			}
			s.set("load", "concurrent_checks", []any{s.entry(t, "load", "concurrent_checks", "id", "different-books-together")})
			restart(s, "recovered")
		}},
	} {
		s := passing()
		c.change(s)
		a := s.build(t).Analysis
		i := slices.IndexFunc(a.Checklist, func(x AnalysisChecked) bool { return x.ID == item })
		if got := a.Checklist[i].Level; got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// TC-1718: lists the report has no place for are shown as recorded, and any
// stage may record problems.
func TestUnknownLists(t *testing.T) {
	s := newStagesRun(t)
	s.set("structure", "comparisons", []any{map[string]any{"subject": "대출 기간", "places": []any{"app/loans.py:12", "app/books.py:20"}, "result": "conflict", "note": "14일과 21일", "problem_ids": []any{"structure-loan-days"}}})
	s.set("structure", "problems", []any{map[string]any{"id": "structure-loan-days", "result_item": "error", "severity": "medium", "title": "대출 기간이 두 곳에서 다르다",
		"condition": "예약에서 빌릴 때", "locations": []any{"app/loans.py:12"}, "impact": "연체료가 다르게 나온다", "fix": "한 곳에서 정한다"}})
	s.set("structure", "later_list", []any{map[string]any{"name": "새 목록"}})
	r := s.build(t)
	x := r.Analysis.Stages[4]
	if len(x.Records["comparisons"]) != 1 || len(x.Records["later_list"]) != 1 || x.Records["problems"] != nil || x.Counts.Problems != 1 {
		t.Fatalf("%+v", x)
	}
	if f := r.finding(t, "problem_structure-loan-days"); f.Problem.Stage != "structure" || !slices.Contains(r.Analysis.Results.Error.FindingIDs, f.ID) {
		t.Fatalf("%+v", f.Problem)
	}
}

// TC-1718: the code-free export of a stages report keeps the counts, ids and
// paths and none of the stages' texts.
func TestStagesCodeFree(t *testing.T) {
	s := newStagesRun(t)
	r := s.build(t)
	b, err := MarshalStored(Project(r, false))
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if strings.ContainsFunc(x, func(c rune) bool { return c >= '가' && c <= '힣' }) {
				texts = append(texts, x)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	for _, p := range s.parts {
		walk(p)
	}
	for _, c := range s.commands {
		texts = append(texts, c.Purpose, c.Command)
	}
	for _, x := range texts {
		if x != "" && len(x) > 6 && bytes.Contains(b, []byte(x)) {
			t.Fatalf("the code-free export holds %q", x)
		}
	}
	free, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if free.Analysis.Results.Error.Count != r.Analysis.Results.Error.Count || len(free.Analysis.Commands) != len(r.Analysis.Commands) || free.Analysis.Stages[4].Records != nil {
		t.Fatal("the code-free export lost its counts")
	}
}

// TC-1669: a run whose every stage is done or does not apply is complete;
// the platform's own test runs are the test stage's to judge.
func TestStagesStatus(t *testing.T) {
	s := newStagesRun(t)
	for _, st := range fixtureStages {
		p := s.parts[st.id]
		if p["status"] != "not_applicable" {
			p["status"] = "done"
			delete(p, "reason")
			delete(p, "unblock")
		}
	}
	r := s.build(t)
	if r.Status != StatusCompleted || r.Coverage.AIReview.Status != AIReviewPerformed || r.Coverage.AIReview.Reason != nil {
		t.Fatalf("%s %+v %v", r.Status, r.Coverage.AIReview, r.Limitations)
	}
}

// TC-1875: a test that could not be run is among what was not done as long as
// its stage holds it for left: until a later run under the same name.
func TestTestsRunLaterAreNotUndone(t *testing.T) {
	run := func(command, name, result string) map[string]any {
		return map[string]any{"command_id": command, "name": name, "result": result, "note": "PostgreSQL이 없다"}
	}
	for name, c := range map[string]struct {
		suites []any
		want   []string
	}{
		"left":                           {[]any{run("C7", "pytest", "could_not_run")}, []string{"pytest"}},
		"run later under the same name":  {[]any{run("C7", "pytest", "could_not_run"), run("C34", "pytest  ", "fail")}, nil},
		"run later under another name":   {[]any{run("C7", "pytest", "could_not_run"), run("C34", "pytest -x", "pass")}, []string{"pytest"}},
		"run before it could not be run": {[]any{run("C34", "pytest", "could_not_run"), run("C7", "pytest", "pass")}, []string{"pytest"}},
	} {
		s := newStagesRun(t)
		s.set("test", "suites", c.suites)
		var got []string
		for _, p := range s.build(t).Analysis.Results.NotDone.Parts {
			if p.Stage == "test" && p.Kind == UndoneCheck {
				if got = append(got, p.Title); p.Reason != "PostgreSQL이 없다" {
					t.Errorf("%s: %+v", name, p)
				}
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func (s *stagesRun) replaceBody(t *testing.T, i int, body []byte) {
	t.Helper()
	a := &s.in.Artifacts[i]
	old, size := a.SHA256, a.SizeBytes
	a.SHA256, a.SizeBytes = Digest(body), int64(len(body))
	s.in.Bodies[a.ID] = body
	m := s.in.ResultManifest
	raw := bytes.ReplaceAll(s.in.Bodies[m.ID], []byte(old), []byte(a.SHA256))
	raw = bytes.Replace(raw, []byte(`"sha256":"`+a.SHA256+`","size_bytes":`+itoa(int(size))), []byte(`"sha256":"`+a.SHA256+`","size_bytes":`+itoa(int(a.SizeBytes))), 1)
	for j := range s.in.Artifacts {
		if s.in.Artifacts[j].ID == m.ID {
			s.in.Artifacts[j].SHA256, s.in.Artifacts[j].SizeBytes = Digest(raw), int64(len(raw))
			*m = s.in.Artifacts[j]
		}
	}
	s.in.Bodies[m.ID] = raw
}

// A command number is assigned even if the execution never starts. These
// records exercise the report builder independently of the recording tool.
func TestReproductionRequiresAnObservedResult(t *testing.T) {
	const id = "review-create-loan-double-lend"
	for _, c := range []struct {
		name, kind, state string
		exit              *int
		signal            string
		ready, want       bool
	}{
		{"command not launched", "shell", "not_started", nil, "", false, false},
		{"interrupted by close", "shell", "space_ended", nil, "killed", false, false},
		{"stopped before answering", "app", "stopped", nil, "terminated", false, false},
		{"still running", "shell", "running", nil, "", false, false},
		{"no exit status", "shell", "exited", nil, "", false, false},
		{"unknown state", "shell", "other", new(0), "", false, false},
		{"could not click", "browser", "not_started", nil, "", false, false},
		{"browser action", "browser", "exited", nil, "", false, true},
		{"crash", "shell", "exited", nil, "segmentation fault", false, true},
		{"nonzero exit", "shell", "exited", new(2), "", false, true},
		{"completed check", "shell", "exited", new(0), "", false, true},
		{"app answered", "app", "stopped", nil, "terminated", true, true},
		{"database answered", "database", "space_ended", nil, "killed", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newStagesRun(t)
			delete(s.entry(t, "code_review", "problems", "id", id), "evidence")
			v := s.entry(t, "recheck", "verdicts", "problem_id", id)
			v["evidence"] = []any{"C49"}
			for i := range s.commands {
				cmd := &s.commands[i]
				if cmd.ID != "C49" {
					continue
				}
				cmd.Kind, cmd.State, cmd.ExitCode, cmd.Signal, cmd.Ready = c.kind, c.state, c.exit, c.signal, c.ready
				if c.kind == "app" || c.kind == "database" {
					cmd.ReadyURL = "http://127.0.0.1:8104"
				}
			}
			r := s.build(t)
			f := r.finding(t, "problem_"+id)
			if !slices.ContainsFunc(r.Analysis.Commands, func(e AnalysisCommand) bool { return e.ID == "C49" && e.State == c.state }) {
				t.Fatal("lost the original command record")
			}
			if c.want {
				if f.Validation != ValidationReproduced || f.Problem.Verdict != VerdictReproduced || !slices.Equal(f.Problem.Commands, []string{"C49"}) {
					t.Fatalf("lost observed result: %+v", f.Problem)
				}
			} else if f.Validation != ValidationInconclusive || f.Problem.Verdict != VerdictUnconfirmed || f.Problem.VerdictReason != textStageUnverified ||
				len(f.Problem.Commands) != 0 || slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.Kind == "execution" }) ||
				slices.Contains(r.Summary.Priorities, f.ID) || slices.Contains(r.Overview.Opening.Actions, f.ID) || f.Conditions[0].Status == "verified" {
				t.Fatalf("unsupported reproduction: %+v, %s", f.Problem, f.Validation)
			}
			if err := ValidateBuilt(Project(r, false)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMixedReproductionEvidenceUsesCompletedCommands(t *testing.T) {
	const id = "review-create-loan-double-lend"
	s := newStagesRun(t)
	s.entry(t, "code_review", "problems", "id", id)["evidence"] = []any{"C50"}
	s.entry(t, "recheck", "verdicts", "problem_id", id)["evidence"] = []any{"C49", "C999"}
	for i := range s.commands {
		if c := &s.commands[i]; c.ID == "C49" {
			c.State, c.ExitCode = "not_started", nil
		}
	}
	r := s.build(t)
	f := r.finding(t, "problem_"+id)
	if f.Validation != ValidationReproduced || !slices.Equal(f.Problem.Commands, []string{"C50"}) {
		t.Fatalf("wrong evidence: %+v", f.Problem)
	}
}

func TestOnlyNewReportsCheckCommandOutcomes(t *testing.T) {
	r := newStagesRun(t).build(t)
	for i := range r.Analysis.Commands {
		if c := &r.Analysis.Commands[i]; c.ID == "C49" {
			c.State, c.ExitCode = "not_started", nil
		}
	}
	if err := ValidateBuilt(r); err == nil || !strings.Contains(err.Error(), "observed command result") {
		t.Fatalf("new report: %v", err)
	}
	if err := ValidateStored(r); err != nil {
		t.Fatalf("stored report no longer opens: %v", err)
	}
}
