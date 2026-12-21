package report

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// A direct review run is built around the go vet fixture: session and
// recheck tasks with records written here in the shape the worker writes
// (examples/review/session.json gives the calls). The snapshot holds
// bad/bad.go (shipped code) and bad/bad_test.go, bad/x_test.go (tests).

type testSubmission struct {
	title, claim, category, severity, path string
	start, end                             int
}

type sessionSpec struct {
	slot, outcome, reason string
	submit                []testSubmission
	// reads are the read ranges of bad/bad.go the log serves; searchHits
	// the files a search showed.
	reads      [][2]int
	searchHits []string
	noLog      bool
	logCut     bool
	// noRecord: the task failed before it wrote a record, or with status
	// set ended so without running (reason is then the task's reason).
	noRecord bool
	status   string
}

type recheckSpec struct {
	slot, session, title, outcome string
	// noRecord: the slot's task failed before it wrote a record.
	noRecord bool
	// capped is how many tries of run 1, each a question call the provider
	// stopped at its output cap, came before the answered one (A196).
	capped int
}

type directRun struct {
	f       *fixture
	next    int
	records map[string][]byte
}

func callTemplate(t *testing.T) record.Call {
	t.Helper()
	var ex record.Record
	b, err := os.ReadFile("../../examples/review/session.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &ex); err != nil {
		t.Fatal(err)
	}
	return ex.Calls[1]
}

func newDirectRun(t *testing.T, sessions []sessionSpec, rechecks []recheckSpec, recheckSlots int) *directRun {
	t.Helper()
	return newDirectRunWith(t, sessions, rechecks, recheckSlots, nil, 0)
}

// staticSpec is the record of a static recheck slot: the row (the first
// observation of a go vet finding), its outcome, whether the tool budget
// cut an answer, or no record at all (the task failed or, with status,
// did not run).
type staticSpec struct {
	slot, obs, outcome string
	budgetCut          bool
	noRecord           bool
	status             string
	// otherDigest: the record names another analyzer artifact digest.
	otherDigest bool
}

// The go vet rows the report shows first with four rows: the fixture's
// three and one more product row (fourthRow).
const fourthRow = "obs_aaaaaaaaaaaaaaaaaaaa"

// vetFourRows is the go vet document with a fourth product row.
func vetFourRows(t *testing.T) map[string]any {
	doc := readDoc(t)
	obs := doc["observations"].([]any)
	c := map[string]any{}
	for k, v := range obs[2].(map[string]any) {
		c[k] = v
	}
	loc := map[string]any{}
	for k, v := range c["location"].(map[string]any) {
		loc[k] = v
	}
	loc["start_line"], loc["end_line"] = 11.0, 11.0
	c["id"], c["rule_id"], c["raw_message"], c["location"] = fourthRow, "unusedresult", "result of fmt.Sprintf call not used", loc
	doc["observations"] = append(obs, c)
	doc["parse"].(map[string]any)["observations"] = float64(len(obs) + 1)
	return doc
}

// newDirectRunWith is newDirectRun with static recheck slots (o001..) on a
// go vet document with four product rows; staticSlots 0 keeps the plain
// fixture.
func newDirectRunWith(t *testing.T, sessions []sessionSpec, rechecks []recheckSpec, recheckSlots int, statics []staticSpec, staticSlots int) *directRun {
	t.Helper()
	vet := goVet(t)
	if len(statics) > 0 {
		vet.doc = vetFourRows(t)
	}
	tasks := []taskSpec{vet}
	for _, s := range sessions {
		status := "succeeded"
		if s.outcome != record.SessionCompleted && s.outcome != record.SessionTimeLimit {
			status = "failed"
		}
		tasks = append(tasks, taskSpec{key: record.TaskSessionPrefix + s.slot, status: cmp.Or(s.status, status)})
	}
	byslot := map[string]recheckSpec{}
	for _, k := range rechecks {
		byslot[k.slot] = k
	}
	for i := range recheckSlots {
		slot := record.RecheckSlot(i)
		status := "skipped_policy"
		if k, ok := byslot[slot]; ok {
			status = "failed"
			if record.RecheckAnswered(k.outcome) && !k.noRecord {
				status = "succeeded"
			}
		}
		tasks = append(tasks, taskSpec{key: record.TaskRecheckPrefix + slot, status: status})
	}
	bystatic := map[string]staticSpec{}
	for _, k := range statics {
		bystatic[k.slot] = k
	}
	for i := range staticSlots {
		slot := record.StaticRecheckSlot(i)
		status := "skipped_policy"
		if k, ok := bystatic[slot]; ok {
			status = cmp.Or(k.status, "failed")
			if record.RecheckAnswered(k.outcome) && !k.noRecord {
				status = "succeeded"
			}
		}
		tasks = append(tasks, taskSpec{key: record.TaskRecheckPrefix + slot, status: status})
	}
	d := &directRun{f: newFixture(t, tasks...), next: 0x900, records: map[string][]byte{}}
	reasons := map[string]string{}
	for _, s := range sessions {
		if s.noRecord {
			reasons[record.TaskSessionPrefix+s.slot] = cmp.Or(s.reason, "model_unavailable")
			continue
		}
		rec, log := d.sessionRecord(t, s)
		body := d.encode(t, rec)
		d.records[record.TaskSessionPrefix+s.slot] = body
		d.attach(t, record.TaskSessionPrefix+s.slot, record.MediaType, body)
		if log != nil {
			d.attach(t, record.TaskSessionPrefix+s.slot, explore.SessionLogMediaType, log)
		}
		if rec.Outcome != record.OutcomeAccepted {
			reasons[record.TaskSessionPrefix+s.slot] = rec.FailureReason
		}
	}
	var accepted []testSubmission
	for _, s := range sessions {
		if s.outcome == record.SessionCompleted || s.outcome == record.SessionTimeLimit {
			accepted = append(accepted, s.submit...)
		}
	}
	candidates := len(distinctTitles(accepted))
	for _, k := range rechecks {
		if k.noRecord {
			reasons[record.TaskRecheckPrefix+k.slot] = "model_unavailable"
			continue
		}
		rec, log := d.recheckRecord(t, k, candidates)
		body := d.encode(t, rec)
		d.attach(t, record.TaskRecheckPrefix+k.slot, record.MediaType, body)
		if slices.ContainsFunc(rec.Recheck.Runs, func(r record.RecheckRun) bool { return r.Tools.Calls > 0 }) {
			d.attach(t, record.TaskRecheckPrefix+k.slot, explore.SessionLogMediaType, log)
		}
		if rec.Outcome != record.OutcomeAccepted {
			reasons[record.TaskRecheckPrefix+k.slot] = rec.FailureReason
		}
	}
	for i := range recheckSlots {
		if _, ok := byslot[record.RecheckSlot(i)]; !ok {
			reasons[record.TaskRecheckPrefix+record.RecheckSlot(i)] = "no_recheck_candidate"
		}
	}
	for i := range staticSlots {
		key := record.TaskRecheckPrefix + record.StaticRecheckSlot(i)
		k, ok := bystatic[record.StaticRecheckSlot(i)]
		switch {
		case !ok:
			reasons[key] = "no_static_recheck_row"
		case k.noRecord:
			reasons[key] = cmp.Or(map[string]string{"budget_exhausted": "run_time_budget_exhausted"}[k.status], "model_unavailable")
		default:
			rec, log := d.staticRecord(t, k, 4)
			body := d.encode(t, rec)
			d.attach(t, key, record.MediaType, body)
			if slices.ContainsFunc(rec.Recheck.Runs, func(r record.RecheckRun) bool { return r.Tools.Calls > 0 }) {
				d.attach(t, key, explore.SessionLogMediaType, log)
			}
			if rec.Outcome != record.OutcomeAccepted {
				reasons[key] = rec.FailureReason
			}
		}
	}
	d.setReasons(t, reasons)
	return d
}

func distinctTitles(list []testSubmission) []string {
	var out []string
	for _, s := range list {
		if !slices.Contains(out, s.title) {
			out = append(out, s.title)
		}
	}
	return out
}

func (d *directRun) id() string {
	d.next++
	return fmt.Sprintf("0195f3a0-0000-7000-8000-%012x", d.next)
}

