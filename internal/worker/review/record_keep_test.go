package review

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// partCodes are the limitation codes that name the part of a refused write.
var partCodes = []string{record.LimRecordPartCitation, record.LimRecordPartQuestion, record.LimRecordPartText, record.LimRecordPartCandidate,
	record.LimRecordPartCall, record.LimRecordPartOther}

// onlyCodes fails unless a task result carries codes only: a reason and
// limitations of the closed code form, nothing a validator could have worded.
func onlyCodes(t *testing.T, r analysis.TaskResult) {
	t.Helper()
	for _, c := range append([]string{r.Reason}, r.Limitations...) {
		if c != "" && !record.ValidCode(c) {
			t.Fatalf("result carries %q, not a code: %+v", c, r)
		}
	}
}

func countParts(lims []string) []string {
	var out []string
	for _, l := range lims {
		if slices.Contains(partCodes, l) {
			out = append(out, l)
		}
	}
	return out
}

// TC-1639: a citation the record cannot hold (line 0, here of a file and of
// something that only looks like one) is withheld and counted, not written:
// two runs that stand stay supported and the task succeeds.
func TestRecheckWithholdsLineZeroCitation(t *testing.T) {
	text := "결론: stands\n근거:\n- gateway.go:5 에서 시작해 한 번 더 보낸다. host.example:0 같은 주소도 받는다. gateway.go:0 도 본다."
	_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(text)}, {askQuestions}, {readsGateway, concludes(text)}})
	r := run("r001")
	if r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	k := readRecheck(t, j, "r001").Recheck
	if k.Outcome != record.RecheckSupported || len(k.Runs) != 2 {
		t.Fatalf("%+v", k)
	}
	for _, run := range k.Runs {
		if run.CitationsWithheld != 2 || len(run.Citations) != 1 || run.Citations[0].StartLine != 5 || !run.Citations[0].Valid {
			t.Fatalf("run %+v", run)
		}
	}
}

// TC-1639: a refutation whose only citation is line 0 has no valid citation
// left: the run is undetermined (refutation_citation_invalid), never
// refuted.
func TestRecheckRefutationOnLineZero(t *testing.T) {
	text := "결론: refuted\n근거:\n- gateway.go:0 에서 이미 막는다."
	_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(text)}, {askQuestions}, {readsGateway, concludes(stands)}})
	if r := run("r001"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	rec := readRecheck(t, j, "r001")
	k := rec.Recheck
	one := k.Runs[0]
	if k.Outcome != record.RecheckInconclusive || k.SecondRunSkipped || one.Outcome != record.RunUndetermined || one.Answered != record.RunRefuted ||
		one.Failure != record.RecheckCitationInvalid || len(one.Citations) != 0 || one.CitationsWithheld != 1 || len(rec.Evidence) != 0 {
		t.Fatalf("%+v evidence %+v", k, rec.Evidence)
	}
}

// TC-1640: a refutation whose only citation names a line too long to read
// (it would wrap to the served line 5) is not a refutation.
func TestRecheckRefutationOnWrappedLine(t *testing.T) {
	text := "결론: refuted\n근거:\n- gateway.go:18446744073709551621 에서 이미 막는다."
	_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(text)}, {askQuestions}, {readsGateway, concludes(stands)}})
	if r := run("r001"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	k := readRecheck(t, j, "r001").Recheck
	if one := k.Runs[0]; k.Outcome != record.RecheckInconclusive || one.Outcome != record.RunUndetermined || one.Failure != record.RecheckCitationInvalid || len(one.Citations) != 0 {
		t.Fatalf("%+v", k)
	}
}

// TC-1640: a question numbered 0, and one whose digits are too many for a
// number (here they would wrap to 2), are withheld: the record keeps the
// questions as they were numbered and counts every question line.
func TestRecheckQuestionNumbers(t *testing.T) {
	questions := func(func(string, any) string, opencode.Message) opencode.Reply {
		return answered("질문 0: 영으로 센 질문\n질문 18446744073709551618: 너무 긴 번호\n질문 2: Forward는 몇 번 보내는가?\n시작 파일: gateway.go")
	}
	_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{questions}, {readsGateway, concludes(stands)}, {questions}, {readsGateway, concludes(stands)}})
	if r := run("r001"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	for _, run := range readRecheck(t, j, "r001").Recheck.Runs {
		if run.QuestionCount != 3 || len(run.Questions) != 1 || run.Questions[0].Number != 2 || run.Questions[0].Text != "Forward는 몇 번 보내는가?" {
			t.Fatalf("questions %d %+v", run.QuestionCount, run.Questions)
		}
	}
}

