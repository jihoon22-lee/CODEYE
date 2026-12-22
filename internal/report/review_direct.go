package report

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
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

// recheckText is the one line a renderer shows for a direct review
// finding's recheck: its outcome, then recheckDetail; "" for every other
// finding.
func recheckText(l Locale, f Finding) string {
	if f.Recheck == nil {
		return ""
	}
	return lab(l, "recheck", f.Recheck.Outcome) + " · " + recheckDetail(l, *f.Recheck)
}

// recheckDetail is the runs that answered, whether the tool budget ended an
// investigation, and the reviews that found it (none for a static analysis
// row, which a tool found). A recheck slot that never started has no runs
// to count.
func recheckDetail(l Locale, x FindingRecheck) string {
	parts := []string{}
	if x.RunsPlanned > 0 {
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
	notes := []inspectionNote{{Label: lab(l, "recheck", x.Outcome), Text: recheckDetail(l, *x)}}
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