func (d *directRun) encode(t *testing.T, rec record.Record) []byte {
	t.Helper()
	want := record.Expect{Snapshot: d.f.in.Snapshot.ManifestDigest, RunID: d.f.runID, AttemptID: d.f.attempt, Lookup: d.lookup(t)}
	if err := record.Validate(rec, want); err != nil {
		t.Fatalf("test record %s: %v", rec.Stage, err)
	}
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (d *directRun) lookup(t *testing.T) func(string) (string, bool) {
	var m struct {
		Entries []struct{ Path, SHA256 string }
	}
	if err := json.Unmarshal(d.f.in.SourceManifest, &m); err != nil {
		t.Fatal(err)
	}
	return func(p string) (string, bool) {
		for _, e := range m.Entries {
			if e.Path == p {
				return e.SHA256, true
			}
		}
		return "", false
	}
}

func (d *directRun) manifest(t *testing.T) analysis.ResultManifest {
	var rm analysis.ResultManifest
	if err := json.Unmarshal(d.f.in.Bodies[d.f.in.ResultManifest.ID], &rm); err != nil {
		t.Fatal(err)
	}
	return rm
}

// attach adds an artifact to a task in the result manifest.
func (d *directRun) attach(t *testing.T, task, media string, body []byte) {
	t.Helper()
	a := ArtifactRef{ID: d.id(), RunID: d.f.runID, AttemptID: d.f.attempt, Role: "other", MediaType: media, SHA256: domain.Digest(body), SizeBytes: int64(len(body))}
	d.f.in.Artifacts = append(d.f.in.Artifacts, a)
	d.f.in.Bodies[a.ID] = body
	rm := d.manifest(t)
	for i := range rm.Tasks {
		if rm.Tasks[i].Key == task {
			rm.Tasks[i].Artifacts = append(rm.Tasks[i].Artifacts, analysis.ManifestArtifact{ArtifactID: a.ID, Role: a.Role, MediaType: a.MediaType, SHA256: a.SHA256, SizeBytes: a.SizeBytes})
		}
	}
	d.f.setManifest(t, rm)
}

func (d *directRun) setReasons(t *testing.T, reasons map[string]string) {
	t.Helper()
	rm := d.manifest(t)
	for i := range rm.Tasks {
		if r, ok := reasons[rm.Tasks[i].Key]; ok {
			rm.Tasks[i].Reason = &r
		}
	}
	d.f.setManifest(t, rm)
	for i := range d.f.in.Tasks {
		if r, ok := reasons[d.f.in.Tasks[i].Key]; ok {
			d.f.in.Tasks[i].Reason = &r
		}
	}
}

func (d *directRun) base(t *testing.T, stage string) record.Record {
	return record.Record{Schema: record.SchemaVersionSession, Pack: record.PackRef{ID: "review", Version: "2.16.0"}, Snapshot: d.f.in.Snapshot.ManifestDigest,
		RunID: d.f.runID, AttemptID: d.f.attempt, Stage: stage, Outcome: record.OutcomeAccepted, Upstream: []record.Upstream{}, Evidence: []record.Excerpt{},
		Observations: []record.ObservationRef{}, Limitations: []string{}, Calls: []record.Call{}}
}

func (d *directRun) sessionRecord(t *testing.T, s sessionSpec) (record.Record, []byte) {
	t.Helper()
	rec := d.base(t, record.StageSession)
	call := callTemplate(t)
	call.Attempt, call.SessionStep = 1, record.StepFirst
	sess := &record.Session{Key: s.slot, Kind: record.SessionKindCode, ReviewPath: record.PathRef{Setting: "direct", Path: "direct", Reason: "review_path_configured"},
		Areas: []string{"bad"}, Limits: record.SessionLimits{TimeSeconds: 2400, WrapUpPercent: 80, ToolCalls: 800, Bytes: 8 << 20, FollowupSeconds: 600},
		Outcome: s.outcome, Reason: s.reason, Findings: []record.SessionFinding{}, Candidates: []record.SessionCandidate{}, PlainWanted: 2, PlainPlanned: 2}
	accepted := s.outcome == record.SessionCompleted || s.outcome == record.SessionTimeLimit
	if !accepted {
		rec.Outcome, rec.FailureReason = record.OutcomeFailed, s.reason
		call.Outcome, call.Model, call.Version, call.RequestDigest, call.Usage = "model_timeout", "", "", "", nil
	}
	rec.Calls = []record.Call{call}
	var calls []explore.SessionCall
	for _, r := range s.reads {
		calls = append(calls, explore.SessionCall{Call: explore.Call{Tool: explore.ToolRead, Path: "bad/bad.go", StartLine: r[0], EndLine: r[1], EvidenceID: "ev_x", Bytes: 40}, Message: 1})
	}
	if len(s.searchHits) > 0 {
		lines := make([][]int, len(s.searchHits))
		for i := range lines {
			lines[i] = []int{3}
		}
		calls = append(calls, explore.SessionCall{Call: explore.Call{Tool: explore.ToolSearch, Query: "Close", Hits: len(s.searchHits), HitPaths: s.searchHits, HitLines: lines, Bytes: 20}, Message: 1})
	}
	byTitle := map[string]string{}
	for _, x := range s.submit {
		locs := []record.SessionLocation{{Path: x.path, StartLine: x.start, EndLine: x.end, Overlaps: true, Contained: true}}
		id := fmt.Sprintf("F%d", len(sess.Findings)+1)
		sess.Findings = append(sess.Findings, record.SessionFinding{ID: id, Title: x.title, Claim: x.claim, Reason: "the loop reads it", Category: x.category, Severity: x.severity,
			Locations: locs, Message: 1, Call: len(calls) + 1})
		calls = append(calls, explore.SessionCall{Call: explore.Call{Tool: explore.ToolSubmit, Bytes: 10}, Finding: id, Message: 1})
		if !accepted {
			continue
		}
		cid := record.SessionCandidateID(x.title, locs)
		if prior, ok := byTitle[x.title]; ok {
			for i := range sess.Candidates {
				if sess.Candidates[i].ID == prior {
					sess.Candidates[i].Findings = append(sess.Candidates[i].Findings, id)
				}
			}
			continue
		}
		byTitle[x.title] = cid
		sess.Candidates = append(sess.Candidates, record.SessionCandidate{ID: cid, Origin: record.OriginSession, Findings: []string{id}, State: record.ReviewStateUnreviewed})
	}
	if !accepted {
		// A failed session's submissions stay in its record only.
		sess.Findings = []record.SessionFinding{}
	}
	tools := record.SessionTools{Calls: len(calls)}
	for _, c := range calls {
		switch c.Tool {
		case explore.ToolRead:
			tools.Reads++
		case explore.ToolSearch:
			tools.Searches++
		case explore.ToolSubmit:
			tools.Submissions++
		}
		tools.Served++
	}
	var log []byte
	if len(calls) > 0 {
		tools.Digest = explore.SessionDigest(calls)
		doc := explore.SessionLog{SchemaVersion: explore.SessionLogSchema, Digest: tools.Digest, LogCut: s.logCut, Calls: calls}
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if !s.noLog {
			log = b
			tools.LogSHA256 = domain.Digest(b)
		}
		if s.logCut {
			tools.LogCut = true
			rec.Limitations = append(rec.Limitations, record.LimSessionLogCut)
		}
	}
	sess.Tools = tools
	rec.Session = sess
	return rec, log
}

func (d *directRun) recheckRecord(t *testing.T, k recheckSpec, candidates int) (record.Record, []byte) {
	t.Helper()
	rec := d.base(t, record.StageRecheck)
	session := record.TaskSessionPrefix + k.session
	var src record.Record
	if err := json.Unmarshal(d.records[session], &src); err != nil {
		t.Fatal(err)
	}
	var target record.SessionCandidate
	sev := ""
	for _, c := range src.Session.Candidates {
		if f := src.Session.CandidateFinding(c); f != nil && f.Title == k.title {
			target, sev = c, f.Severity
		}
	}
	sha := domain.Digest(d.records[session])
	rec.Upstream = []record.Upstream{{Source: session, State: record.UpstreamAccepted, SHA256: sha}}
	x := &record.Recheck{Slot: k.slot, Target: record.RecheckTarget{Kind: record.RecheckTargetCandidate, Task: session, CandidateID: target.ID, RecordSHA256: sha, Severity: sev},
		Candidates: candidates, RunsPlanned: record.RecheckRuns, Runs: []record.RecheckRun{},
		Limits: record.RecheckLimits{Candidates: record.MaxRecheckSlots, Runs: record.RecheckRuns, QuestionSeconds: 300, AnswerSeconds: 900, FollowupSeconds: 600, WallSeconds: 14400}}
	log := d.fillRecheck(t, &rec, x, k.outcome, false)
	if k.capped > 0 {
		capped := rec.Calls[0]
		capped.Outcome, capped.OutputCap = record.StepOutputCapOutcome, 2000
		calls := slices.Repeat([]record.Call{capped}, k.capped)
		rec.Calls = append(calls, rec.Calls...)
		for i := range rec.Calls {
			rec.Calls[i].Attempt = i + 1
		}
		x.Runs[0].Retried = true
		rec.Limitations = append(rec.Limitations, record.LimRecheckRunRetried, "model_output_cap_reached")
	}
	return rec, log
}

// staticRecord is the record of a static recheck slot on the go vet row
// whose first observation is k.obs.
func (d *directRun) staticRecord(t *testing.T, k staticSpec, rows int) (record.Record, []byte) {
	t.Helper()
	rec := d.base(t, record.StageRecheck)
	sha := ""
	for _, task := range d.manifest(t).Tasks {
		for _, a := range task.Artifacts {
			if task.Key == "go-vet" && a.MediaType == analysis.MediaObservations {
				sha = a.SHA256
			}
		}
	}
	if k.otherDigest {
		sha = strings.Repeat("ab", 32)
	}
	rec.Upstream = []record.Upstream{{Source: "go-vet", State: record.UpstreamAccepted, SHA256: sha}}
	x := &record.Recheck{Slot: k.slot, Target: record.RecheckTarget{Kind: record.RecheckTargetObservation, Task: "go-vet", ObservationID: k.obs, RecordSHA256: sha, Severity: "medium"},
		Candidates: rows, RunsPlanned: record.RecheckRuns, Runs: []record.RecheckRun{},
		Limits: record.RecheckLimits{Candidates: record.MaxRecheckSlots, Runs: record.RecheckRuns, QuestionSeconds: 300, AnswerSeconds: 900, FollowupSeconds: 600, WallSeconds: 14400}}
	log := d.fillRecheck(t, &rec, x, k.outcome, k.budgetCut)
	return rec, log
}

// fillRecheck gives x the runs of outcome (cut: the first run's answers
// ended on the tool budget) and rec their calls, and returns the runs'
// session log.
func (d *directRun) fillRecheck(t *testing.T, recp *record.Record, x *record.Recheck, outcome string, cut bool) []byte {
	t.Helper()
	rec := *recp
	k := struct{ outcome string }{outcome}
	calls := []explore.SessionCall{{Call: explore.Call{Tool: explore.ToolRead, Path: "bad/bad.go", StartLine: 1, EndLine: 5, EvidenceID: "ev_x", Bytes: 40}, Message: 1}}
	logDigest := explore.SessionDigest(calls)
	log, err := json.Marshal(explore.SessionLog{SchemaVersion: explore.SessionLogSchema, Digest: logDigest, Calls: calls})
	if err != nil {
		t.Fatal(err)
	}
	logSHA := domain.Digest(log)
	run := func(n int, outcome, answered, failure string) record.RecheckRun {
		r := record.RecheckRun{Run: n, Outcome: outcome, Answered: answered, Failure: failure, Followups: []string{}, QuestionCount: 2,
			Questions: []record.RecheckQuestion{{Number: 1, Text: "Where is the file closed?"}, {Number: 2, Text: "Which caller reaches it?"}}, Citations: []record.RecheckCitation{}}
		if outcome != record.RunFailed {
			// An answer counts only when code reached the session: each
			// answering run read the first lines of the file it was asked about.
			r.Tools = record.SessionTools{Calls: 1, Reads: 1, Served: 1, FilesRead: 1, Digest: logDigest, LogSHA256: logSHA}
			r.CodeLinesServed = 5
		}
		return r
	}
	switch k.outcome {
	case record.RecheckSupported:
		x.Runs = []record.RecheckRun{run(1, record.RunStands, record.RunStands, ""), run(2, record.RunStands, record.RunStands, "")}
	case record.RecheckInconclusive:
		x.Runs = []record.RecheckRun{run(1, record.RunStands, record.RunStands, ""), run(2, record.RunUndetermined, record.RunUndetermined, "")}
	case record.RecheckRefuted:
		lookup := d.lookup(t)
		blob, _ := lookup("bad/bad.go")
		ev := record.Excerpt{ID: record.ExcerptID(rec.Snapshot, "bad/bad.go", blob, 2, 4), Path: "bad/bad.go", SHA256: blob, Start: 2, End: 4, Kind: "code", Origin: record.OriginCited}
		rec.Evidence = []record.Excerpt{ev}
		r1 := run(1, record.RunRefuted, record.RunRefuted, "")
		r1.Citations = []record.RecheckCitation{{Path: "bad/bad.go", StartLine: 2, EndLine: 4, Valid: true, Overlaps: true, Contained: true, EvidenceID: ev.ID}}
		r1.ReasonText = "The caller closes the file first."
		x.Runs, x.SecondRunSkipped = []record.RecheckRun{r1}, true
	case record.RecheckNotRechecked:
		x.Runs = []record.RecheckRun{run(1, record.RunStands, record.RunStands, ""), run(2, record.RunFailed, "", "model_unavailable")}
		x.Runs[1].Questions, x.Runs[1].QuestionCount = []record.RecheckQuestion{}, 0
		x.Reason = "recheck_run_failed"
	case record.RecheckNotRun:
		x.Reason = "recheck_wall_time"
	}
	x.Outcome = k.outcome
	if !record.RecheckAnswered(k.outcome) {
		rec.Outcome, rec.FailureReason = record.OutcomeFailed, x.Reason
	}
	tmpl := callTemplate(t)
	for _, r := range x.Runs {
		c := tmpl
		c.Role, c.Run, c.SessionStep, c.Attempt = record.StageRecheck, r.Run, record.StepQuestions, len(rec.Calls)+1
		c.PackFiles = []string{"pack.yaml", "recheck-questions.md"}
		rec.Calls = append(rec.Calls, c)
	}
	if cut && len(x.Runs) > 0 {
		x.Runs[0].AnswersCut, x.Runs[0].AnswersBudgetCut = true, true
		rec.Limitations = append(rec.Limitations, record.LimRecheckAnswersBudgetCut)
	}
	rec.Recheck = x
	*recp = rec
	return log
}

func (d *directRun) build(t *testing.T) Report {
	t.Helper()
	return build(t, d.f.in, mustRegistry(t))
}

var (
	leakTitle  = testSubmission{title: "The file handle leaks on error", claim: "When Read fails the handle stays open.", category: "resource_lifecycle", severity: "high", path: "bad/bad.go", start: 3, end: 5}
	raceTitle  = testSubmission{title: "The counter is written without a lock", claim: "Two callers can write it at once.", category: "concurrency", severity: "medium", path: "bad/bad.go", start: 7, end: 7}
	limitTitle = testSubmission{title: "The retry limit is off by one", claim: "It retries once more than configured.", category: "correctness", severity: "low", path: "bad/bad.go", start: 9, end: 10}
	testTitle  = testSubmission{title: "The test helper ignores the error", claim: "The helper drops the error.", category: "test_gap", severity: "low", path: "bad/bad_test.go", start: 2, end: 2}
)

func findingByTitle(r Report, title string) *Finding {
	for i := range r.Findings {
		if r.Findings[i].Title == title {
			return &r.Findings[i]
		}
	}
	return nil
}

// TC-1558: every candidate of the accepted sessions is an AI review finding
// with its recheck. Only a supported one is "문제 의심" and an item to check
// first; refuted and inconclusive ones are reference with their reason, a
// test-code one the recheck did not answer is test code, none is deleted. A candidate two sessions submitted is one
// finding naming both. Severity and category are the model's. A refuted
// finding carries the lines the recheck cited and its questions; the
// code-free export drops the questions.
func TestDirectReviewFindings(t *testing.T) {
	d := newDirectRun(t, []sessionSpec{
		{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle, raceTitle, limitTitle}, reads: [][2]int{{1, 12}}},
		{slot: "d02", outcome: record.SessionTimeLimit, submit: []testSubmission{leakTitle, testTitle}, reads: [][2]int{{1, 4}}},
	}, []recheckSpec{
		{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported},
		{slot: "r002", session: "d01", title: raceTitle.title, outcome: record.RecheckRefuted},
		{slot: "r003", session: "d01", title: limitTitle.title, outcome: record.RecheckInconclusive},
		{slot: "r004", session: "d02", title: testTitle.title, outcome: record.RecheckNotRechecked},
	}, 6)
	r := d.build(t)
	if len(r.Findings) != 4+len(r.Findings)-len(r.CodeReview.FindingIDs) || len(r.CodeReview.FindingIDs) != 4 {
		t.Fatalf("AI review findings %v", r.CodeReview.FindingIDs)
	}
	want := map[string]struct{ outcome, validation, ref, severity, category string }{
		leakTitle.title:  {RecheckOutcomeSupported, "supported", "", "high", "resource_lifecycle"},
		raceTitle.title:  {RecheckOutcomeRefuted, "refuted", RefRecheckRefuted, "medium", "concurrency"},
		limitTitle.title: {RecheckOutcomeInconclusive, "inconclusive", RefRecheckInconclusive, "low", "correctness"},
		testTitle.title:  {RecheckOutcomeNotRechecked, "unreviewed", RefTestCode, "low", "test_gap"},
	}
	for title, w := range want {
		f := findingByTitle(r, title)
		if f == nil || f.Recheck == nil {
			t.Fatalf("no finding %q", title)
		}
		if f.Recheck.Outcome != w.outcome || f.Validation != w.validation || f.Reference != w.ref || f.Severity != w.severity || f.Category != w.category ||
			f.SeverityReason != "AI가 매긴 심각도입니다." {
			t.Errorf("%q: recheck %+v validation %s reference %q severity %s %s", title, *f.Recheck, f.Validation, f.Reference, f.Severity, f.Category)
		}
	}
	leak := findingByTitle(r, leakTitle.title)
	if !reflect.DeepEqual(leak.Recheck.Sessions, []string{"d01", "d02"}) || leak.Recheck.RunsDone != 2 || leak.Recheck.RunsPlanned != 2 {
		t.Errorf("merged candidate %+v", *leak.Recheck)
	}
	if !slices.Contains(r.Summary.Priorities, leak.ID) || r.Summary.ActionableFindings != 1 {
		t.Errorf("supported finding is not an item to check first: %v %d", r.Summary.Priorities, r.Summary.ActionableFindings)
	}
	race := findingByTitle(r, raceTitle.title)
	if len(race.Recheck.RefutingEvidenceIDs) != 1 || !slices.Equal(race.CounterevidenceIDs, race.Recheck.RefutingEvidenceIDs) || race.Recheck.RunsPlanned != 1 ||
		len(race.Recheck.Questions) != 2 {
		t.Fatalf("refuted finding %+v counter %v", *race.Recheck, race.CounterevidenceIDs)
	}
	ev := race.Evidence[len(race.Evidence)-1]
	if ev.ID != race.Recheck.RefutingEvidenceIDs[0] || ev.Location == nil || ev.Location.StartLine != 2 || ev.Location.EndLine != 4 {
		t.Fatalf("refuting evidence %+v", ev)
	}
	if a := r.Summary.Areas; a.CodeReview != 1 || a.ByReason[RefRecheckRefuted] != 1 || a.ByReason[RefRecheckInconclusive] != 1 {
		t.Errorf("areas %+v", *a)
	}
	exampleFiles(t, r, "../../examples/report-direct")
	free := Project(r, false)
	for _, f := range free.Findings {
		if f.Recheck != nil && len(f.Recheck.Questions) != 0 {
			t.Fatalf("code-free export keeps questions of %s", f.ID)
		}
	}
}