// TC-1641: a write refused for its citations after the per-item checks
// (reached here through the test's change of a kept citation) is written
// once more without any citation: every citation is counted as withheld,
// no refutation survives, the outcome is computed from the runs again, and
// the record names the reduction and the part.
func TestRecheckReducedForCitations(t *testing.T) {
	breakFirst := func() func(*record.Record) {
		first := true
		return func(r *record.Record) {
			if first {
				first = false
				runs := r.Recheck.Runs
				runs[len(runs)-1].Citations[0].StartLine = 0
			}
		}
	}
	stage := func(t *testing.T, rest [][]sessionStep) (*roleStage, analysis.Job) {
		c, j, _ := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")}, rest)
		h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
		return &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: record.TaskRecheckPrefix + "r001", role: record.StageRecheck,
			screen: screenSecrets(t.Context(), h.Static, j), beforeWrite: breakFirst()}, j
	}

	// Run 1 refutes and run 2 is skipped: without its citations run 1 is
	// undetermined, one planned run is missing, and the slot is not
	// rechecked; the record stays.
	s, j := stage(t, [][]sessionStep{{askQuestions}, {readsGateway, concludes(refutes)}})
	r := s.recheckTask("r001")
	onlyCodes(t, r)
	if r.Status != domain.TaskFailed || r.Reason != reasonRecheckRunFailed || len(r.StoppedAtLimit) != 0 ||
		!slices.Contains(r.Limitations, record.LimRecordReduced) || !slices.Equal(countParts(r.Limitations), []string{record.LimRecordPartCitation}) {
		t.Fatalf("%+v", r)
	}
	rec := readRecheck(t, j, "r001")
	k := rec.Recheck
	if k.Outcome != record.RecheckNotRechecked || k.SecondRunSkipped || slices.Contains(rec.Limitations, record.LimRecheckSecondRunSkipped) ||
		len(rec.Evidence) != 0 || rec.Outcome != record.OutcomeFailed {
		t.Fatalf("%+v %+v", k, rec.Limitations)
	}
	one := k.Runs[0]
	if one.Outcome != record.RunUndetermined || one.Failure != record.RecheckCitationInvalid || len(one.Citations) != 0 || one.CitationsWithheld < 2 {
		t.Fatalf("run %+v", one)
	}
	if slices.ContainsFunc(rec.Calls, func(c record.Call) bool { return c.Outcome == callAccepted }) {
		t.Fatal("a failed recheck keeps an accepted call")
	}

	// Run 1 stands and run 2 refutes: without citations run 2 is
	// undetermined and the slot inconclusive, still answered.
	s, j = stage(t, [][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}, {askQuestions}, {readsGateway, concludes(refutes)}})
	r = s.recheckTask("r001")
	onlyCodes(t, r)
	if r.Status != domain.TaskSucceeded || !slices.Contains(r.Limitations, record.LimRecordReduced) || !slices.Contains(r.Limitations, record.LimRecordPartCitation) {
		t.Fatalf("%+v", r)
	}
	k = readRecheck(t, j, "r001").Recheck
	if k.Outcome != record.RecheckInconclusive || k.Runs[1].Outcome != record.RunUndetermined || slices.ContainsFunc(k.Runs, func(r record.RecheckRun) bool { return len(r.Citations) != 0 }) {
		t.Fatalf("%+v", k)
	}

	// A refused question or reason text is taken out of every run; the
	// outcome stays.
	twoStand := [][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}, {askQuestions}, {readsGateway, concludes(stands)}}
	for _, tc := range []struct {
		name, code string
		change     func(*record.RecheckRun)
		left       func(record.RecheckRun) bool
	}{
		{"question", record.LimRecordPartQuestion, func(r *record.RecheckRun) { r.Questions[0].Number = 0 },
			func(r record.RecheckRun) bool { return len(r.Questions) == 0 && r.QuestionCount == 2 }},
		{"reason text", record.LimRecordPartText, func(r *record.RecheckRun) { r.ReasonText = "   " },
			func(r record.RecheckRun) bool { return r.ReasonText == "" }},
	} {
		s, j := stage(t, twoStand)
		first := true
		s.beforeWrite = func(r *record.Record) {
			if first {
				first = false
				tc.change(&r.Recheck.Runs[0])
			}
		}
		r := s.recheckTask("r001")
		onlyCodes(t, r)
		if r.Status != domain.TaskSucceeded || !slices.Contains(r.Limitations, record.LimRecordReduced) || !slices.Equal(countParts(r.Limitations), []string{tc.code}) {
			t.Fatalf("%s: %+v", tc.name, r)
		}
		k := readRecheck(t, j, "r001").Recheck
		if k.Outcome != record.RecheckSupported || !tc.left(k.Runs[0]) || !tc.left(k.Runs[1]) {
			t.Fatalf("%s: %+v", tc.name, k)
		}
	}

	// A reduced record refused again: an answered slot fails with
	// review_record_invalid and the part, and no record is written.
	s, j = stage(t, [][]sessionStep{{askQuestions}, {readsGateway, concludes(refutes)}})
	s.beforeWrite = func(r *record.Record) {
		if runs := r.Recheck.Runs; len(runs[0].Citations) > 0 {
			runs[0].Citations[0].StartLine = 0
		} else {
			runs[0].Questions[0].Number = 0
		}
	}
	r = s.recheckTask("r001")
	onlyCodes(t, r)
	if r.Status != domain.TaskFailed || r.Reason != "review_record_invalid" || !slices.Equal(r.Limitations, []string{record.LimRecordPartQuestion}) || len(r.Artifacts) != 0 {
		t.Fatalf("refused again: %+v", r)
	}
}

