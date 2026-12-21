package report

import (
	"cmp"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// DirectReviewSince is the first builder that shows the direct review path
// (docs/REPORT.md#직접-검토, A187): every candidate of the run's accepted
// sessions becomes an AI review finding with the outcome of its recheck
// (Finding.Recheck), the code review section counts the sessions and the
// rechecks (code_review.sessions, code_review.recheck), names the path that
// ran (code_review.review_path), lists the sessions (session_list) and what
// their tools served (session_coverage), and the AI review status follows
// those counts (directReview.status). Earlier builders showed none of it
// (direct_review_not_shown).
const DirectReviewSince = 40

// Recheck outcomes of a direct review finding (Finding.Recheck.Outcome).
// The first three are a recheck's answered outcomes; not_rechecked is a
// candidate whose recheck slot ended without an answer (a failed run, a
// cancelled or uncertain task, a record the report could not use);
// not_run is a candidate past the recheck limit or past the recheck phase's
// wall time.
const (
	RecheckOutcomeSupported    = record.RecheckSupported
	RecheckOutcomeRefuted      = record.RecheckRefuted
	RecheckOutcomeInconclusive = record.RecheckInconclusive
	RecheckOutcomeNotRechecked = record.RecheckNotRechecked
	RecheckOutcomeNotRun       = record.RecheckNotRun
)

// FindingRecheckOutcomes are the outcomes in documentation order.
var FindingRecheckOutcomes = []string{RecheckOutcomeSupported, RecheckOutcomeRefuted, RecheckOutcomeInconclusive, RecheckOutcomeNotRechecked, RecheckOutcomeNotRun}

// UnrecheckedListedSince is the first builder that keeps a direct review
// finding the recheck did not answer (not_rechecked, not_run) on the default
// list (docs/REPORT.md#직접-검토, A198): no reference reason, validation
// unreviewed, shown as "다시 확인 못 함" with the runs that answered. It is
// pending, never an action item or an item to check first. Earlier builders
// sent it to reference as recheck_not_done.
const UnrecheckedListedSince = 42

// UnrecheckedListed reports a direct review finding on the default list
// whose recheck did not answer. Only a finding some session found carries
// sessions (a static analysis row has none), and before
// UnrecheckedListedSince such a finding always had a reference reason, so
// the stored placement alone tells it.
func UnrecheckedListed(f Finding) bool {
	x := f.Recheck
	return x != nil && len(x.Sessions) > 0 && (x.Outcome == RecheckOutcomeNotRechecked || x.Outcome == RecheckOutcomeNotRun) && f.Reference == ""
}

// Reference reasons of direct review findings (grade.go): the recheck found
// it is not a problem, could not decide, or (before UnrecheckedListedSince)
// did not get to it.
const (
	RefRecheckRefuted      = "recheck_refuted"
	RefRecheckInconclusive = "recheck_inconclusive"
	RefRecheckNotDone      = "recheck_not_done"
)

// MaxNotOpenedListed bounds the in-scope files the session coverage lists as
// never opened; NotOpenedFiles counts them all.
const MaxNotOpenedListed = 200

// FindingRecheck is what the recheck did with a direct review finding's
// candidate. Outcome is one of FindingRecheckOutcomes. RunsPlanned is the
// runs its recheck slot planned (two, one when the first refuted with a
// valid citation, none for a candidate without a slot); RunsDone those that
// ended with an answer. RefutingEvidenceIDs are the finding's code evidence
// a refuting run cited (valid, served citations; also in
// counterevidence_ids). Questions are the neutral questions of the run that
// refuted it (model text; the code-free export drops them). Sessions are
// the session slots (d01..d06) that submitted the candidate.
type FindingRecheck struct {
	Outcome             string   `json:"outcome"`
	RunsDone            int      `json:"runs_done"`
	RunsPlanned         int      `json:"runs_planned"`
	RefutingEvidenceIDs []string `json:"refuting_evidence_ids"`
	Questions           []string `json:"questions,omitempty"`
	Sessions            []string `json:"sessions"`
	// InvestigationCut: a run's answers ended on the session's tool budget
	// and its conclusion stands on what it read by then
	// (record.RecheckRun.AnswersBudgetCut; StaticRecheckSince).
	InvestigationCut bool `json:"investigation_cut,omitempty"`
}

// ReviewPathChoice is the review path that ran and why: the setting
// (direct or auto), the path (direct) and the worker's reason code.
type ReviewPathChoice struct {
	Setting string `json:"setting,omitempty"`
	Path    string `json:"path"`
	Reason  string `json:"reason,omitempty"`
}

// SessionCounts count the planned session tasks by how they ended. Accepted
// is Completed plus TimeLimit; the six outcomes sum to Planned. A task
// without a usable record counts by its task status: one that did not run
// (skipped by policy, unsupported, stopped by the run's time budget before
// it started) is NotRun, a cancelled one Cancelled, any other Failed.
type SessionCounts struct {
	Planned          int `json:"planned"`
	Accepted         int `json:"accepted"`
	Completed        int `json:"completed"`
	TimeLimit        int `json:"time_limit"`
	Failed           int `json:"failed"`
	Cancelled        int `json:"cancelled"`
	RecoveryRequired int `json:"recovery_required"`
	NotRun           int `json:"not_run"`
}

// SessionNotRun is the outcome of a session task that ended without
// running: the record has no such outcome, the task status says it.
const SessionNotRun = "not_run"

// sessionOutcomes are the outcomes a session list entry may carry.
var sessionOutcomes = append(slices.Clone(record.SessionOutcomes), SessionNotRun)

// sessionDidNotRun reports a task status of a task that never started.
func sessionDidNotRun(status string) bool {
	switch domain.TaskStatus(status) {
	case domain.TaskSkippedPolicy, domain.TaskUnsupported, domain.TaskBudgetExhausted:
		return true
	}
	return false
}

// RecheckCounts count the run's candidates by their recheck outcome and the
// recheck runs by how they ended. Candidates are the distinct candidates of
// the accepted sessions; Planned the recheck slots that had a candidate
// (at most record.MaxRecheckSlots); Answered the slots that ended
// supported, refuted or inconclusive. The five outcome counts sum to
// Candidates. RunsPlanned are the runs the planned slots needed (two each,
// one where the first run refuted); RunsAnswered those that ended with an
// answer, RunsFailed those that failed; the rest were not sent.
type RecheckCounts struct {
	Candidates   int `json:"candidates"`
	Planned      int `json:"planned"`
	Answered     int `json:"answered"`
	Supported    int `json:"supported"`
	Refuted      int `json:"refuted"`
	Inconclusive int `json:"inconclusive"`
	NotRechecked int `json:"not_rechecked"`
	NotRun       int `json:"not_run"`
	RunsPlanned  int `json:"runs_planned"`
	RunsAnswered int `json:"runs_answered"`
	RunsFailed   int `json:"runs_failed"`
}

// DirectSession is one planned session task: its slot, kind and outcome
// (SessionCounts' outcomes) with the record's reason, time limit, starting
// areas and tool counts, the candidates it made and what it could not keep.
// A session without a usable record carries only key, kind "", outcome and
// the task's reason.
type DirectSession struct {
	Key                  string   `json:"key"`
	Kind                 string   `json:"kind"`
	Outcome              string   `json:"outcome"`
	Reason               string   `json:"reason,omitempty"`
	TimeLimitSeconds     int      `json:"time_limit_seconds"`
	Areas                []string `json:"areas"`
	ToolCalls            int      `json:"tool_calls"`
	Reads                int      `json:"reads"`
	Searches             int      `json:"searches"`
	Submissions          int      `json:"submissions"`
	Candidates           int      `json:"candidates"`
	FindingsDropped      int      `json:"findings_dropped,omitempty"`
	FinalTextUnsubmitted int      `json:"final_text_unsubmitted,omitempty"`
}

// ServedRange is a merged line range a session's reads served.
type ServedRange struct {
	Start int `json:"start_line"`
	End   int `json:"end_line"`
}

// CoveredFile is a file the sessions' reads served: the merged ranges and
// the sessions that read it.
type CoveredFile struct {
	Path     string        `json:"path"`
	Ranges   []ServedRange `json:"ranges"`
	Sessions []string      `json:"sessions"`
}

// SessionCoverage is what the sessions' tools served, read from their tool
// logs: per file the merged served line ranges and the sessions that read
// it, and the shipped code files of the snapshot no session read. It says
// what was served, never what was understood or reviewed. Complete is false
// when a session may have called tools whose log the report does not hold
// whole (no log, a log the record does not name, a cut log): Files then
// hold what the logs show and NotOpened and NotOpenedFiles are absent.
// FilesSearched counts the files a search showed lines of that no read
// served.
type SessionCoverage struct {
	Complete       bool          `json:"complete"`
	FilesInScope   int           `json:"files_in_scope"`
	FilesRead      int           `json:"files_read"`
	FilesSearched  int           `json:"files_searched"`
	LinesRead      int           `json:"lines_read"`
	Files          []CoveredFile `json:"files"`
	NotOpened      []string      `json:"not_opened,omitempty"`
	NotOpenedFiles *int          `json:"not_opened_files,omitempty"`
}

// directReview is what composeDirect derived; the sections store it.
type directReview struct {
	path     ReviewPathChoice
	sessions SessionCounts
	recheck  RecheckCounts
	list     []DirectSession
	coverage SessionCoverage
	// static is the recheck of the static analysis rows (StaticRecheckSince);
	// nil when the run planned none.
	static *StaticRecheckCounts
}

// status is the AI review status of a direct run: performed when every
// planned session was accepted and every planned recheck slot ended with an
// answer, not performed when no session was accepted, partial otherwise.
// Candidates past the recheck limit are a limitation, not a part of the
// status.
func (d *directReview) status() (string, *string) {
	return directStatus(d.sessions, d.recheck, d.static)
}

// directStatus decides the status from the counts. A static recheck slot
// is planned recheck work as a candidate slot is.
func directStatus(s SessionCounts, k RecheckCounts, o *StaticRecheckCounts) (string, *string) {
	if o != nil {
		k.Planned += o.Planned
		k.Answered += o.Answered
	}
	reason := func(x string) *string { return &x }
	switch {
	case s.Accepted == 0:
		return AIReviewNotPerformed, reason("review_results_not_accepted")
	case s.Accepted == s.Planned && k.Answered == k.Planned:
		return AIReviewPerformed, nil
	}
	return AIReviewPartial, reason("required_review_incomplete")
}

// Limitations of the direct review report.
const (
	// LimSessionCoverageIncomplete: a session may have called tools whose
	// log the report does not hold whole; the coverage and the exposed
	// files are not complete.
	LimSessionCoverageIncomplete = "session_coverage_incomplete"
)

// directCandidate is one candidate of the run (merged by ID across the
// sessions): the session that gives its text (the first slot), its texts
// and the slots that submitted it.
type directCandidate struct {
	id       string
	session  *record.Record
	title    string
	claim    string
	reason   string
	category string
	severity string
	locs     []record.SessionLocation
	slots    []string
	// the recheck's outcome and runs; rec is nil without a usable record.
	rec *record.Record
}

// composeDirect turns the direct review records into findings, counts,
// the session list and the session coverage, and lists their calls. It
// does nothing for a run without session tasks. entries are the snapshot's
// included files and their SHA-256.
func composeDirect(r *Report, states map[string]*taskState, limits *stringSet, entries map[string]string) {
	var sessionKeys, recheckKeys, staticKeys []string
	for k := range states {
		if _, ok := record.SessionTask(k); ok {
			sessionKeys = append(sessionKeys, k)
		} else if slot, ok := record.RecheckTask(k); ok && record.StaticSlot(slot) {
			staticKeys = append(staticKeys, k)
		} else if ok {
			recheckKeys = append(recheckKeys, k)
		}
	}
	if len(sessionKeys) == 0 {
		return
	}
	sort.Strings(sessionKeys)
	sort.Strings(recheckKeys)
	sort.Strings(staticKeys)
	d := &directReview{list: []DirectSession{}}
	usable := func(st *taskState) *record.Record {
		if st == nil || st.rejected || st.reviewResult == nil || st.reviewResult.Record == nil {
			return nil
		}
		return st.reviewResult.Record
	}
	// The calls of every decoded record, as composeReviews lists the excerpt
	// path's: a model request was made and cost something.
	for _, k := range slices.Concat(sessionKeys, recheckKeys, staticKeys) {
		st := states[k]
		if st == nil || st.reviewResult == nil || st.reviewResult.Record == nil {
			continue
		}
		for _, c := range st.reviewResult.Record.Calls {
			r.Coverage.ReviewCalls = append(r.Coverage.ReviewCalls, ReviewCall{Role: c.Role, Model: c.Model, Effort: c.Effort, OutputCap: c.OutputCap,
				OutputRecovered: recoveredCodes(c), Version: c.Version, PackDigest: c.PackDigest, RequestDigest: c.RequestDigest, Outcome: c.Outcome,
				PackID: c.PackID, PackVersion: c.PackVersion, TaskKey: k,
				ProviderStatus: c.ProviderStatus, ProviderError: c.ProviderError, ProviderEarlier: c.ProviderEarlier})
		}
	}
	// Sessions: outcome, list entry, candidates.
	byID := map[string]*directCandidate{}
	var order []string
	for _, k := range sessionKeys {
		st := states[k]
		slot, _ := record.SessionTask(k)
		rec := usable(st)
		item := DirectSession{Key: slot, Areas: []string{}}
		d.sessions.Planned++
		if rec == nil {
			switch {
			case sessionDidNotRun(st.facts.Status):
				item.Outcome = SessionNotRun
			case st.facts.Status == string(domain.TaskCancelled):
				item.Outcome = record.SessionCancelled
			default:
				item.Outcome = record.SessionFailed
			}
			item.Reason = deref(st.facts.Reason)
		} else {
			s := rec.Session
			if d.path.Path == "" {
				d.path = ReviewPathChoice{Setting: s.ReviewPath.Setting, Path: s.ReviewPath.Path, Reason: s.ReviewPath.Reason}
			}
			item.Kind, item.Outcome, item.Reason = s.Kind, s.Outcome, s.Reason
			if item.Reason == "" {
				item.Reason = rec.FailureReason
			}
			item.TimeLimitSeconds = s.Limits.TimeSeconds
			item.Areas = append(item.Areas, s.Areas...)
			item.ToolCalls, item.Reads, item.Searches, item.Submissions = s.Tools.Calls, s.Tools.Reads, s.Tools.Searches, s.Tools.Submissions
			item.Candidates, item.FindingsDropped, item.FinalTextUnsubmitted = len(s.Candidates), s.FindingsDropped, s.FinalTextUnsubmitted
			if s.Outcome == record.SessionCompleted || s.Outcome == record.SessionTimeLimit {
				for _, c := range s.Candidates {
					x := byID[c.ID]
					if x == nil {
						x = &directCandidate{id: c.ID, session: rec}
						if f := s.CandidateFinding(c); f != nil {
							x.title, x.claim, x.reason, x.category, x.severity, x.locs = f.Title, f.Claim, f.Reason, f.Category, f.Severity, f.Locations
						} else {
							x.title, x.claim, x.reason, x.category, x.severity, x.locs = c.Title, c.Claim, c.Reason, c.Category, c.Severity, c.Locations
						}
						byID[c.ID] = x
						order = append(order, c.ID)
					}
					x.slots = append(x.slots, slot)
				}
			}
		}
		switch item.Outcome {
		case record.SessionCompleted:
			d.sessions.Completed++
		case record.SessionTimeLimit:
			d.sessions.TimeLimit++
		case record.SessionCancelled:
			d.sessions.Cancelled++
		case record.SessionRecoveryRequired:
			d.sessions.RecoveryRequired++
		case SessionNotRun:
			d.sessions.NotRun++
		default:
			d.sessions.Failed++
		}
		d.list = append(d.list, item)
	}
	d.sessions.Accepted = d.sessions.Completed + d.sessions.TimeLimit
	if d.path.Path == "" {
		// No session left a usable record: the path is what was planned.
		// The planned session tasks prove the path; which setting chose it
		// and why only a record says (StaticRecheckSince: unknown, absent).
		d.path = ReviewPathChoice{Path: "direct"}
	}
	// Rechecks: bind each usable record to its candidate.
	sessionSHA := map[string]string{}
	for _, k := range sessionKeys {
		if st := states[k]; usable(st) != nil && st.reviewResult.Record.Accepted() {
			sessionSHA[k] = st.decodedSHA[record.MediaType]
		}
	}
	slotsWithoutRecord, notRunSlots := 0, 0
	planned := 0
	if len(recheckKeys) > 0 {
		planned = min(len(byID), record.MaxRecheckSlots, len(recheckKeys))
	}
	// Slot k took the k-th candidate in the worker's recheck order
	// (internal/worker/review/recheck.go): severity high, medium, low, any
	// other, then the order the accepted sessions submitted them, then ID.
	slotOf := map[string]int{}
	for i, id := range recheckOrder(order, byID) {
		slotOf[id] = i
	}
	slotEnded := make([]string, planned) // "" bound, else how the slot ended
	for i, k := range recheckKeys {
		if i >= planned {
			break
		}
		rec := usable(states[k])
		var target *directCandidate
		if rec != nil {
			t := rec.Recheck.Target
			target = byID[t.CandidateID]
			if t.Kind != record.RecheckTargetCandidate || target == nil || target.rec != nil || sessionSHA[t.Task] == "" || sessionSHA[t.Task] != t.RecordSHA256 ||
				!slices.Contains(target.slots, strings.TrimPrefix(t.Task, record.TaskSessionPrefix)) || rec.Recheck.Candidates != len(byID) {
				limits.add(LimReviewLineage + ":" + k)
				states[k].lineageRejected = true
				target = nil
			}
		}
		if target == nil {
			// A slot the recheck phase's wall time stopped before it
			// started ends budget_exhausted: its candidate was not run.
			if st := states[k]; rec == nil && st.facts.Status == string(domain.TaskBudgetExhausted) {
				notRunSlots++
				slotEnded[i] = RecheckOutcomeNotRun
			} else {
				slotsWithoutRecord++
				slotEnded[i] = RecheckOutcomeNotRechecked
			}
			continue
		}
		target.rec = rec
	}
	d.recheck.Candidates, d.recheck.Planned = len(byID), planned
	if len(byID) > planned && planned > 0 {
		limits.add(record.LimRecheckOverLimit)
	}
	// Findings, in the order the sessions submitted them.
	evidenceSHA := func(path string) string { return entries[path] }
	for _, id := range order {
		x := byID[id]
		f, rc := directFinding(r.Inputs.SnapshotID, x, evidenceSHA)
		// A candidate without a usable record is the one its slot in the
		// recheck order took: past the planned slots it was not run, in a
		// slot the wall time stopped before it started likewise, in a slot
		// that ended without a usable record it was not rechecked.
		if x.rec == nil {
			rc.Outcome = RecheckOutcomeNotRun
			if i := slotOf[x.id]; i < planned && slotEnded[i] == RecheckOutcomeNotRechecked {
				rc.Outcome = RecheckOutcomeNotRechecked
			}
		}
		switch rc.Outcome {
		case RecheckOutcomeSupported:
			d.recheck.Supported++
		case RecheckOutcomeRefuted:
			d.recheck.Refuted++
		case RecheckOutcomeInconclusive:
			d.recheck.Inconclusive++
		case RecheckOutcomeNotRun:
			d.recheck.NotRun++
		default:
			d.recheck.NotRechecked++
		}
		d.recheck.RunsPlanned += rc.RunsPlanned
		d.recheck.RunsAnswered += rc.RunsDone
		if x.rec != nil {
			for _, run := range x.rec.Recheck.Runs {
				if run.Outcome == record.RunFailed {
					d.recheck.RunsFailed++
				}
			}
		}
		f.Recheck = &rc
		f.Validation = recheckValidation(rc.Outcome)
		r.Findings = append(r.Findings, f)
	}
	// Planned slots that left no usable record planned their two runs.
	d.recheck.RunsPlanned += (slotsWithoutRecord + notRunSlots) * record.RecheckRuns
	d.recheck.Answered = d.recheck.Supported + d.recheck.Refuted + d.recheck.Inconclusive
	if len(staticKeys) > 0 {
		d.static = composeStatic(r, states, limits, staticKeys, evidenceSHA)
	}
	d.coverage, r.Coverage.LLMExposedFiles = sessionCoverage(states, sessionKeys, slices.Concat(recheckKeys, staticKeys), entries)
	if !d.coverage.Complete {
		limits.add(LimSessionCoverageIncomplete)
	}
	r.direct = d
}

// recheckOf is what a usable recheck record did with the finding f: the
// combined outcome (a slot ended cancelled or recovery_required is not
// rechecked), the runs it planned and answered, whether the tool budget cut
// an investigation, and for a refuted target the questions of the refuting
// run and the lines it cited, which become f's counterevidence.
func recheckOf(f *Finding, rec *record.Record, snapshot string, sha func(string) string) FindingRecheck {
	rc := FindingRecheck{RefutingEvidenceIDs: []string{}, Sessions: []string{}}
	k := rec.Recheck
	rc.Outcome = k.Outcome
	if !record.RecheckAnswered(k.Outcome) && k.Outcome != record.RecheckNotRun {
		// cancelled and recovery_required are a slot without an answer.
		rc.Outcome = RecheckOutcomeNotRechecked
	}
	rc.RunsPlanned = k.RunsPlanned
	if k.SecondRunSkipped {
		rc.RunsPlanned = 1
	}
	cited := map[string]record.Excerpt{}
	for _, e := range rec.Evidence {
		cited[e.ID] = e
	}
	for _, run := range k.Runs {
		if run.Outcome != record.RunFailed {
			rc.RunsDone++
		}
		if run.Outcome != record.RunRefuted || k.Outcome != record.RecheckRefuted {
			continue
		}
		for _, c := range run.Citations {
			e, ok := cited[c.EvidenceID]
			if c.Valid && c.EvidenceID == "" {
				// A valid citation longer than the record keeps as an
				// excerpt (record.MaxCitedLines): its place, without code.
				blob := sha(c.Path)
				e, ok = record.Excerpt{ID: record.ExcerptID(rec.Snapshot, c.Path, blob, c.StartLine, c.EndLine), Path: c.Path, SHA256: blob,
					Start: c.StartLine, End: c.EndLine, Kind: cmp.Or(record.SourceKind(c.Path), "document")}, blob != ""
			}
			if !ok || slices.Contains(rc.RefutingEvidenceIDs, e.ID) {
				continue
			}
			rc.RefutingEvidenceIDs = append(rc.RefutingEvidenceIDs, e.ID)
			if !slices.ContainsFunc(f.Evidence, func(x Evidence) bool { return x.ID == e.ID }) {
				loc := Location{SnapshotID: snapshot, Path: e.Path, StartLine: e.Start, EndLine: e.End}
				f.Evidence = append(f.Evidence, Evidence{ID: e.ID, Kind: directEvidenceKind(e.Kind), Description: "다시 확인에서 문제가 아니라는 근거로 든 줄", Location: &loc, BlobSHA256: e.SHA256})
			}
		}
		if len(rc.Questions) == 0 {
			for _, q := range run.Questions {
				rc.Questions = append(rc.Questions, q.Text)
			}
		}
	}
	f.CounterevidenceIDs = append(f.CounterevidenceIDs, rc.RefutingEvidenceIDs...)
	for _, run := range rec.Recheck.Runs {
		rc.InvestigationCut = rc.InvestigationCut || run.AnswersBudgetCut
	}
	return rc
}

// recheckOrder is the candidates in the order the worker assigns recheck
// slots: by severity (high, medium, low, any other), then submission order,
// then ID.
func recheckOrder(order []string, byID map[string]*directCandidate) []string {
	rank := map[string]int{"high": 0, "medium": 1, "low": 2}
	rankOf := func(sev string) int {
		if r, ok := rank[sev]; ok {
			return r
		}
		return len(rank)
	}
	out := slices.Clone(order)
	pos := map[string]int{}
	for i, id := range order {
		pos[id] = i
	}
	sort.SliceStable(out, func(a, b int) bool {
		x, y := byID[out[a]], byID[out[b]]
		if ra, rb := rankOf(x.severity), rankOf(y.severity); ra != rb {
			return ra < rb
		}
		if pos[x.id] != pos[y.id] {
			return pos[x.id] < pos[y.id]
		}
		return x.id < y.id
	})
	return out
}

// recheckValidation is the finding validation a recheck outcome gives:
// supported and refuted as decided, inconclusive as undecided, and a
// candidate no recheck answered stays unreviewed.
func recheckValidation(outcome string) string {
	switch outcome {
	case RecheckOutcomeSupported, RecheckOutcomeRefuted, RecheckOutcomeInconclusive:
		return outcome
	}
	return ValidationUnreviewed
}

// directFinding is the finding of one candidate: the model's title, claim,
// reason, category and severity as the session submitted them (the model's
// values, not measured facts), its locations as code evidence, and the
// recheck's outcome with the code a refuting run cited.
func directFinding(snapshot string, x *directCandidate, sha func(string) string) (Finding, FindingRecheck) {
	title := x.title
	if utf8.RuneCountInString(title) < 5 {
		title = shortTitlePrefix + title
	}
	category, severity, severityReason := x.category, x.severity, "AI가 매긴 심각도입니다."
	if !categories[category] {
		category = "correctness"
	}
	if severity == "" {
		severity, severityReason = "info", "AI가 심각도를 적지 않았습니다."
	}
	claim := x.claim
	if strings.TrimSpace(claim) == "" {
		claim = x.title
	}
	f := Finding{SchemaVersion: SchemaVersion, ID: "review_" + x.id, Title: title, Category: category, Severity: severity, SeverityReason: severityReason,
		Validation: ValidationUnreviewed, Disposition: "open", Impact: claim, CounterevidenceIDs: []string{}, ObservationIDs: []string{}, Limitations: []string{},
		Recommendation: Recommendation{Summary: "적힌 위치의 코드에서 AI가 말한 조건이 생기는지 확인하세요.", Tradeoffs: []string{}},
		Verification:   []string{"적힌 위치의 호출자와 테스트에서 이 조건을 확인하세요."}}
	var ids []string
	paths := []string{}
	for _, l := range x.locs {
		blob := sha(l.Path)
		id := record.ExcerptID(x.session.Snapshot, l.Path, blob, l.StartLine, l.EndLine)
		if slices.Contains(ids, id) {
			continue
		}
		ids = append(ids, id)
		loc := Location{SnapshotID: snapshot, Path: l.Path, StartLine: l.StartLine, EndLine: l.EndLine}
		f.Locations = append(f.Locations, loc)
		f.Evidence = append(f.Evidence, Evidence{ID: id, Kind: directEvidenceKind(record.SourceKind(l.Path)), Description: "AI가 적은 위치", Location: &loc, BlobSHA256: blob})
		paths = append(paths, l.Path)
	}
	f.Conditions = []Condition{{Statement: claim, Status: "assumed", EvidenceIDs: ids}}
	f.Claims = []Claim{{Assertion: x.title, Kind: "inferred", EvidenceIDs: ids}}
	if strings.TrimSpace(x.reason) != "" {
		f.Claims = append(f.Claims, Claim{Assertion: x.reason, Kind: "inferred", EvidenceIDs: ids})
	}
	rc := FindingRecheck{RefutingEvidenceIDs: []string{}, Sessions: slices.Clone(x.slots)}
	if x.rec != nil {
		rc = recheckOf(&f, x.rec, snapshot, sha)
		rc.Sessions = slices.Clone(x.slots)
	}
	b := FingerprintBasis{Producer: ProducerModel, Analyzer: AnalyzerReview, Rule: CauseCandidate + ":direct", Paths: paths}
	// The candidate ID is equal for the same title and locations in every
	// run (record.SessionCandidateID): a comparison matches on it.
	f.Fingerprint = fingerprint(&b, "candidate\x1f"+x.id)
	f.FingerprintBasis = &b
	return f, rc
}

// sessionCoverage reads the sessions' and rechecks' tool logs: the coverage
// of the sessions and the run's exposed files (served reads and search
// results of every log), nil when a task that may have called tools left no
// log the report holds whole.
func sessionCoverage(states map[string]*taskState, sessionKeys, recheckKeys []string, entries map[string]string) (SessionCoverage, *int) {
	cov := SessionCoverage{Complete: true, Files: []CoveredFile{}}
	ranges := map[string][]ServedRange{}
	readers := map[string][]string{}
	exposed := map[string]bool{}
	searched := map[string]bool{}
	known := true
	// logFor is the decoded log a record names by its SHA-256, and whether
	// it is whole.
	logFor := func(st *taskState, sha string) (*explore.SessionLog, bool) {
		for i := range st.sessionLogs {
			if st.sessionLogs[i].SHA256 == sha {
				l := &st.sessionLogs[i].Log
				return l, !l.LogCut
			}
		}
		return nil, false
	}
	add := func(l *explore.SessionLog, slot string) {
		for _, c := range l.Calls {
			if c.Refusal != "" {
				continue
			}
			if c.Tool == explore.ToolRead && c.Path != "" {
				exposed[c.Path] = true
				if slot != "" {
					ranges[c.Path] = append(ranges[c.Path], ServedRange{Start: c.StartLine, End: c.EndLine})
					if !slices.Contains(readers[c.Path], slot) {
						readers[c.Path] = append(readers[c.Path], slot)
					}
				}
			}
			for _, p := range c.HitPaths {
				exposed[p] = true
				if slot != "" {
					searched[p] = true
				}
			}
		}
	}
	for _, k := range sessionKeys {
		st := states[k]
		slot, _ := record.SessionTask(k)
		rec := (*record.Record)(nil)
		if st.reviewResult != nil && !st.rejected {
			rec = st.reviewResult.Record
		}
		switch {
		case rec == nil && noCallStatus(st.facts.Status):
		case rec == nil:
			cov.Complete, known = false, false
		case rec.Session.Tools.Calls == 0:
		default:
			l, whole := logFor(st, rec.Session.Tools.LogSHA256)
			if l != nil {
				add(l, slot)
			}
			if !whole {
				cov.Complete, known = false, false
			}
		}
	}
	for _, k := range recheckKeys {
		st := states[k]
		rec := (*record.Record)(nil)
		if st.reviewResult != nil && !st.rejected {
			rec = st.reviewResult.Record
		}
		switch {
		case rec == nil && noCallStatus(st.facts.Status):
		case rec == nil:
			known = false
		default:
			for _, run := range rec.Recheck.Runs {
				if run.Tools.Calls == 0 {
					continue
				}
				l, whole := logFor(st, run.Tools.LogSHA256)
				if l != nil {
					add(l, "")
				}
				known = known && whole
			}
		}
	}
	for p, rs := range ranges {
		sort.Slice(rs, func(i, j int) bool { return rs[i].Start < rs[j].Start })
		merged := []ServedRange{rs[0]}
		for _, x := range rs[1:] {
			last := &merged[len(merged)-1]
			if x.Start <= last.End+1 {
				last.End = max(last.End, x.End)
				continue
			}
			merged = append(merged, x)
		}
		slots := readers[p]
		sort.Strings(slots)
		cov.Files = append(cov.Files, CoveredFile{Path: p, Ranges: merged, Sessions: slots})
		for _, x := range merged {
			cov.LinesRead += x.End - x.Start + 1
		}
	}
	sort.Slice(cov.Files, func(i, j int) bool { return cov.Files[i].Path < cov.Files[j].Path })
	cov.FilesRead = len(cov.Files)
	for p := range searched {
		if ranges[p] == nil {
			cov.FilesSearched++
		}
	}
	var notOpened []string
	for p := range entries {
		if record.SourceKind(p) == "code" && record.PathClass(p) == "" {
			cov.FilesInScope++
			if ranges[p] == nil {
				notOpened = append(notOpened, p)
			}
		}
	}
	if cov.Complete {
		sort.Strings(notOpened)
		n := len(notOpened)
		cov.NotOpenedFiles = &n
		if len(notOpened) > MaxNotOpenedListed {
			notOpened = notOpened[:MaxNotOpenedListed]
		}
		cov.NotOpened = notOpened
	}
	if !known {
		return cov, nil
	}
	n := len(exposed)
	return cov, &n
}

// validDirectReview checks the direct review parts of a report against the
// revision's own lists (read and build time, A107): only from
// DirectReviewSince, the counts sum as their definitions say and match the
// findings that carry a recheck, the AI review status follows them, and the
// session list and coverage are well formed.
func validDirectReview(r Report) error {
	direct := builderAtLeast(r.Builder.Version, DirectReviewSince)
	cr := r.CodeReview
	has := cr != nil && cr.Sessions != nil
	if cr != nil && (cr.Sessions != nil) != (cr.Recheck != nil) || cr != nil && (cr.Sessions != nil) != (cr.ReviewPath != nil) ||
		cr != nil && (cr.Sessions != nil) != (cr.SessionList != nil) || cr != nil && (cr.Sessions != nil) != (cr.SessionCoverage != nil) {
		return invalidf("code_review direct review parts must come together")
	}
	if has && !direct {
		return invalidf("code_review direct review parts before builder %d", DirectReviewSince)
	}
	recheck := map[string]int{}
	runsPlanned, runsDone, findings := 0, 0, 0
	ai := aiFindings(r)
	if err := validStaticRecheck(r, ai); err != nil {
		return err
	}
	for _, f := range r.Findings {
		x := f.Recheck
		if x == nil {
			continue
		}
		// A static analysis row's recheck (StaticRecheckSince): no
		// session found it and its validation is the tool's.
		static := !ai[f.ID]
		if !static {
			findings++
		}
		switch {
		case x.InvestigationCut && !builderAtLeast(r.Builder.Version, StaticRecheckSince):
			return invalidf("finding %s recheck investigation cut before builder %d", f.ID, StaticRecheckSince)
		case static && (len(x.Sessions) != 0 || strings.HasPrefix(f.ID, "review_")):
			return invalidf("finding %s static recheck is invalid", f.ID)
		case !static && (!has || !slices.Contains(cr.FindingIDs, f.ID) || !strings.HasPrefix(f.ID, "review_sc_")):
			return invalidf("finding %s carries a recheck outside a direct review", f.ID)
		case !slices.Contains(FindingRecheckOutcomes, x.Outcome) || !static && f.Validation != recheckValidation(x.Outcome):
			return invalidf("finding %s recheck outcome is invalid", f.ID)
		case x.RunsPlanned < 0 || x.RunsPlanned > record.RecheckRuns || x.RunsDone < 0 || x.RunsDone > x.RunsPlanned ||
			x.Outcome == RecheckOutcomeNotRun && x.RunsDone != 0 || x.Outcome == RecheckOutcomeRefuted && x.RunsDone == 0 || (x.Outcome == RecheckOutcomeSupported) && x.RunsDone != record.RecheckRuns:
			return invalidf("finding %s recheck runs are invalid", f.ID)
		case x.RefutingEvidenceIDs == nil || (len(x.RefutingEvidenceIDs) > 0) != (x.Outcome == RecheckOutcomeRefuted) && r.Export.IncludeCode ||
			len(x.Questions) > 0 && (x.Outcome != RecheckOutcomeRefuted || !r.Export.IncludeCode) || !static && len(x.Sessions) == 0:
			return invalidf("finding %s recheck evidence is invalid", f.ID)
		}
		for _, id := range x.RefutingEvidenceIDs {
			if !slices.Contains(f.CounterevidenceIDs, id) {
				return invalidf("finding %s refuting evidence is not counterevidence", f.ID)
			}
		}
		for _, s := range x.Sessions {
			if !slices.ContainsFunc(cr.SessionList, func(d DirectSession) bool { return d.Key == s }) {
				return invalidf("finding %s names an unknown session", f.ID)
			}
		}
		if static {
			continue
		}
		recheck[x.Outcome]++
		runsPlanned += x.RunsPlanned
		runsDone += x.RunsDone
	}
	if !has {
		return nil
	}
	s, k := *cr.Sessions, *cr.Recheck
	planned := 0
	for _, d := range cr.SessionList {
		if !sessionKeyPattern(d.Key) || !slices.Contains(sessionOutcomes, d.Outcome) || d.Kind != "" && d.Kind != record.SessionKindCode && d.Kind != record.SessionKindDocuments ||
			d.Areas == nil || d.Reason != "" && !plainCodePattern.MatchString(d.Reason) {
			return invalidf("code_review session %s is invalid", d.Key)
		}
		planned++
	}
	switch {
	case s.Planned != planned || s.Accepted != s.Completed+s.TimeLimit || s.Completed+s.TimeLimit+s.Failed+s.Cancelled+s.RecoveryRequired+s.NotRun != s.Planned:
		return invalidf("code_review.sessions counts are invalid")
	case k.Candidates != findings || k.Supported != recheck[RecheckOutcomeSupported] || k.Refuted != recheck[RecheckOutcomeRefuted] ||
		k.Inconclusive != recheck[RecheckOutcomeInconclusive] || k.NotRechecked != recheck[RecheckOutcomeNotRechecked] || k.NotRun != recheck[RecheckOutcomeNotRun] ||
		k.Answered != k.Supported+k.Refuted+k.Inconclusive || k.Planned > min(k.Candidates, record.MaxRecheckSlots) || k.Answered > k.Planned ||
		k.RunsAnswered != runsDone || k.RunsPlanned < runsPlanned || k.RunsAnswered+k.RunsFailed > k.RunsPlanned:
		return invalidf("code_review.recheck counts are invalid")
	case cr.ReviewPath.Path != "direct" || !validPathChoice(r.Builder.Version, *cr.ReviewPath):
		return invalidf("code_review.review_path is invalid")
	}
	if status, reason := directStatus(s, k, cr.StaticRecheck); r.Coverage.AIReview.Status != AIReviewNotRequested &&
		(r.Coverage.AIReview.Status != status || deref(r.Coverage.AIReview.Reason) != deref(reason)) {
		return invalidf("ai_review status does not follow the direct review counts")
	}
	c := cr.SessionCoverage
	lines := 0
	for i, f := range c.Files {
		if domain.ValidateEvidencePath(f.Path) != nil || i > 0 && c.Files[i-1].Path >= f.Path || len(f.Ranges) == 0 || len(f.Sessions) == 0 {
			return invalidf("code_review.session_coverage file is invalid")
		}
		for j, x := range f.Ranges {
			if x.Start < 1 || x.End < x.Start || j > 0 && x.Start <= f.Ranges[j-1].End+1 {
				return invalidf("code_review.session_coverage ranges are invalid")
			}
			lines += x.End - x.Start + 1
		}
	}
	switch {
	case c.FilesRead != len(c.Files) || c.LinesRead != lines || c.FilesSearched < 0 || c.FilesInScope < 0:
		return invalidf("code_review.session_coverage counts are invalid")
	case c.Complete != (c.NotOpenedFiles != nil) || !c.Complete && c.NotOpened != nil ||
		c.NotOpenedFiles != nil && (len(c.NotOpened) > min(*c.NotOpenedFiles, MaxNotOpenedListed) || *c.NotOpenedFiles > c.FilesInScope || len(c.NotOpened) != min(*c.NotOpenedFiles, MaxNotOpenedListed)) ||
		!slices.IsSorted(c.NotOpened) || c.Complete == slices.Contains(r.Limitations, LimSessionCoverageIncomplete):
		return invalidf("code_review.session_coverage is invalid")
	}
	return nil
}

// validPathChoice: a setting (direct or auto) with its reason code; from
// StaticRecheckSince both may be absent together when no record said them.
func validPathChoice(version string, p ReviewPathChoice) bool {
	if p.Setting == "" && p.Reason == "" {
		return builderAtLeast(version, StaticRecheckSince)
	}
	return (p.Setting == "direct" || p.Setting == "auto") && plainCodePattern.MatchString(p.Reason)
}

// plainCodePattern is the schema's pattern of a reason code without a
// subject (no "." or ":").
var plainCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// TaskSessionKey is the task key of session slot dNN.
func TaskSessionKey(slot string) string { return record.TaskSessionPrefix + slot }

func sessionKeyPattern(k string) bool {
	_, ok := record.SessionTask(record.TaskSessionPrefix + k)
	return ok
}

// isDirectTask reports a session or recheck task of the direct review.
func isDirectTask(k string) bool {
	_, session := record.SessionTask(k)
	_, recheck := record.RecheckTask(k)
	return session || recheck
}

// directEvidenceKind is the report evidence kind of a cited file of the
// given record kind: a document is document evidence, any source file code.
func directEvidenceKind(kind string) string {
	if kind == "" || kind == "document" || kind == "config" {
		return "document"
	}
	return "code"
}

// recheckText is the one line a renderer shows for a direct review
// finding's recheck: its outcome, then recheckDetail; "" for every other
// finding.
func recheckText(l Locale, f Finding) string {
	if f.Recheck == nil {
		return ""
	}
	return lab(l, "recheck", f.Recheck.Outcome) + " · " + recheckDetail(l, f)
}

// recheckDetail is the runs that answered, whether the tool budget ended an
// investigation, and the reviews that found it (none for a static analysis
// row, which a tool found). A finding on the default list the recheck did
// not answer counts the runs of its slot that answered (UnrecheckedListed).
func recheckDetail(l Locale, f Finding) string {
	x := *f.Recheck
	parts := []string{}
	switch {
	case x.RunsPlanned > 0 && UnrecheckedListed(f):
		parts = append(parts, tf(l, "finding.recheck_runs_answered", x.RunsPlanned, x.RunsDone))
	case x.RunsPlanned > 0:
		parts = append(parts, tf(l, "finding.recheck_runs", x.RunsPlanned, x.RunsDone))
	}
	if x.InvestigationCut {
		parts = append(parts, l.Label("finding.recheck_cut"))
	}
	if len(x.Sessions) > 0 {
		parts = append(parts, tf(l, "finding.recheck_sessions", strings.Join(x.Sessions, ", ")))
	}
	return strings.Join(parts, " · ")
}

// staticRecheckNotes are the lines of a static analysis row's recheck in
// its detail: the outcome with the runs, the questions of a refuting run
// and the lines it cited.
func (v secView) staticRecheckNotes(f Finding) []inspectionNote {
	x := f.Recheck
	if x == nil {
		return nil
	}
	l := v.L
	notes := []inspectionNote{{Label: lab(l, "recheck", x.Outcome), Text: recheckDetail(l, f)}}
	for _, q := range x.Questions {
		notes = append(notes, inspectionNote{Label: l.Label("finding.recheck_questions"), Text: q})
	}
	for _, e := range f.Evidence {
		if !slices.Contains(x.RefutingEvidenceIDs, e.ID) || e.Location == nil {
			continue
		}
		loc := &ObservationLocation{Path: e.Location.Path, StartLine: e.Location.StartLine, EndLine: e.Location.EndLine}
		source := v.inspectionCitation(loc, e.Excerpt)
		notes = append(notes, inspectionNote{Label: l.Label("finding.recheck_refuting"), Source: &source})
	}
	return notes
}

// recheckQuestions are the questions of the run that refuted a direct
// review finding (none in a code-free export).
func recheckQuestions(f Finding) []string {
	if f.Recheck == nil {
		return nil
	}
	return f.Recheck.Questions
}

// directParts render the direct review path in the code review section:
// the path that ran, the counts, the list of reviews and what their tools
// served.
func directParts(l Locale, c CodeReviewSection) []secPart {
	k, cov := c.Recheck, c.SessionCoverage
	path := l.Label("direct.path")
	if c.ReviewPath.Setting == "auto" {
		path = l.Label("direct.path_auto")
	}
	paras := []string{path, tf(l, "direct.sessions", c.Sessions.Planned, c.Sessions.Accepted),
		tf(l, "direct.recheck", k.Candidates, k.Supported, k.Refuted, k.Inconclusive, k.NotRechecked+k.NotRun)}
	if k.RunsPlanned > 0 {
		paras = append(paras, tf(l, "direct.runs", k.RunsPlanned, k.RunsAnswered))
	}
	if o := c.StaticRecheck; o != nil {
		paras = append(paras, tf(l, "direct.static", o.Rows, o.Supported, o.Refuted, o.Inconclusive, o.NotRechecked+o.NotRun))
		if o.Withheld > 0 {
			paras = append(paras, tf(l, "direct.static_withheld", o.Withheld))
		}
	}
	list := &secTable{Head: []string{l.Label("direct.col.key"), l.Label("direct.col.kind"), l.Label("direct.col.outcome"), l.Label("direct.col.time"),
		l.Label("direct.col.tools"), l.Label("direct.col.found")}}
	for _, s := range c.SessionList {
		kind, limit := "-", "-"
		if s.Kind != "" {
			kind = lab(l, "direct.kind", s.Kind)
		}
		if s.TimeLimitSeconds > 0 {
			limit = tf(l, "direct.minutes", (s.TimeLimitSeconds+30)/60)
		}
		outcome := lab(l, "direct.outcome", s.Outcome)
		if s.Reason != "" {
			outcome += " · " + reasonText(l, s.Reason)
		}
		list.Rows = append(list.Rows, []secCell{txt(s.Key), txt(kind), txt(outcome), txt(limit), txt(tf(l, "direct.tools", s.ToolCalls, s.Reads, s.Searches)), num(s.Candidates)})
	}
	covParas := []string{tf(l, "direct.coverage_line", cov.FilesInScope, cov.FilesRead, cov.LinesRead)}
	if cov.FilesSearched > 0 {
		covParas = append(covParas, tf(l, "direct.searched", cov.FilesSearched))
	}
	if !cov.Complete {
		covParas = append(covParas, l.Label("direct.coverage_incomplete"))
	}
	out := []secPart{{Heading: l.Label("direct.heading"), Paras: paras}, {Heading: l.Label("direct.list"), Table: list}, {Heading: l.Label("direct.coverage"), Paras: covParas}}
	if len(cov.Files) > 0 {
		files := &secTable{Head: []string{l.Label("direct.col.path"), l.Label("direct.col.ranges"), l.Label("direct.col.sessions")}}
		for _, f := range cov.Files {
			var rs []string
			for _, r := range f.Ranges {
				if r.Start == r.End {
					rs = append(rs, strconv.Itoa(r.Start))
				} else {
					rs = append(rs, strconv.Itoa(r.Start)+"-"+strconv.Itoa(r.End))
				}
			}
			files.Rows = append(files.Rows, []secCell{code(f.Path), txt(strings.Join(rs, ", ")), txt(strings.Join(f.Sessions, ", "))})
		}
		out = append(out, secPart{Fold: tf(l, "direct.files", len(cov.Files)), Parts: []secPart{{Table: files}}})
	}
	if cov.NotOpenedFiles != nil && *cov.NotOpenedFiles > 0 {
		var items []secItem
		for _, p := range cov.NotOpened {
			items = append(items, secItem{Codes: []string{p}})
		}
		if more := *cov.NotOpenedFiles - len(cov.NotOpened); more > 0 {
			items = append(items, secItem{Text: tf(l, "direct.not_listed", more)})
		}
		out = append(out, secPart{Fold: tf(l, "direct.not_opened", *cov.NotOpenedFiles), Parts: []secPart{{List: items}}})
	}
	return out
}