// exampleFiles compares the report's stored JSON and Markdown with the
// example (stem.json, stem.md), or rewrites them when
// CODEYE_UPDATE_EXAMPLES=1: examples/report-direct is a direct review run
// with every recheck outcome, built from the go vet fixture.
func exampleFiles(t *testing.T, r Report, stem string) {
	t.Helper()
	body, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	md := RenderMarkdown(r, Digest(body), Korean)
	for path, got := range map[string][]byte{stem + ".json": body, stem + ".md": md} {
		if os.Getenv("CODEYE_UPDATE_EXAMPLES") == "1" {
			if err := os.WriteFile(path, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil || string(want) != string(got) {
			t.Fatalf("%s is not what the builder writes; rerun with CODEYE_UPDATE_EXAMPLES=1 (%v)", path, err)
		}
	}
}

// TC-1559: the counts of a direct run: sessions by outcome, candidates by
// recheck outcome summing to the candidates, the runs, and the path that
// ran. Candidates past the planned recheck slots are not run, with the
// limitation, and do not make the AI review partial by themselves.
func TestDirectReviewCounts(t *testing.T) {
	d := newDirectRun(t, []sessionSpec{
		{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle, raceTitle, limitTitle}, reads: [][2]int{{1, 12}}},
		{slot: "d02", outcome: record.SessionCompleted, submit: []testSubmission{testTitle}, reads: [][2]int{{1, 4}}},
	}, []recheckSpec{
		{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported},
		{slot: "r002", session: "d01", title: raceTitle.title, outcome: record.RecheckRefuted},
	}, 2)
	r := d.build(t)
	cr := r.CodeReview
	if cr.ReviewPath == nil || *cr.ReviewPath != (ReviewPathChoice{Setting: "direct", Path: "direct", Reason: "review_path_configured"}) {
		t.Fatalf("review path %+v", cr.ReviewPath)
	}
	if *cr.Sessions != (SessionCounts{Planned: 2, Accepted: 2, Completed: 2}) {
		t.Errorf("sessions %+v", *cr.Sessions)
	}
	want := RecheckCounts{Candidates: 4, Planned: 2, Answered: 2, Supported: 1, Refuted: 1, NotRun: 2, RunsPlanned: 3, RunsAnswered: 3}
	if *cr.Recheck != want {
		t.Errorf("recheck %+v, want %+v", *cr.Recheck, want)
	}
	if !slices.Contains(r.Limitations, record.LimRecheckOverLimit) || r.Coverage.AIReview.Status != AIReviewPerformed {
		t.Errorf("limitations %v status %s", r.Limitations, r.Coverage.AIReview.Status)
	}
	// Past the slots: product code stays on the default list, test code is
	// test code.
	for f, ref := range map[string]string{limitTitle.title: "", testTitle.title: RefTestCode} {
		if x := findingByTitle(r, f); x.Recheck.Outcome != RecheckOutcomeNotRun || x.Recheck.RunsPlanned != 0 || x.Reference != ref {
			t.Errorf("%q %+v %q", f, *x.Recheck, x.Reference)
		}
	}
	if len(cr.SessionList) != 2 || cr.SessionList[0].Candidates != 3 || cr.SessionList[0].Submissions != 3 || cr.SessionList[0].TimeLimitSeconds != 2400 {
		t.Errorf("session list %+v", cr.SessionList)
	}
	for _, c := range r.Coverage.ReviewCalls {
		if c.Role != record.StageSession && c.Role != record.StageRecheck {
			t.Errorf("call %+v", c)
		}
	}
	if cr.Calls != 2+3 {
		t.Errorf("calls %d", cr.Calls)
	}
}

// TC-1560: the AI review status of a direct run: performed when every
// session was accepted and every planned recheck slot answered, partial
// when a session failed or a slot did not answer, not performed when no
// session was accepted; the run status and verdict follow it as for the
// excerpt path. A direct run without a model is not requested.
func TestDirectReviewStatus(t *testing.T) {
	performed := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle}, reads: [][2]int{{1, 12}}}},
		[]recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported}}, 2).build(t)
	if performed.Coverage.AIReview.Status != AIReviewPerformed || performed.QualityVerdict != VerdictAttention {
		t.Errorf("performed: %s %s %s", performed.Coverage.AIReview.Status, performed.Status, performed.QualityVerdict)
	}
	slotFailed := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle}, reads: [][2]int{{1, 12}}}},
		[]recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckNotRechecked}}, 2).build(t)
	if slotFailed.Coverage.AIReview.Status != AIReviewPartial || slotFailed.Status != StatusPartial || slotFailed.QualityVerdict != VerdictInconclusive {
		t.Errorf("slot failed: %s %s %s", slotFailed.Coverage.AIReview.Status, slotFailed.Status, slotFailed.QualityVerdict)
	}
	oneFailed := newDirectRun(t, []sessionSpec{
		{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle}, reads: [][2]int{{1, 12}}},
		{slot: "d02", outcome: record.SessionFailed, reason: "session_no_result"},
	}, []recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported}}, 1).build(t)
	if oneFailed.Coverage.AIReview.Status != AIReviewPartial || *oneFailed.CodeReview.Sessions != (SessionCounts{Planned: 2, Accepted: 1, Completed: 1, Failed: 1}) {
		t.Errorf("one failed: %s %+v", oneFailed.Coverage.AIReview.Status, *oneFailed.CodeReview.Sessions)
	}
	none := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionFailed, reason: "session_no_result"}, {slot: "d02", noRecord: true, outcome: record.SessionFailed}}, nil, 1).build(t)
	if none.Coverage.AIReview.Status != AIReviewNotPerformed || deref(none.Coverage.AIReview.Reason) != "review_results_not_accepted" || none.Status != StatusPartial {
		t.Errorf("none: %s %v %s", none.Coverage.AIReview.Status, none.Coverage.AIReview.Reason, none.Status)
	}
	// Nothing to recheck: the sessions alone decide.
	empty := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, reads: [][2]int{{1, 2}}}}, nil, 2).build(t)
	if empty.Coverage.AIReview.Status != AIReviewPerformed || empty.CodeReview.Recheck.Candidates != 0 || empty.Status != StatusCompleted {
		t.Errorf("empty: %s %+v %s", empty.Coverage.AIReview.Status, *empty.CodeReview.Recheck, empty.QualityVerdict)
	}
}