// TC-1642: a write refused for good fails the task with
// review_record_invalid and one code naming the part, and nothing a
// validator worded. Here the calls name a model the record cannot hold,
// at the recheck, the session and the excerpt-path writers.
func TestRecordRefusedForGood(t *testing.T) {
	c, _, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}, {askQuestions}, {readsGateway, concludes(stands)}})
	c.model = "fake/a  b"
	r := run("r001")
	onlyCodes(t, r)
	if r.Status != domain.TaskFailed || r.Reason != "review_record_invalid" || !slices.Equal(countParts(r.Limitations), []string{record.LimRecordPartCall}) ||
		slices.Contains(r.Limitations, record.LimRecordReduced) || len(r.Artifacts) != 0 {
		t.Fatalf("recheck %+v", r)
	}

	j := modulesJob(t, nil)
	sc := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{oneSession("Forward retries once too often", "medium")}, model: "fake/a  b"}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: sc}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: record.TaskSessionPrefix + "d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	r = s.sessionTask("d01")
	onlyCodes(t, r)
	if r.Status != domain.TaskFailed || r.Reason != "review_record_invalid" || !slices.Equal(countParts(r.Limitations), []string{record.LimRecordPartCall}) {
		t.Fatalf("session %+v", r)
	}
}

// TC-1643: the checks the worker applies while it builds a record are the
// validator's own: every item the exported check refuses makes the
// validator refuse the record, naming the same part, and an item it
// accepts keeps the record valid.
func TestRecordItemChecksMatchValidator(t *testing.T) {
	_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")},
		[][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}, {askQuestions}, {readsGateway, concludes(stands)}})
	run("r001")
	good := readRecheck(t, j, "r001")
	want := expectStage(j, record.StageRecheck)
	clone := func() record.Record {
		b, _ := json.Marshal(good)
		var r record.Record
		_ = json.Unmarshal(b, &r)
		return r
	}
	cit := good.Recheck.Runs[0].Citations[0]
	q := good.Recheck.Runs[0].Questions[0]
	for _, tc := range []struct {
		name string
		cit  func(*record.RecheckCitation)
		q    func(*record.RecheckQuestion)
		text string
		bad  bool
		part string
	}{
		{name: "citation as kept", cit: func(*record.RecheckCitation) {}},
		{name: "citation line 0", cit: func(c *record.RecheckCitation) { c.StartLine = 0 }, bad: true, part: record.PartCitation},
		{name: "citation end before start", cit: func(c *record.RecheckCitation) { c.EndLine = c.StartLine - 1 }, bad: true, part: record.PartCitation},
		{name: "citation path outside", cit: func(c *record.RecheckCitation) { c.Path = "../gateway.go" }, bad: true, part: record.PartCitation},
		{name: "valid citation not in the manifest", cit: func(c *record.RecheckCitation) { c.Path = "missing.go" }, bad: true, part: record.PartCitation},
		{name: "contained without overlap", cit: func(c *record.RecheckCitation) { c.Overlaps, c.Contained, c.SearchHit = false, true, true }, bad: true, part: record.PartCitation},
		{name: "unknown invalid reason", cit: func(c *record.RecheckCitation) { c.Valid, c.InvalidReason = false, "unknown_reason" }, bad: true, part: record.PartCitation},
		{name: "not in snapshot", cit: func(c *record.RecheckCitation) {
			c.Path, c.Valid, c.InvalidReason, c.Overlaps, c.Contained, c.SearchHit = "host.example", false, record.CitationNotInSnapshot, false, false, false
		}},
		{name: "question as kept", q: func(*record.RecheckQuestion) {}},
		{name: "question 0", q: func(q *record.RecheckQuestion) { q.Number = 0 }, bad: true, part: record.PartQuestion},
		{name: "question of two lines", q: func(q *record.RecheckQuestion) { q.Text = "첫 줄\n둘째 줄" }, bad: true, part: record.PartQuestion},
		{name: "question too long", q: func(q *record.RecheckQuestion) { q.Text = strings.Repeat("가", record.MaxRecheckQuestionText) }, bad: true, part: record.PartQuestion},
		{name: "reason text", text: "근거가 있다."},
		{name: "blank reason text", text: "   ", bad: true, part: record.PartText},
		{name: "reason text too long", text: strings.Repeat("a", record.MaxRecheckReason+1), bad: true, part: record.PartText},
	} {
		r := clone()
		run := &r.Recheck.Runs[0]
		var check error
		switch {
		case tc.cit != nil:
			c := cit
			tc.cit(&c)
			run.Citations[0] = c
			check = record.CheckRecheckCitation(c, want)
		case tc.q != nil:
			x := q
			tc.q(&x)
			run.Questions[0] = x
			check = record.CheckRecheckQuestion(x)
		default:
			run.ReasonText = tc.text
			check = record.CheckRecheckReason(tc.text)
		}
		err := record.Validate(r, want)
		switch {
		case (check != nil) != tc.bad || (err != nil) != tc.bad:
			t.Errorf("%s: check %v, validator %v", tc.name, check, err)
		case tc.bad && record.BlockedPart(err) != tc.part:
			t.Errorf("%s: validator names part %q, want %q", tc.name, record.BlockedPart(err), tc.part)
		}
	}

	// A session's finding and a final-text candidate.
	sj := modulesJob(t, nil)
	sc := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{oneSession("Forward retries once too often", "medium")}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: sc}
	s := &roleStage{h: h, ctx: t.Context(), j: sj.ReviewView(), full: &sj, task: record.TaskSessionPrefix + "d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, sj)}
	if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	sgood := readSession(t, sj, "d01")
	swant := expectStage(sj, record.StageSession)
	for _, tc := range []struct {
		name   string
		change func(*record.SessionFinding)
		bad    bool
	}{
		{"finding as kept", func(*record.SessionFinding) {}, false},
		{"finding location line 0", func(f *record.SessionFinding) { f.Locations[0].StartLine = 0 }, true},
		{"finding title of two lines", func(f *record.SessionFinding) { f.Title = "a\nb" }, true},
		{"finding severity info", func(f *record.SessionFinding) { f.Severity = "info" }, true},
		{"finding outside the snapshot", func(f *record.SessionFinding) { f.Locations[0].Path = "missing.go" }, true},
	} {
		b, _ := json.Marshal(sgood)
		var r record.Record
		_ = json.Unmarshal(b, &r)
		tc.change(&r.Session.Findings[0])
		check := record.CheckSessionFinding(r.Session.Findings[0], swant)
		err := record.Validate(r, swant)
		switch {
		case (check != nil) != tc.bad || (err != nil) != tc.bad:
			t.Errorf("%s: check %v, validator %v", tc.name, check, err)
		case tc.bad && record.BlockedPart(err) != record.PartCandidate:
			t.Errorf("%s: validator names part %q", tc.name, record.BlockedPart(err))
		}
	}
	final := record.SessionCandidate{Origin: record.OriginSessionFinal, Title: "Forward retries", Claim: "It sends once more.", State: record.ReviewStateUnreviewed,
		Locations: []record.SessionLocation{{Path: "gateway.go", StartLine: 5, EndLine: 6, Overlaps: true, Contained: true}}}
	final.ID = record.SessionCandidateID(final.Title, final.Locations)
	if err := record.CheckFinalTextCandidate(final, swant); err != nil {
		t.Fatalf("final-text candidate: %v", err)
	}
	unbacked := final
	unbacked.Locations = []record.SessionLocation{{Path: "gateway.go", StartLine: 5, EndLine: 6}}
	unbacked.ID = record.SessionCandidateID(unbacked.Title, unbacked.Locations)
	if record.CheckFinalTextCandidate(unbacked, swant) == nil {
		t.Fatal("a final-text candidate its session does not back is accepted")
	}
}