// TC-1561: the session coverage holds per file the merged ranges the
// sessions' reads served and which sessions read it, and the shipped code
// files no session read. The exposed files count served reads and search
// results. A log the record does not name in full leaves the coverage
// incomplete: no file is said to be unopened and the exposure is unknown.
func TestDirectReviewCoverage(t *testing.T) {
	r := newDirectRun(t, []sessionSpec{
		{slot: "d01", outcome: record.SessionCompleted, reads: [][2]int{{1, 4}, {3, 8}, {20, 22}}, searchHits: []string{"bad/x_test.go"}},
		{slot: "d02", outcome: record.SessionCompleted, reads: [][2]int{{9, 10}}},
	}, nil, 1).build(t)
	c := r.CodeReview.SessionCoverage
	want := []CoveredFile{{Path: "bad/bad.go", Ranges: []ServedRange{{1, 10}, {20, 22}}, Sessions: []string{"d01", "d02"}}}
	if !c.Complete || !reflect.DeepEqual(c.Files, want) || c.LinesRead != 13 || c.FilesSearched != 1 || c.FilesInScope != 1 || c.NotOpenedFiles == nil || *c.NotOpenedFiles != 0 {
		t.Fatalf("coverage %+v", *c)
	}
	if r.Coverage.LLMExposedFiles == nil || *r.Coverage.LLMExposedFiles != 2 {
		t.Fatalf("exposed %v", r.Coverage.LLMExposedFiles)
	}
	unread := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, searchHits: []string{"bad/bad_test.go"}}}, nil, 1).build(t)
	if c := unread.CodeReview.SessionCoverage; !slices.Equal(c.NotOpened, []string{"bad/bad.go"}) || c.NotOpenedFiles == nil || *c.NotOpenedFiles != 1 {
		t.Fatalf("unread %+v", *c)
	}
	for name, s := range map[string]sessionSpec{
		"no log":  {slot: "d01", outcome: record.SessionCompleted, reads: [][2]int{{1, 4}}, noLog: true},
		"log cut": {slot: "d01", outcome: record.SessionCompleted, reads: [][2]int{{1, 4}}, logCut: true},
	} {
		r := newDirectRun(t, []sessionSpec{s}, nil, 1).build(t)
		c := r.CodeReview.SessionCoverage
		if c.Complete || c.NotOpened != nil || c.NotOpenedFiles != nil || r.Coverage.LLMExposedFiles != nil || !slices.Contains(r.Limitations, LimSessionCoverageIncomplete) {
			t.Errorf("%s: coverage %+v exposed %v limitations %v", name, *c, r.Coverage.LLMExposedFiles, r.Limitations)
		}
	}
}

// TC-1562: compatibility. Rebuilding an excerpt-path run with this builder
// changes nothing but the builder number and the input digest (which holds
// it): testdata/builder39 holds the same examples as builder 39 published
// them, the current ones are what this builder writes. A stored builder-39
// revision of a direct run (direct_review_not_shown) still reads and
// renders as it was.
func TestDirectReviewCompatibility(t *testing.T) {
	for _, name := range []string{"report-folded.json", "report-not-requested.json"} {
		old, now := map[string]any{}, map[string]any{}
		for path, into := range map[string]map[string]any{"testdata/builder39/" + name: old, "testdata/" + name: now} {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(b, &into); err != nil {
				t.Fatal(err)
			}
		}
		if old["builder"].(map[string]any)["version"] != "39" || now["builder"].(map[string]any)["version"] != BuilderVersion {
			t.Fatalf("%s builders %v %v", name, old["builder"], now["builder"])
		}
		for _, doc := range []map[string]any{old, now} {
			delete(doc["builder"].(map[string]any), "version")
			delete(doc["builder"].(map[string]any), "input_digest")
		}
		if !reflect.DeepEqual(old, now) {
			t.Errorf("%s differs beyond the builder number", name)
		}
	}
	// A direct run without static recheck records and without a product-code
	// finding the recheck did not answer: this builder writes what builder
	// 40 wrote (testdata/builder40), but for the version.
	old, now := map[string]any{}, map[string]any{}
	for path, into := range map[string]map[string]any{"testdata/builder40/report-direct.json": old, "../../examples/report-direct.json": now} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &into); err != nil {
			t.Fatal(err)
		}
		delete(into["builder"].(map[string]any), "version")
		delete(into["builder"].(map[string]any), "input_digest")
	}
	if !reflect.DeepEqual(old, now) {
		t.Error("a direct run without static rechecks differs from builder 40 beyond the builder number")
	}
	// A run whose static slots all found no row (every o slot ended
	// no_static_recheck_row) reports what the same run without the slots
	// reports: no static counts, no line, the same findings, counts, status
	// and gaps (its task list names the slots, as it lists every task).
	sessions := []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle, raceTitle}, reads: [][2]int{{1, 12}}}}
	rechecks := []recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported}, {slot: "r002", session: "d01", title: raceTitle.title, outcome: record.RecheckRefuted}}
	without := newDirectRun(t, sessions, rechecks, 2).build(t)
	with := newDirectRunWith(t, sessions, rechecks, 2, nil, 6).build(t)
	if with.CodeReview.StaticRecheck != nil || strings.Contains(string(RenderMarkdown(with, "", Korean)), "정적 분석 결과") && strings.Contains(string(RenderMarkdown(with, "", Korean)), "다시 확인함") {
		t.Errorf("a run without static rows shows static counts %+v", with.CodeReview.StaticRecheck)
	}
	for name, pair := range map[string][2]any{
		"findings":  {without.Findings, with.Findings},
		"summary":   {without.Summary, with.Summary},
		"ai review": {[]any{without.Coverage.AIReview.Status, without.Coverage.AIReview.Reason}, []any{with.Coverage.AIReview.Status, with.Coverage.AIReview.Reason}},
		"verdict":   {without.QualityVerdict, with.QualityVerdict},
		"gaps":      {without.Gaps, with.Gaps},
		"recheck":   {without.CodeReview.Recheck, with.CodeReview.Recheck},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("static slots without rows change the %s: %+v\n%+v", name, pair[0], pair[1])
		}
	}
	if b, err := os.ReadFile("testdata/builder40/report-direct.json"); err != nil {
		t.Fatal(err)
	} else if r, err := Unmarshal(b); err != nil || r.Builder.Version != "40" {
		t.Fatalf("stored builder-40 direct run: %v", err)
	} else if _, err := RenderHTML(r, Digest(b), Korean); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("testdata/builder39/report-direct.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Unmarshal(b)
	if err != nil {
		t.Fatalf("stored builder-39 direct run: %v", err)
	}
	if r.Coverage.AIReview.Status != AIReviewNotPerformed || deref(r.Coverage.AIReview.Reason) != record.LimDirectReviewNotShown || r.CodeReview.Sessions != nil {
		t.Fatalf("stored builder-39 direct run %+v", r.Coverage.AIReview)
	}
	md := string(RenderMarkdown(r, Digest(b), Korean))
	if !strings.Contains(md, "직접 검토 세션의 결과") {
		t.Errorf("the builder-39 direct run no longer says its sessions were not shown")
	}
	if _, err := RenderHTML(r, Digest(b), Korean); err != nil {
		t.Fatal(err)
	}
}

// TC-1563: reading checks the direct review parts against the revision's
// own lists: a recheck or the direct review counts before builder 40, counts
// that do not sum or do not match the findings, an AI review status that
// does not follow them, a reference grade that does not follow the recheck,
// and a recheck on a finding outside a direct review are rejected.
func TestDirectReviewValidation(t *testing.T) {
	r := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle, raceTitle}, reads: [][2]int{{1, 12}}}},
		[]recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported}, {slot: "r002", session: "d01", title: raceTitle.title, outcome: record.RecheckRefuted}}, 2).build(t)
	if err := ValidateStored(r); err != nil {
		t.Fatal(err)
	}
	clone := func() Report {
		b, err := encodeCanonical(r)
		if err != nil {
			t.Fatal(err)
		}
		var x Report
		if err := json.Unmarshal(b, &x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	for name, edit := range map[string]func(*Report){
		"earlier builder":   func(x *Report) { x.Builder.Version = "39" },
		"counts do not sum": func(x *Report) { x.CodeReview.Recheck.Supported++ },
		"sessions":          func(x *Report) { x.CodeReview.Sessions.Failed++ },
		"status": func(x *Report) {
			reason := "required_review_incomplete"
			x.Coverage.AIReview.Status, x.Coverage.AIReview.Reason = AIReviewPartial, &reason
		},
		"grade":              func(x *Report) { findingByTitle(*x, raceTitle.title).Reference = "" },
		"outcome":            func(x *Report) { findingByTitle(*x, raceTitle.title).Recheck.Outcome = RecheckOutcomeSupported },
		"parts apart":        func(x *Report) { x.CodeReview.SessionCoverage = nil },
		"unknown session":    func(x *Report) { findingByTitle(*x, leakTitle.title).Recheck.Sessions = []string{"d05"} },
		"coverage ranges":    func(x *Report) { x.CodeReview.SessionCoverage.Files[0].Ranges[0].End = 0 },
		"session reason":     func(x *Report) { x.CodeReview.SessionList[0].Reason = "session_no_result:d01" },
		"session sum":        func(x *Report) { x.CodeReview.Sessions.NotRun++ },
		"refuting not count": func(x *Report) { findingByTitle(*x, raceTitle.title).CounterevidenceIDs = []string{} },
	} {
		x := clone()
		edit(&x)
		if err := ValidateStored(x); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TC-1573: the Markdown and HTML exports, full and summary, show the
// recheck of each AI review finding, the questions and the refuting lines
// of a refuted one, the two reference labels, the path that ran, the
// list of reviews and what the AI read. TC-1575: their wording uses none
// of the internal words (outside the machine codes a task table quotes).
func TestDirectReviewExports(t *testing.T) {
	body, err := os.ReadFile("../../examples/report-direct.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Unmarshal(body)
	if err != nil {
		t.Fatal(err)
	}
	full := []string{
		"다시 확인: 문제 의심 · 확인 2번 중 2번 답함 · AI 코드 검토 d01, d02에서 찾음",
		"다시 확인한 질문 · Where is the file closed?",
		"다시 확인에서 문제가 아니라는 근거로 든 줄",
		"다시 확인: 문제 아님", "다시 확인: 판단 보류",
		"AI가 저장소를 직접 읽음", "AI 코드 검토 2번 중 2번 결과를 받음",
		"시간 한도에서 마무리", "40분", "AI가 읽은 범위", "제품 코드 파일 1개 중 1개를 읽음",
	}
	for _, detail := range []string{DetailFull, DetailSummary} {
		md := string(RenderMarkdownAt(r, Digest(body), Korean, detail))
		page, err := RenderHTMLAt(r, Digest(body), Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		want := full
		if detail == DetailSummary {
			want = []string{"다시 확인: 문제 의심", "확인 2번 중 2번 답함 · AI 코드 검토 d01, d02에서 찾음"}
		}
		for _, w := range want {
			if !strings.Contains(md, mdText(w)) && !strings.Contains(md, w) {
				t.Errorf("%s markdown lacks %q", detail, w)
			}
			if !strings.Contains(html.UnescapeString(string(page)), w) {
				t.Errorf("%s HTML lacks %q", detail, w)
			}
		}
		// Words outside code spans and anchors: the codes a task table
		// quotes are machine codes, not wording.
		words := regexp.MustCompile("`[^`]*`|<a id=\"[^\"]*\"></a>").ReplaceAllString(md, "")
		for _, internal := range []string{"candidate", "slot", "barrier", "session profile"} {
			if strings.Contains(words, internal) {
				t.Errorf("%s markdown uses %q", detail, internal)
			}
		}
	}
}

// TC-1574: the JSON export carries each finding's recheck, the counts, the
// list of reviews and what the AI read; the code-free export keeps them
// and the refuting place but drops the questions, which quote the model.
func TestDirectReviewJSONExport(t *testing.T) {
	body, err := os.ReadFile("../../examples/report-direct.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Unmarshal(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, includeCode := range []bool{true, false} {
		out, err := Marshal(Project(r, includeCode))
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Findings []struct {
				Recheck *struct {
					Outcome   string   `json:"outcome"`
					Refuting  []string `json:"refuting_evidence_ids"`
					Questions []string `json:"questions"`
				} `json:"recheck"`
			} `json:"findings"`
			CodeReview struct {
				ReviewPath      *ReviewPathChoice `json:"review_path"`
				Sessions        *SessionCounts    `json:"sessions"`
				Recheck         *RecheckCounts    `json:"recheck"`
				SessionList     []DirectSession   `json:"session_list"`
				SessionCoverage *SessionCoverage  `json:"session_coverage"`
			} `json:"code_review"`
		}
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatal(err)
		}
		c := doc.CodeReview
		if c.ReviewPath == nil || c.Sessions == nil || c.Recheck == nil || len(c.SessionList) != 2 || c.SessionCoverage == nil {
			t.Fatalf("code %v: direct parts %+v", includeCode, c)
		}
		rechecked, questions := 0, 0
		for _, f := range doc.Findings {
			if f.Recheck == nil {
				continue
			}
			rechecked++
			questions += len(f.Recheck.Questions)
			if f.Recheck.Outcome == RecheckOutcomeRefuted && len(f.Recheck.Refuting) != 1 {
				t.Errorf("code %v: refuted finding without its refuting lines", includeCode)
			}
		}
		if rechecked != 4 || (questions == 0) == includeCode {
			t.Errorf("code %v: %d rechecked findings, %d questions", includeCode, rechecked, questions)
		}
	}
}

// TC-1573: a product-code candidate the recheck did not reach stays on the
// default list as "다시 확인 못 함" (UnrecheckedListedSince; generator 41
// put it in reference, TestUnrecheckedStoredRevision); a run no review of
// which ended with a result still lists how each ended, after the line that
// says the AI review gave no result.
func TestDirectReviewExportsEdges(t *testing.T) {
	render := func(r Report) []string {
		t.Helper()
		body, err := Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, detail := range []string{DetailFull, DetailSummary} {
			page, err := RenderHTMLAt(r, Digest(body), Korean, detail)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, strings.ReplaceAll(string(RenderMarkdownAt(r, Digest(body), Korean, detail)), "\\", ""), html.UnescapeString(string(page)))
		}
		return out
	}
	notDone := newDirectRun(t, []sessionSpec{
		{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle, raceTitle, limitTitle}, reads: [][2]int{{1, 12}}},
	}, []recheckSpec{
		{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported},
		{slot: "r002", session: "d01", title: raceTitle.title, outcome: record.RecheckRefuted},
	}, 2).build(t)
	if n := notDone.Summary.Areas.ByReason[RefRecheckNotDone]; n != 0 || notDone.Summary.Areas.CodeReview != 2 {
		t.Fatalf("not rechecked product code in reference: %d", n)
	}
	// The summary report puts the name in bold before the runs.
	plain := regexp.MustCompile(`<[^>]+>|\*\*`)
	listed := regexp.MustCompile(`다시 확인 못 함( ·)? AI 코드 검토 d01에서 찾음`)
	for i, page := range render(notDone) {
		if !strings.Contains(page, "다시 확인: 문제 아님 1") || !listed.MatchString(plain.ReplaceAllString(page, "")) {
			t.Errorf("export %d lacks the reference label or the unrechecked finding", i)
		}
	}
	none := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionFailed, reason: "session_no_result"}, {slot: "d02", noRecord: true, outcome: record.SessionFailed}}, nil, 1).build(t)
	for i, page := range render(none)[:2] {
		for _, want := range []string{"AI 코드 검토 2번 중 0번 결과를 받음", "| d01 |", "실패"} {
			if i == 1 {
				want = strings.Trim(strings.ReplaceAll(want, "| ", ""), " |")
			}
			if !strings.Contains(page, want) {
				t.Errorf("export %d of a run without a result lacks %q", i, want)
			}
		}
	}
}