// TC-1644: a session's submissions are checked when the tool call arrives
// with the record's bounds: every submission record.CheckSessionFinding
// refuses, the tool server refuses too, so a finding it accepted passes the
// record and the session writer has no second path that drops findings.
func TestSessionSubmissionsCheckedOnArrival(t *testing.T) {
	base := func() map[string]any { return submit("Forward retries once too often", 5, 6) }
	loc := func(path string, start, end int) []any {
		return []any{map[string]any{"path": path, "start_line": start, "end_line": end}}
	}
	cases := []struct {
		name   string
		change func(map[string]any)
	}{
		{"line 0", func(m map[string]any) { m["locations"] = loc("gateway.go", 0, 1) }},
		{"end before start", func(m map[string]any) { m["locations"] = loc("gateway.go", 6, 5) }},
		{"past the file", func(m map[string]any) { m["locations"] = loc("gateway.go", 5, 100000) }},
		{"outside the snapshot", func(m map[string]any) { m["locations"] = loc("missing.go", 1, 1) }},
		{"path outside the root", func(m map[string]any) { m["locations"] = loc("../gateway.go", 1, 1) }},
		{"no location", func(m map[string]any) { m["locations"] = []any{} }},
		{"title of two lines", func(m map[string]any) { m["title"] = "a\nb" }},
		{"title too long", func(m map[string]any) { m["title"] = strings.Repeat("t", record.MaxSessionTitle+1) }},
		{"blank claim", func(m map[string]any) { m["claim"] = "  " }},
		{"claim too long", func(m map[string]any) { m["claim"] = strings.Repeat("c", record.MaxSessionProse+1) }},
		{"blank reason", func(m map[string]any) { m["reason"] = "" }},
		{"unknown category", func(m map[string]any) { m["category"] = "style" }},
		{"severity info", func(m map[string]any) { m["severity"] = "info" }},
	}
	var replies []string
	step := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		for _, c := range cases {
			m := base()
			c.change(m)
			replies = append(replies, tool(explore.ToolSubmit, m))
		}
		replies = append(replies, tool(explore.ToolSubmit, base()))
		return answered("끝")
	}
	j := modulesJob(t, nil)
	sc := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{step}}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: sc}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: record.TaskSessionPrefix + "d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	want := expectStage(j, record.StageSession)
	// The server also refuses lines past the end of the file, which the
	// record cannot see (the manifest has no line counts).
	for i, c := range cases {
		if !strings.HasPrefix(replies[i], "refused:") {
			t.Errorf("%s: the tool server accepted it: %q", c.name, replies[i])
		}
		m := base()
		c.change(m)
		if record.CheckSessionFinding(submittedFinding(m), want) == nil && c.name != "past the file" {
			t.Errorf("%s: the record accepts what the tool server refused", c.name)
		}
	}
	if !strings.HasPrefix(replies[len(cases)], "accepted:") {
		t.Fatalf("the good submission: %q", replies[len(cases)])
	}
	if rec := readSession(t, j, "d01"); len(rec.Session.Findings) != 1 || record.CheckSessionFinding(rec.Session.Findings[0], want) != nil {
		t.Fatalf("findings %+v", rec.Session.Findings)
	}
}

// submittedFinding is the record finding a submission's arguments would make,
// with the read of gateway.go backing its locations.
func submittedFinding(m map[string]any) record.SessionFinding {
	f := record.SessionFinding{ID: "F1", Title: m["title"].(string), Claim: m["claim"].(string), Reason: m["reason"].(string),
		Category: m["category"].(string), Severity: m["severity"].(string), Message: 1, Call: 1}
	for _, l := range m["locations"].([]any) {
		x := l.(map[string]any)
		f.Locations = append(f.Locations, record.SessionLocation{Path: x["path"].(string), StartLine: x["start_line"].(int), EndLine: x["end_line"].(int), Overlaps: true})
	}
	return f
}