func reviewGaps(r Report) []string {
	var out []string
	for _, g := range r.Gaps {
		if g.Section == SectionCodeReview {
			out = append(out, g.Code+"@"+deref(g.Subject))
		}
	}
	return out
}

// TC-1560: the direct path has no role tasks, so no "AI review tasks not
// planned" gap; each review that ended without a result is a gap of its own.
func TestDirectReviewGaps(t *testing.T) {
	ran := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle}, reads: [][2]int{{1, 12}}}},
		[]recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported}}, 1).build(t)
	if g := reviewGaps(ran); len(g) != 0 {
		t.Errorf("performed direct run has code review gaps %v", g)
	}
	none := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionFailed, reason: "session_no_result"}, {slot: "d02", noRecord: true, outcome: record.SessionFailed}}, nil, 1).build(t)
	if g := reviewGaps(none); !slices.Equal(g, []string{"session_failed@review.session.d01", "session_failed@review.session.d02"}) {
		t.Errorf("failed sessions: gaps %v", g)
	}
}

// TC-1560: a session task that never ran (skipped by policy, unsupported,
// stopped by the time budget before it started) counts as not run with the
// task's reason, not as failed. With the source not approved for the AI the
// review was not requested.
func TestDirectReviewSessionsNotRun(t *testing.T) {
	skipped := func(slot string) sessionSpec {
		return sessionSpec{slot: slot, noRecord: true, status: string(domain.TaskSkippedPolicy), reason: domain.ReasonModelSourceNotApproved, outcome: SessionNotRun}
	}
	notApproved := newDirectRun(t, []sessionSpec{skipped("d01"), skipped("d02")}, nil, 0).build(t)
	if notApproved.Coverage.AIReview.Status != AIReviewNotRequested || *notApproved.CodeReview.Sessions != (SessionCounts{Planned: 2, NotRun: 2}) {
		t.Fatalf("not approved: %s %+v", notApproved.Coverage.AIReview.Status, *notApproved.CodeReview.Sessions)
	}
	for _, x := range notApproved.CodeReview.SessionList {
		if x.Outcome != SessionNotRun || x.Reason != domain.ReasonModelSourceNotApproved {
			t.Errorf("not approved session %+v", x)
		}
	}
	// As a skipped role task, each says why it did not run; the AI review
	// did not run, so the gap count leaves them out.
	if g := reviewGaps(notApproved); !slices.Equal(g, []string{"session_not_run@review.session.d01", "session_not_run@review.session.d02"}) {
		t.Errorf("not requested review: gaps %v", g)
	}
	if _, aiOnly := CountedGaps(notApproved); len(aiOnly) < 2 {
		t.Errorf("not requested review: gaps counted %v", aiOnly)
	}
	if err := ValidateStored(notApproved); err != nil {
		t.Fatal(err)
	}
	// No record says which setting chose the path or why: the report says
	// the path the planned tasks prove and nothing more.
	if p := *notApproved.CodeReview.ReviewPath; p != (ReviewPathChoice{Path: "direct"}) {
		t.Errorf("path choice %+v", p)
	}
	for name, edit := range map[string]func(*ReviewPathChoice){
		"setting without reason": func(p *ReviewPathChoice) { p.Setting = "direct" },
		"reason without setting": func(p *ReviewPathChoice) { p.Reason = "review_path_configured" },
	} {
		b, _ := encodeCanonical(notApproved)
		var x Report
		if err := json.Unmarshal(b, &x); err != nil {
			t.Fatal(err)
		}
		edit(x.CodeReview.ReviewPath)
		if ValidateStored(x) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	stopped := newDirectRun(t, []sessionSpec{
		{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle}, reads: [][2]int{{1, 12}}},
		{slot: "d02", noRecord: true, status: string(domain.TaskBudgetExhausted), reason: "run_time_budget_exhausted", outcome: SessionNotRun},
	}, []recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported}}, 1).build(t)
	if stopped.Coverage.AIReview.Status != AIReviewPartial || *stopped.CodeReview.Sessions != (SessionCounts{Planned: 2, Accepted: 1, Completed: 1, NotRun: 1}) {
		t.Errorf("stopped: %s %+v", stopped.Coverage.AIReview.Status, *stopped.CodeReview.Sessions)
	}
	if g := reviewGaps(stopped); !slices.Equal(g, []string{"session_not_run@review.session.d02"}) {
		t.Errorf("stopped: gaps %v", g)
	}
}

// TC-1559: a candidate past the planned slots was not run, while the one
// whose slot ended without a record was not rechecked: the slots take the
// candidates in the worker's order (severity, then submission order).
func TestDirectReviewSlotOrder(t *testing.T) {
	r := newDirectRun(t, []sessionSpec{
		{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{limitTitle, raceTitle, leakTitle}, reads: [][2]int{{1, 12}}},
	}, []recheckSpec{
		{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported},
		{slot: "r002", session: "d01", title: raceTitle.title, outcome: record.RecheckSupported, noRecord: true},
	}, 2).build(t)
	for title, want := range map[string]string{leakTitle.title: RecheckOutcomeSupported, raceTitle.title: RecheckOutcomeNotRechecked, limitTitle.title: RecheckOutcomeNotRun} {
		if f := findingByTitle(r, title); f == nil || f.Recheck.Outcome != want {
			t.Errorf("%q: want %s, got %+v", title, want, f.Recheck)
		}
	}
	if k := r.CodeReview.Recheck; k.NotRechecked != 1 || k.NotRun != 1 || k.Planned != 2 {
		t.Errorf("counts %+v", *k)
	}
}

// TC-1559: from this builder a supported finding in the reference group
// (here its evidence is all test code) is neither actionable nor an item to
// check first, and does not decide the verdict; an earlier builder's rule
// counted it.
func TestDirectReviewReferenceNotActionable(t *testing.T) {
	r := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{testTitle}, reads: [][2]int{{1, 4}}}},
		[]recheckSpec{{slot: "r001", session: "d01", title: testTitle.title, outcome: record.RecheckSupported}}, 1).build(t)
	f := findingByTitle(r, testTitle.title)
	if f.Validation != ValidationSupported || f.Reference != RefTestCode {
		t.Fatalf("finding %s %q", f.Validation, f.Reference)
	}
	if r.Summary.ActionableFindings != 0 || slices.Contains(r.Summary.Priorities, f.ID) || r.Summary.Areas.CodeReview != 0 || slices.Contains(r.Overview.Opening.Actions, f.ID) {
		t.Errorf("summary %+v verdict %s", r.Summary, r.QualityVerdict)
	}
	if old := ComputeSummaryAt("39", r.Findings, r.Observations); old.ActionableFindings != 1 || !slices.Contains(old.Priorities, f.ID) {
		t.Errorf("builder 39 summary %+v", old)
	}
}

// TC-1573: a review not requested (source not approved for the AI) draws no
// list of reviews or read coverage; a cut list of files not opened says how
// many it leaves out.
func TestDirectReviewExportsNotRequested(t *testing.T) {
	skipped := func(slot string) sessionSpec {
		return sessionSpec{slot: slot, noRecord: true, status: string(domain.TaskSkippedPolicy), reason: domain.ReasonModelSourceNotApproved, outcome: SessionNotRun}
	}
	r := newDirectRun(t, []sessionSpec{skipped("d01"), skipped("d02")}, nil, 0).build(t)
	md := string(RenderMarkdown(r, "", Korean))
	page, err := RenderHTML(r, "", Korean)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{md, html.UnescapeString(string(page))} {
		if strings.Contains(out, "AI가 저장소를 직접 읽은 검토") || strings.Contains(out, "AI가 읽은 범위") {
			t.Error("a review not requested draws the direct block")
		}
	}
	n := 5
	c := CodeReviewSection{ReviewPath: &ReviewPathChoice{Setting: "direct", Path: "direct"}, Sessions: &SessionCounts{}, Recheck: &RecheckCounts{},
		SessionCoverage: &SessionCoverage{Complete: true, FilesInScope: 5, NotOpened: []string{"a.go", "b.go"}, NotOpenedFiles: &n}}
	var text []string
	for _, p := range directParts(Korean, c) {
		for _, q := range p.Parts {
			for _, it := range q.List {
				text = append(text, it.Text)
			}
		}
	}
	if !slices.Contains(text, "외 3개") {
		t.Errorf("not opened list %q", text)
	}
}

// staticRun is a direct run with every static placement: a supported row,
// a refuted one, an inconclusive one whose investigation the tool budget
// cut, and one whose slot ended without a record.
func staticRun(t *testing.T) *directRun {
	return newDirectRunWith(t, []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle}, reads: [][2]int{{1, 12}}}},
		[]recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported}}, 1,
		[]staticSpec{
			{slot: "o001", obs: "obs_8352168de05d1b2815a3", outcome: record.RecheckSupported},
			{slot: "o002", obs: "obs_67f58fb65302db399bb2", outcome: record.RecheckRefuted},
			{slot: "o003", obs: "obs_f0f3d4d047014cdcc1e4", outcome: record.RecheckInconclusive, budgetCut: true},
			{slot: "o004", obs: fourthRow, noRecord: true},
		}, 6)
}

func findingOfObservation(r Report, id string) *Finding {
	for i := range r.Findings {
		if slices.Contains(r.Findings[i].ObservationIDs, id) {
			return &r.Findings[i]
		}
	}
	return nil
}

// TC-1570: a static analysis row the report shows first is placed by its
// recheck alone: supported stays on the default list, refuted and
// inconclusive go to reference with their own reason, a slot without an
// answer leaves the row where it was. The tool's diagnostic is unchanged;
// a moved row carries the recheck, and a refuted one the questions and the
// cited lines. The counts follow the placement.
func TestStaticRecheckPlacement(t *testing.T) {
	r := staticRun(t).build(t)
	exampleFiles(t, r, "../../examples/report-direct-static")
	want := map[string]struct{ outcome, ref string }{
		"obs_8352168de05d1b2815a3": {RecheckOutcomeSupported, ""},
		"obs_67f58fb65302db399bb2": {RecheckOutcomeRefuted, RefRecheckRefuted},
		"obs_f0f3d4d047014cdcc1e4": {RecheckOutcomeInconclusive, RefRecheckInconclusive},
		fourthRow:                  {"", ""},
	}
	vet := readDoc(t)
	messages := map[string]string{}
	for _, o := range vet["observations"].([]any) {
		m := o.(map[string]any)
		messages[m["id"].(string)] = m["raw_message"].(string)
	}
	for id, w := range want {
		f := findingOfObservation(r, id)
		if f == nil {
			t.Fatalf("no finding of %s", id)
		}
		outcome := ""
		if f.Recheck != nil {
			outcome = f.Recheck.Outcome
		}
		if outcome != w.outcome || f.Reference != w.ref {
			t.Errorf("%s: recheck %q reference %q", id, outcome, f.Reference)
		}
		for _, o := range r.Observations {
			if o.ID == id && (o.Reference != w.ref || messages[id] != "" && deref(o.RawMessage) != messages[id]) {
				t.Errorf("%s observation %q %q", id, o.Reference, deref(o.RawMessage))
			}
		}
	}
	refuted := findingOfObservation(r, "obs_67f58fb65302db399bb2")
	if len(refuted.Recheck.RefutingEvidenceIDs) != 1 || len(refuted.Recheck.Questions) != 2 || len(refuted.Recheck.Sessions) != 0 {
		t.Errorf("refuted row recheck %+v", *refuted.Recheck)
	}
	if cut := findingOfObservation(r, "obs_f0f3d4d047014cdcc1e4"); !cut.Recheck.InvestigationCut {
		t.Error("the cut investigation is not shown")
	}
	if o := r.CodeReview.StaticRecheck; o == nil || *o != (StaticRecheckCounts{Rows: 4, Planned: 4, Answered: 3, Supported: 1, Refuted: 1, Inconclusive: 1, NotRechecked: 1,
		RunsPlanned: 7, RunsAnswered: 5, RunsFailed: 0}) {
		t.Errorf("static counts %+v", r.CodeReview.StaticRecheck)
	}
	a := r.Summary.Areas
	if a.StaticAnalysis != 2 || a.ByReason[RefRecheckRefuted] != 1 || a.ByReason[RefRecheckInconclusive] != 1 {
		t.Errorf("areas %+v", *a)
	}
	if r.Coverage.AIReview.Status != AIReviewPartial {
		t.Errorf("a static slot without an answer leaves the review %s", r.Coverage.AIReview.Status)
	}
	// The counts follow the recheck as a candidate's do: the supported row
	// is actionable and checked first, the refuted one is neither actionable
	// nor pending, the inconclusive one and the row without an answer are
	// pending. Builder 40's rule counted every tool row as pending.
	supported := findingOfObservation(r, "obs_8352168de05d1b2815a3")
	if s := r.Summary; s.ActionableFindings != 2 || s.RefutedFindings != 1 || !slices.Contains(s.Priorities, supported.ID) || slices.Contains(s.Priorities, refuted.ID) {
		t.Errorf("summary %+v", s)
	}
	old := ComputeSummaryAt("40", r.Findings, r.Observations)
	if old.RefutedFindings != 0 || old.PendingCandidates != r.Summary.PendingCandidates+2 {
		t.Errorf("builder 40 summary %+v, builder 41 %+v", old, r.Summary)
	}
}

// TC-1571: a static record places a row only when it binds: the digest of
// the analyzer's accepted artifact and an observation of this report; one
// that does not bind places nothing and is a limitation. A row the report
// folds anyway keeps its reason and shows the recheck. A slot the time
// budget stopped is not run. Reading checks the placement and the counts.
func TestStaticRecheckBinding(t *testing.T) {
	session := []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle}, reads: [][2]int{{1, 12}}}}
	candidate := []recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported}}
	r := newDirectRunWith(t, session, candidate, 1, []staticSpec{
		{slot: "o001", obs: "obs_8352168de05d1b2815a3", outcome: record.RecheckRefuted, otherDigest: true},
		{slot: "o002", obs: "obs_bc956c2ff583a31b30fe", outcome: record.RecheckRefuted},
		{slot: "o003", obs: fourthRow, noRecord: true, status: string(domain.TaskBudgetExhausted)},
	}, 4).build(t)
	unbound := findingOfObservation(r, "obs_8352168de05d1b2815a3")
	if unbound.Recheck != nil || unbound.Reference != "" || !slices.Contains(r.Limitations, LimReviewLineage+":review.recheck.o001") {
		t.Errorf("unbound record placed the row: %+v %q %v", unbound.Recheck, unbound.Reference, r.Limitations)
	}
	folded := findingOfObservation(r, "obs_bc956c2ff583a31b30fe")
	if folded.Recheck == nil || folded.Recheck.Outcome != RecheckOutcomeRefuted || folded.Reference != RefTestCode {
		t.Errorf("a folded row: recheck %+v reference %q", folded.Recheck, folded.Reference)
	}
	if o := *r.CodeReview.StaticRecheck; o.Rows != 4 || o.Planned != 3 || o.Refuted != 1 || o.NotRechecked != 1 || o.NotRun != 2 {
		t.Errorf("static counts %+v", o)
	}
	clone := func() Report {
		b, err := encodeCanonical(staticRun(t).build(t))
		if err != nil {
			t.Fatal(err)
		}
		var x Report
		if err := json.Unmarshal(b, &x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	for name, edit := range map[string]func(*Report){
		"earlier builder": func(x *Report) { x.Builder.Version = "40" },
		"counts":          func(x *Report) { x.CodeReview.StaticRecheck.Supported++ },
		"placement": func(x *Report) {
			findingOfObservation(*x, "obs_8352168de05d1b2815a3").Recheck.Outcome = RecheckOutcomeRefuted
		},
		"row without its recheck": func(x *Report) { findingOfObservation(*x, "obs_67f58fb65302db399bb2").Recheck = nil },
		"sessions on a row": func(x *Report) {
			findingOfObservation(*x, "obs_8352168de05d1b2815a3").Recheck.Sessions = []string{"d01"}
		},
	} {
		x := clone()
		edit(&x)
		if err := ValidateStored(x); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TC-1609: a session task the worker kept succeeded although the platform
// ended some of its processes at a limit (the manifest marks them
// stopped_at_limit) is read whole: the manifest is accepted, the session
// counts accepted and time_limit, and the AI review is performed, as the
// task status says.
func TestDirectReviewLimitStoppedSession(t *testing.T) {
	d := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionTimeLimit, submit: []testSubmission{leakTitle}, reads: [][2]int{{1, 12}}}},
		[]recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported}}, 1)
	rm := d.manifest(t)
	code, killed := 0, 143
	for i := range rm.Tasks {
		if rm.Tasks[i].Key != record.TaskSessionPrefix+"d01" {
			continue
		}
		cmd := analysis.ManifestCommand{Argv: []string{"opencode"}, Dir: ".", EnvKeys: []string{}}
		rm.Tasks[i].Executions = []analysis.ManifestExecution{
			{Name: "unreported", Status: "exited", ExitCode: &code, Cleanup: "confirmed", Command: cmd},
			{Name: "unreported", Status: "cancelled", ExitCode: &killed, Reason: "context_cancelled", Cleanup: "confirmed", Command: cmd, StoppedAtLimit: true},
			{Name: "unreported", Status: "cancelled", ExitCode: &killed, Reason: "context_deadline", Cleanup: "confirmed", Command: cmd, StoppedAtLimit: true},
		}
	}
	d.f.setManifest(t, rm)
	r := d.build(t)
	for _, l := range r.Limitations {
		if strings.HasPrefix(l, LimResultManifestRejected) {
			t.Fatalf("manifest rejected: %v", r.Limitations)
		}
	}
	if *r.CodeReview.Sessions != (SessionCounts{Planned: 1, Accepted: 1, TimeLimit: 1}) || r.Coverage.AIReview.Status != AIReviewPerformed {
		t.Fatalf("sessions %+v status %s", *r.CodeReview.Sessions, r.Coverage.AIReview.Status)
	}
	for _, task := range r.Tasks {
		if task.Key == record.TaskSessionPrefix+"d01" && task.Status != "succeeded" {
			t.Fatalf("task %+v", task)
		}
	}
}

// TC-1616: the report builder of a controller that sends session_cap_stops
// reads what such a node writes: a recheck slot whose run 1 was tried three
// times after two question calls stopped at the output cap is answered, the
// capped calls are listed with their outcome and cap, and the report
// passes the published schema.
func TestDirectReviewCapStoppedRecheck(t *testing.T) {
	d := newDirectRun(t, []sessionSpec{{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle}, reads: [][2]int{{1, 12}}}},
		[]recheckSpec{{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported, capped: 2}}, 1)
	r := d.build(t)
	for _, l := range r.Limitations {
		if strings.HasPrefix(l, LimResultManifestRejected) {
			t.Fatalf("manifest rejected: %v", r.Limitations)
		}
	}
	if got := r.CodeReview.Recheck; got == nil || got.Supported != 1 || got.Answered != 1 {
		t.Fatalf("recheck %+v", got)
	}
	capped := 0
	for _, c := range r.Coverage.ReviewCalls {
		if c.Outcome == record.StepOutputCapOutcome {
			if c.OutputCap != 2000 || c.TaskKey != record.TaskRecheckPrefix+"r001" {
				t.Fatalf("call %+v", c)
			}
			capped++
		}
	}
	if capped != 2 {
		t.Fatalf("%d capped calls listed", capped)
	}
	if err := exec.Command("python3", "-c", "import jsonschema, referencing, yaml").Run(); err != nil {
		t.Skip("python3 with jsonschema is required for schema validation")
	}
	body, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", "-c", `import json,sys
sys.path.insert(0,"../../scripts")
from bundle_checks.common import make_validators
make_validators()["report.schema.json"].validate(json.load(sys.stdin))`)
	cmd.Stdin = bytes.NewReader(body)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// unrecheckedRun is a direct run whose recheck answered one candidate
// (supported), ended one slot with one of two runs answered
// (not_rechecked) and had no slot for the third (not_run).
func unrecheckedRun(t *testing.T) Report {
	t.Helper()
	return newDirectRun(t, []sessionSpec{
		{slot: "d01", outcome: record.SessionCompleted, submit: []testSubmission{leakTitle, raceTitle, limitTitle}, reads: [][2]int{{1, 12}}},
	}, []recheckSpec{
		{slot: "r001", session: "d01", title: leakTitle.title, outcome: record.RecheckSupported},
		{slot: "r002", session: "d01", title: raceTitle.title, outcome: record.RecheckNotRechecked},
	}, 2).build(t)
}

// TC-1647: a product-code finding the recheck did not answer stays on the
// default list without a reference reason, unreviewed, named "다시 확인 못
// 함" with the runs that answered ("실행 2개 중 1개 답함"); a finding whose
// slot never started shows the name without runs. Neither is "문제 의심",
// an action item or an item to check first.
func TestUnrecheckedFindingsListed(t *testing.T) {
	r := unrecheckedRun(t)
	race, limit, leak := findingByTitle(r, raceTitle.title), findingByTitle(r, limitTitle.title), findingByTitle(r, leakTitle.title)
	for _, f := range []*Finding{race, limit} {
		if f.Reference != "" || f.Validation != ValidationUnreviewed || !UnrecheckedListed(*f) {
			t.Errorf("%s: reference %q validation %s", f.Title, f.Reference, f.Validation)
		}
		if slices.Contains(r.Summary.Priorities, f.ID) || slices.Contains(r.Overview.Opening.Actions, f.ID) {
			t.Errorf("%s is an item to check first", f.Title)
		}
	}
	if race.Recheck.Outcome != RecheckOutcomeNotRechecked || race.Recheck.RunsDone != 1 || race.Recheck.RunsPlanned != 2 ||
		limit.Recheck.Outcome != RecheckOutcomeNotRun || limit.Recheck.RunsPlanned != 0 {
		t.Fatalf("rechecks %+v %+v", *race.Recheck, *limit.Recheck)
	}
	if UnrecheckedListed(*leak) || r.Summary.ActionableFindings != 1 || !slices.Contains(r.Summary.Priorities, leak.ID) || r.CodeReview.Recheck.Supported != 1 {
		t.Errorf("summary %+v recheck %+v", r.Summary, *r.CodeReview.Recheck)
	}
	if a := r.Summary.Areas; a.CodeReview != 3 || a.ByReason[RefRecheckNotDone] != 0 {
		t.Errorf("areas %+v", *a)
	}
	if got, want := recheckText(Korean, *race), "다시 확인 못 함 · 실행 2개 중 1개 답함 · AI 코드 검토 d01에서 찾음"; got != want {
		t.Errorf("recheck line %q, want %q", got, want)
	}
	if got, want := recheckText(Korean, *limit), "다시 확인 못 함 · AI 코드 검토 d01에서 찾음"; got != want {
		t.Errorf("recheck line %q, want %q", got, want)
	}
	if got := recheckText(Korean, *leak); !strings.Contains(got, "확인 2번 중 2번 답함") {
		t.Errorf("supported recheck line %q", got)
	}
	body, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateStored(r); err != nil {
		t.Fatal(err)
	}
	// examples/report-direct-unrechecked is this run: a supported finding,
	// one the recheck ended with one of two runs answered, one past the
	// slots. The code-free export keeps the placement.
	exampleFiles(t, r, "../../examples/report-direct-unrechecked")
	for _, f := range Project(r, false).Findings {
		if (f.ID == race.ID || f.ID == limit.ID) && !UnrecheckedListed(f) {
			t.Errorf("code-free export moves %s", f.ID)
		}
	}
	for _, detail := range []string{DetailFull, DetailSummary} {
		md := strings.ReplaceAll(string(RenderMarkdownAt(r, Digest(body), Korean, detail)), "\\", "")
		page, err := RenderHTMLAt(r, Digest(body), Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		for i, out := range []string{md, html.UnescapeString(string(page))} {
			if !strings.Contains(out, "실행 2개 중 1개 답함") || !strings.Contains(out, "다시 확인 못 함") || strings.Contains(out, "확인 2번 중 1번 답함") ||
				strings.Contains(out, "확인 0번 중 0번 답함") || strings.Contains(out, "실행 0개") {
				t.Errorf("%s export %d does not name the unrechecked findings with their runs", detail, i)
			}
		}
		// The list of findings states the name where it states a validation,
		// and "문제 의심" counts only the supported finding.
		if !strings.Contains(md, "**The counter is written without a lock** · 다시 확인 못 함 · ") {
			t.Errorf("%s Markdown list does not name the unrechecked finding", detail)
		}
		if !strings.Contains(md, "찾은 문제 3건: 문제 의심 1 · 문제 아님 0 · 판단 보류 0 · 다시 확인 못 함 2") ||
			detail == DetailSummary && !strings.Contains(md, "AI 후보 3건 중 문제 의심·재현됨 1건") {
			t.Errorf("%s Markdown counts more than the supported finding as 문제 의심", detail)
		}
	}
}

// TC-1648: findings the recheck did not answer are pending: with nothing
// to check first and an AI review performed, the conclusion is 보류
// (inconclusive). The rule is generator 42's; generator 41's summary rules
// would have put such a finding on the items to check first.
func TestUnrecheckedFindingsHoldTheVerdict(t *testing.T) {
	findings := []Finding{
		{ID: "review_sc_aaaaaaaaaaaaaaaaaaaa", Severity: "high", Validation: ValidationUnreviewed, Disposition: "open",
			Recheck: &FindingRecheck{Outcome: RecheckOutcomeNotRechecked, RunsDone: 1, RunsPlanned: 2, Sessions: []string{"d01"}}},
		{ID: "review_sc_bbbbbbbbbbbbbbbbbbbb", Severity: "medium", Validation: ValidationUnreviewed, Disposition: "open",
			Recheck: &FindingRecheck{Outcome: RecheckOutcomeNotRun, Sessions: []string{"d01"}}},
	}
	s := ComputeSummaryAt(strconv.Itoa(UnrecheckedListedSince), findings, nil)
	if s.ActionableFindings != 0 || len(s.Priorities) != 0 || s.PendingCandidates != 2 {
		t.Fatalf("summary %+v", s)
	}
	if v := DecideVerdict(StatusCompleted, s, AIReviewPerformed); v != VerdictInconclusive {
		t.Errorf("verdict %s", v)
	}
	if old := ComputeSummaryAt(strconv.Itoa(UnrecheckedListedSince-1), findings, nil); len(old.Priorities) != 2 {
		t.Errorf("generator 41 summary %+v", old)
	}
}

// builder41Unrechecked are the SHA-256 digests of what generator 41 rendered
// for testdata/builder41/report-direct-unrechecked.json (the run of
// unrecheckedRun as generator 41 built it, its two unrechecked findings in
// reference as recheck_not_done).
var builder41Unrechecked = map[string]string{
	"markdown-full":    "eee3c2a438ad0ac0621630be98294eecaff7c40f3cc135af237d2b507d078b24",
	"html-full":        "a5843afee174092ddef4565e9151b28d2010a353cce9d1540f5f5f3b1ad27f05",
	"markdown-summary": "22926edb862ed2a8238be759eec4854b527243e5879a17b91d8e6f6683c952f7",
	"html-summary":     "82c0827e7627fd6a5e0dc90bd197a861b917014986ad8eb8c0b091ee57ff3306",
}

// TC-1649: a generator-41 revision whose unrechecked findings are in
// reference as recheck_not_done reads, validates and renders as it was
// stored; a generator-42 report that sends such a finding to reference,
// and a generator-41 one that lists it, are refused.
func TestUnrecheckedStoredRevision(t *testing.T) {
	body, err := os.ReadFile("testdata/builder41/report-direct-unrechecked.json")
	if err != nil {
		t.Fatal(err)
	}
	old, err := Unmarshal(body)
	if err != nil || old.Builder.Version != "41" {
		t.Fatalf("stored generator-41 revision: %v", err)
	}
	for _, title := range []string{raceTitle.title, limitTitle.title} {
		if f := findingByTitle(old, title); f.Reference != RefRecheckNotDone || UnrecheckedListed(*f) {
			t.Errorf("%s: reference %q", title, f.Reference)
		}
	}
	if old.Summary.Areas.ByReason[RefRecheckNotDone] != 2 {
		t.Errorf("areas %+v", *old.Summary.Areas)
	}
	for _, detail := range []string{DetailFull, DetailSummary} {
		page, err := RenderHTMLAt(old, Digest(body), Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		for kind, out := range map[string][]byte{"markdown-": RenderMarkdownAt(old, Digest(body), Korean, detail), "html-": page} {
			if got := domain.Digest(out); got != builder41Unrechecked[kind+detail] {
				t.Errorf("%s%s of the stored generator-41 revision changed: %s", kind, detail, got)
			}
		}
	}
	listed := old
	listed.Findings = slices.Clone(old.Findings)
	for i := range listed.Findings {
		if listed.Findings[i].Reference == RefRecheckNotDone {
			listed.Findings[i].Reference = ""
		}
	}
	listed.Summary = ComputeSummaryAt(listed.Builder.Version, listed.Findings, listed.Observations)
	listed.Summary.Areas = computeAreas(listed)
	if err := ValidateStored(listed); err == nil || !strings.Contains(err.Error(), "recheck grade") {
		t.Errorf("a generator-41 revision that lists an unrechecked finding: %v", err)
	}
	now := unrecheckedRun(t)
	now.Findings = slices.Clone(now.Findings)
	findingByTitle(now, raceTitle.title).Reference = RefRecheckNotDone
	now.Summary = ComputeSummaryAt(now.Builder.Version, now.Findings, now.Observations)
	now.Summary.Areas = computeAreas(now)
	if err := ValidateStored(now); err == nil || !strings.Contains(err.Error(), "recheck grade") {
		t.Errorf("a generator-42 report with recheck_not_done: %v", err)
	}
}
