package record

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// The record of one recheck (docs/REVIEW.md#후보-다시-확인, A186): schema
// 0.10, stage recheck, on the task review.recheck.rNNN. A recheck examines
// one target, a direct review session's candidate (or, later, a static
// analysis result), in up to two independent runs. Each run asks a call
// without tools to turn the claim into neutral questions, has a new session
// answer them with the platform's read, search and list tools and then
// compare its answers with the claim. The platform reads each run's
// conclusion line and citations, checks every citation against what that
// run's tools served, and decides the outcome from these structured facts
// only; the model's prose (ReasonText) never decides anything.
const (
	StageRecheck = "recheck"
	// TaskRecheckPrefix starts the key of a recheck task; the slot is
	// r001..r030 for the direct review's candidates and o001..o030 for the
	// static analysis results the report shows first.
	TaskRecheckPrefix = "review." + StageRecheck + "."
	// MaxRecheckSlots bounds the targets of each kind one run rechecks; the
	// rest are not run (Recheck.Candidates says how many there were).
	MaxRecheckSlots = 30
	// RecheckRuns is the independent runs planned for each target.
	RecheckRuns = 2
	// RecheckCapTries is the most tries of one run: a run is tried once more
	// after a transient failure, and up to this many tries in all while its
	// tries end with a message the provider stopped at its output cap
	// (StepOutputCapOutcome, A196).
	RecheckCapTries = 3
	// RecheckMaxCalls bounds the messages of one recheck task: per run and
	// per try the six steps (RecheckSteps), each run tried at most
	// RecheckCapTries times.
	RecheckMaxCalls = RecheckRuns * RecheckCapTries * 6
	// MaxRecheckQuestions bounds the questions a run records,
	// MaxRecheckQuestionText one question's text and start file.
	MaxRecheckQuestions    = 12
	MaxRecheckQuestionText = 600
	// MaxRecheckCitations bounds the citations a run records.
	MaxRecheckCitations = 24
	// MaxRecheckReason bounds a run's reason text.
	MaxRecheckReason = MaxSessionProse
)

// Recheck target kinds.
const (
	// RecheckTargetCandidate: a candidate of a direct review session.
	RecheckTargetCandidate = "candidate"
	// RecheckTargetObservation: a static analysis result on the report's
	// default list (docs/REVIEW.md#정적-분석-결과-다시-확인, A188).
	RecheckTargetObservation = "observation"
)

// Recheck outcomes (Recheck.Outcome): the platform's combined decision.
const (
	// RecheckSupported: every planned run concluded stands.
	RecheckSupported = "supported"
	// RecheckRefuted: a run concluded refuted with a valid citation.
	RecheckRefuted = "refuted"
	// RecheckInconclusive: every planned run answered, not all stands and
	// none refuted.
	RecheckInconclusive = "inconclusive"
	// RecheckNotRechecked: a run failed (provider, time, an answer that
	// could not be read) and none refuted; the target stays unreviewed.
	RecheckNotRechecked = "not_rechecked"
	// RecheckNotRun: the recheck phase's wall time had passed before the
	// target's turn.
	RecheckNotRun = "not_run"
	// RecheckCancelled and RecheckRecoveryRequired as for sessions.
	RecheckCancelled        = "cancelled"
	RecheckRecoveryRequired = "recovery_required"
)

// RecheckOutcomes are the combined outcomes in documentation order.
var RecheckOutcomes = []string{RecheckSupported, RecheckRefuted, RecheckInconclusive, RecheckNotRechecked, RecheckNotRun, RecheckCancelled, RecheckRecoveryRequired}

// RecheckAnswered reports a combined outcome an answer decided: the record
// is accepted.
func RecheckAnswered(outcome string) bool {
	return outcome == RecheckSupported || outcome == RecheckRefuted || outcome == RecheckInconclusive
}

// Run outcomes (RecheckRun.Outcome): the platform's decision on one run.
// RunRefuted needs a valid citation; a refuted answer without one is
// RunUndetermined with RecheckCitationInvalid.
const (
	RunRefuted      = "refuted"
	RunStands       = "stands"
	RunUndetermined = "undetermined"
	RunFailed       = "failed"
)

// RecheckRunOutcomes are the run outcomes.
var RecheckRunOutcomes = []string{RunRefuted, RunStands, RunUndetermined, RunFailed}

// Steps of a recheck run's calls (Call.SessionStep with Call.Run): the
// question call and its format follow-up, then in a new session with tools
// the answers, the comparison and its limit and parse follow-ups. A step that
// hit its limit while answering is followed by the comparison carrying the
// answers-limit text (RecheckRun.AnswersCut), not by a call of its own.
const (
	StepQuestions    = "questions"
	StepQuestionsFix = "questions_fix"
	StepAnswers      = "answers"
	StepCompare      = "compare"
	StepLimit        = "limit"
	StepParse        = "parse"
)

// RecheckSteps are the steps in the order one try of a run sends them.
var RecheckSteps = []string{StepQuestions, StepQuestionsFix, StepAnswers, StepCompare, StepLimit, StepParse}

// Codes of a recheck record.
const (
	// RecheckCitationInvalid: a run answered refuted but none of its
	// citations is valid.
	RecheckCitationInvalid = "refutation_citation_invalid"
	// Invalid citation reasons (RecheckCitation.InvalidReason).
	CitationNotInSnapshot = "citation_not_in_snapshot"
	CitationPathAmbiguous = "citation_path_ambiguous"
	CitationOutsideFile   = "citation_lines_outside_file"
	CitationNotServed     = "citation_not_served"
	// LimRecheckOverLimit: the run had more candidates than MaxRecheckSlots.
	LimRecheckOverLimit = "recheck_candidates_over_limit"
	// LimRecheckWallTime: the recheck phase's wall time had passed.
	LimRecheckWallTime = "recheck_wall_time"
	// LimRecheckRunRetried: a run failed for a transient cause and was
	// tried once more.
	LimRecheckRunRetried = "recheck_run_retried"
	// LimRecheckSecondRunSkipped: run 1 refuted with a valid citation, so
	// run 2 was not sent.
	LimRecheckSecondRunSkipped = "recheck_second_run_skipped"
	// LimRecheckAnswersBudgetCut: a run's answers step ended on the
	// session's tool budget (RecheckRun.AnswersBudgetCut); its conclusion
	// counts, but the investigation was cut.
	LimRecheckAnswersBudgetCut = "recheck_answers_budget_cut"
	// LimRecheckStepCut: a message of the recheck was cut by the step limit
	// or not sent because the attempt held the model for it (a call with
	// outcome model_step_timeout; A190).
	LimRecheckStepCut = "recheck_step_cut"
	// RecheckNoToolUse: the failure of a run whose answering session never
	// read, searched or listed; whatever it concluded is not an answer.
	RecheckNoToolUse = "recheck_no_tool_use"
)

// RecheckTarget is what a recheck examines: a candidate (Kind candidate,
// CandidateID, Task the session task whose record holds it, RecordSHA256 the
// SHA-256 of that record's bytes as read) or a static analysis result (Kind
// observation, ObservationID, Task the analyzer task). Severity is the
// target's severity the slot order used.
type RecheckTarget struct {
	Kind          string `json:"kind"`
	Task          string `json:"task"`
	CandidateID   string `json:"candidate_id,omitempty"`
	ObservationID string `json:"observation_id,omitempty"`
	RecordSHA256  string `json:"record_sha256"`
	Severity      string `json:"severity,omitempty"`
}

// RecheckLimits are the bounds the recheck ran with.
type RecheckLimits struct {
	Candidates      int `json:"candidates"`
	Runs            int `json:"runs"`
	QuestionSeconds int `json:"question_seconds"`
	AnswerSeconds   int `json:"answer_seconds"`
	FollowupSeconds int `json:"followup_seconds"`
	WallSeconds     int `json:"wall_seconds"`
}

// RecheckQuestion is one "질문 N:" line of a run's question call.
type RecheckQuestion struct {
	Number    int    `json:"number"`
	Text      string `json:"text"`
	StartFile string `json:"start_file,omitempty"`
}

// RecheckCitation is one citation of a run's comparison answer (and its
// follow-ups) with the platform's checks: the file is in the snapshot (as
// written or, ResolvedBySuffix, by one path's ending), the lines are within
// it, and against what the run's own session served (Overlaps a read,
// Contained in one, SearchHit a line a search showed). Valid is Overlaps or
// SearchHit on a file and lines that exist; InvalidReason says why not.
// EvidenceID names the record's cited excerpt of a valid citation of a
// refuting run.
type RecheckCitation struct {
	Path             string `json:"path"`
	StartLine        int    `json:"start_line"`
	EndLine          int    `json:"end_line"`
	Valid            bool   `json:"valid"`
	InvalidReason    string `json:"invalid_reason,omitempty"`
	Overlaps         bool   `json:"overlaps_read"`
	Contained        bool   `json:"contained_in_read"`
	SearchHit        bool   `json:"search_hit"`
	ResolvedBySuffix bool   `json:"resolved_by_suffix,omitempty"`
	EvidenceID       string `json:"evidence_id,omitempty"`
}

// RecheckRun is one run. Answered is the model's conclusion word ("" when
// none could be read); Outcome is the platform's decision; Failure the code
// of a failed run, or RecheckCitationInvalid on an undetermined run that
// answered refuted. Retried: the run was tried once more after a transient
// failure (the calls of both tries are in the record). AnswersCut: the
// answers step hit its limit (its time, or with AnswersBudgetCut the
// session's tool budget, or with AnswersStepCut the step limit) and the
// comparison carried the answers-limit text.
// CodeLinesServed is the lines of code the answering session's tools served
// (read ranges and search hit lines); a run whose session served none is
// failed (RecheckNoToolUse) whatever it answered. Followups are the follow-up
// steps the run sent, in order.
// QuestionCount is the question lines of the question call's last answer;
// Questions those of them the record keeps (screened, bounded).
// CitationsWithheld counts citations not kept: one CheckRecheckCitation
// refuses (a path the record cannot hold, a line below 1), one past
// MaxRecheckCitations, and every citation of a record written again without
// its citations (LimRecordReduced). Tools summarise the run's session.
type RecheckRun struct {
	Run               int               `json:"run"`
	Outcome           string            `json:"outcome"`
	Answered          string            `json:"answered,omitempty"`
	Failure           string            `json:"failure,omitempty"`
	Retried           bool              `json:"retried,omitempty"`
	AnswersCut        bool              `json:"answers_cut,omitempty"`
	AnswersBudgetCut  bool              `json:"answers_budget_cut,omitempty"`
	AnswersStepCut    bool              `json:"answers_step_cut,omitempty"`
	CodeLinesServed   int               `json:"code_lines_served"`
	Followups         []string          `json:"followups"`
	QuestionCount     int               `json:"question_count"`
	Questions         []RecheckQuestion `json:"questions"`
	Citations         []RecheckCitation `json:"citations"`
	CitationsWithheld int               `json:"citations_withheld,omitempty"`
	ReasonText        string            `json:"reason_text,omitempty"`
	Tools             SessionTools      `json:"tools"`
}

// Recheck is the recheck part of a 0.10 record. Candidates is the number of
// distinct candidates the run's accepted sessions made, or on a static slot
// the rows the report shows first that can be rechecked (the slots past
// MaxRecheckSlots are not run); WithheldRows, on a static slot only, counts
// the rows shown first left out because their file is withheld from the
// model (they keep their place). Target is the slot's target. RunsPlanned is
// RecheckRuns; Runs holds the runs sent (one when run 1 refuted, none when
// the recheck was not run).
type Recheck struct {
	Slot             string        `json:"slot"`
	Target           RecheckTarget `json:"target"`
	Outcome          string        `json:"outcome"`
	Reason           string        `json:"reason,omitempty"`
	Candidates       int           `json:"candidates"`
	WithheldRows     int           `json:"withheld_rows,omitempty"`
	RunsPlanned      int           `json:"runs_planned"`
	SecondRunSkipped bool          `json:"second_run_skipped,omitempty"`
	Runs             []RecheckRun  `json:"runs"`
	Limits           RecheckLimits `json:"limits"`
}

var (
	recheckKey     = regexp.MustCompile(`^[ro]0(0[1-9]|[12][0-9]|30)$`)
	observationKey = observationID
)

// RecheckSlot is the slot key of candidate recheck i (0-based): r001..r030.
func RecheckSlot(i int) string { return fmt.Sprintf("r%03d", i+1) }

// StaticRecheckSlot is the slot key of static recheck i (0-based):
// o001..o030.
func StaticRecheckSlot(i int) string { return fmt.Sprintf("o%03d", i+1) }

// StaticSlot reports a slot of the static recheck.
func StaticSlot(slot string) bool { return strings.HasPrefix(slot, "o") }

// RecheckTask reports a recheck task key and its slot.
func RecheckTask(key string) (string, bool) {
	slot, ok := strings.CutPrefix(key, TaskRecheckPrefix)
	return slot, ok && recheckKey.MatchString(slot)
}

// CombineRecheck is the combined outcome of the runs sent: refuted if a run
// refuted; supported if every planned run stands; inconclusive if every
// planned run answered; otherwise not_rechecked. A failed run never counts
// as stands or refuted.
func CombineRecheck(runs []RecheckRun, planned int) string {
	stands, answered := 0, 0
	for _, r := range runs {
		switch r.Outcome {
		case RunRefuted:
			return RecheckRefuted
		case RunStands:
			stands++
			answered++
		case RunUndetermined:
			answered++
		}
	}
	switch {
	case planned > 0 && stands == planned:
		return RecheckSupported
	case planned > 0 && answered == planned:
		return RecheckInconclusive
	}
	return RecheckNotRechecked
}

// validateRecheck checks a 0.10 recheck record.
func validateRecheck(r Record, want Expect) error {
	k := r.Recheck
	switch {
	case want.Stage != "" && want.Stage != r.Stage:
		return invalid("stage")
	case k == nil || r.Session != nil || r.Slice != nil || want.Slice != "":
		return invalid("recheck record shape")
	case !packID.MatchString(r.Pack.ID) || !version.MatchString(r.Pack.Version):
		return invalid("pack identity")
	case !hex64.MatchString(r.Snapshot) || !domain.ValidID(r.RunID) || !domain.ValidID(r.AttemptID):
		return invalid("snapshot or attempt identifiers")
	case want.Lookup == nil || r.Snapshot != want.Snapshot || r.RunID != want.RunID || r.AttemptID != want.AttemptID:
		return invalid("record belongs to another snapshot or attempt")
	case r.Upstream == nil || r.Evidence == nil || r.Observations == nil || r.Limitations == nil || r.Calls == nil:
		return invalid("missing list")
	case len(r.Observations) != 0 || len(r.Candidates) != 0 || len(r.Verifications) != 0 ||
		r.EnvironmentNotes != nil || r.Contracts != nil || r.Conflicts != nil || r.Questions != nil || r.InstructionNotes != nil ||
		r.DocumentQuality != nil || r.WorkflowSelections != nil || r.WorkflowReading != nil || r.Strengths != nil ||
		r.ContractComparisons != nil || r.PartialSupport != nil || r.ContractProbe != nil || r.Limits != nil ||
		r.TriageGroups != nil || r.LeadLimit != 0 || r.Leads != nil || r.LeadFollowup != nil || r.SearchShown != nil ||
		r.ChangeContext != nil || r.ReviewOptions != nil || r.Passes != nil || r.RepositoryMap != nil:
		return invalid("excerpt-path content on a recheck record")
	case !codes(r.Limitations):
		return invalid("limitations")
	case !recheckKey.MatchString(k.Slot):
		return invalid("recheck slot")
	case !slices.Contains(RecheckOutcomes, k.Outcome) || (k.Reason != "" && !ValidCode(k.Reason)):
		return invalid("recheck outcome")
	case k.WithheldRows < 0 || k.WithheldRows > 0 && !StaticSlot(k.Slot):
		return invalid("recheck withheld rows")
	case k.Candidates < 1 || k.RunsPlanned != RecheckRuns || k.Runs == nil || len(k.Runs) > RecheckRuns:
		return invalid("recheck runs")
	case k.Limits.Candidates != MaxRecheckSlots || k.Limits.Runs != RecheckRuns || k.Limits.QuestionSeconds <= 0 || k.Limits.AnswerSeconds <= 0 ||
		k.Limits.FollowupSeconds <= 0 || k.Limits.WallSeconds <= 0:
		return invalid("recheck limits")
	case slotIndex(k.Slot) >= k.Candidates:
		return invalid("recheck slot past the candidates")
	}
	if err := checkRecheckTarget(k.Target, r.Upstream); err != nil {
		return err
	}
	if StaticSlot(k.Slot) != (k.Target.Kind == RecheckTargetObservation) {
		return invalid("recheck slot of another target kind")
	}
	if err := checkRecheckUpstream(r.Upstream, StaticSlot(k.Slot)); err != nil {
		return err
	}
	answered := RecheckAnswered(k.Outcome)
	switch {
	case answered && (r.Outcome != OutcomeAccepted || r.FailureReason != "" || k.Reason != ""):
		return invalid("answered recheck with a failed record")
	case !answered && (r.Outcome != OutcomeFailed || !ValidCode(r.FailureReason) || k.Reason != r.FailureReason):
		return invalid("unanswered recheck without failure_reason")
	case k.Outcome == RecheckNotRun && len(k.Runs) != 0:
		return invalid("runs of a recheck not run")
	case k.Outcome != RecheckCancelled && k.Outcome != RecheckRecoveryRequired && k.Outcome != RecheckNotRun && CombineRecheck(k.Runs, k.RunsPlanned) != k.Outcome:
		return invalid("recheck outcome does not follow from its runs")
	case k.SecondRunSkipped != (len(k.Runs) == 1 && k.Runs[0].Outcome == RunRefuted && k.Outcome == RecheckRefuted):
		return invalid("second run skipped")
	case k.Outcome == RecheckSupported && len(k.Runs) != RecheckRuns:
		return invalid("supported without every run")
	}
	cited := map[string]Excerpt{}
	for _, e := range r.Evidence {
		sha, ok := want.Lookup(e.Path)
		// The record's evidence is the cited lines of its refuting runs.
		switch {
		case e.Origin != OriginCited || e.Kind != cmp.Or(SourceKind(e.Path), "document") || e.Text != "" || e.Within != "" || e.PathClass != "" || e.Symbol != "" || e.DirectivePath != "":
			return inPart(PartCitation, invalid("recheck evidence shape"))
		case !ok || e.SHA256 != sha || e.Start < 1 || e.End < e.Start || e.ID != ExcerptID(r.Snapshot, e.Path, sha, e.Start, e.End):
			return inPart(PartCitation, invalid("recheck evidence identity"))
		case cited[e.ID].ID != "":
			return inPart(PartCitation, invalid("recheck evidence repeated"))
		}
		cited[e.ID] = e
	}
	used := map[string]bool{}
	budgetCut := false
	for i, run := range k.Runs {
		budgetCut = budgetCut || run.AnswersBudgetCut
		if err := checkRecheckRun(run, i+1, want, cited, used); err != nil {
			return err
		}
	}
	if len(used) != len(cited) {
		return inPart(PartCitation, invalid("recheck evidence not cited"))
	}
	if budgetCut != slices.Contains(r.Limitations, LimRecheckAnswersBudgetCut) {
		return invalid("recheck answers budget limitation")
	}
	if stepCut(r.Calls) != slices.Contains(r.Limitations, LimRecheckStepCut) {
		return invalid("recheck step cut limitation")
	}
	return inPart(PartCall, checkRecheckCalls(r))
}

// CheckRecheckQuestion is the record's rule for one question of a run: a
// number from 1, a text of one line (SafeText, MaxRecheckQuestionText) and
// an optional start file of the same kind. The worker keeps only the
// questions it accepts; the validator applies it to every question.
func CheckRecheckQuestion(q RecheckQuestion) error {
	if q.Number < 1 || !SafeText(q.Text) || len(q.Text) > MaxRecheckQuestionText || strings.ContainsAny(q.Text, "\r\n") ||
		(q.StartFile != "" && (!SafeText(q.StartFile) || len(q.StartFile) > MaxRecheckQuestionText || strings.ContainsAny(q.StartFile, "\r\n"))) {
		return invalid("recheck question")
	}
	return nil
}

// CheckRecheckReason is the record's rule for a run's reason text: empty,
// or SafeText within MaxRecheckReason.
func CheckRecheckReason(text string) error {
	if text != "" && (!SafeText(text) || len(text) > MaxRecheckReason) {
		return invalid("recheck reason text")
	}
	return nil
}

// CheckRecheckCitation is the record's rule for one citation of a run,
// whatever the run concluded: a path the record can hold, lines from 1, the
// platform's checks consistent with each other and with the snapshot
// manifest (want.Lookup). Whether a citation may name cited evidence
// depends on its run and is checked with the run. The worker keeps only the
// citations it accepts and counts the rest (RecheckRun.CitationsWithheld);
// the validator applies it to every citation.
func CheckRecheckCitation(c RecheckCitation, want Expect) error {
	if domain.ValidateEvidencePath(c.Path) != nil || Sensitive([]byte(c.Path)) || c.StartLine < 1 || c.EndLine < c.StartLine {
		return invalid("recheck citation")
	}
	inSnapshot := false
	if want.Lookup != nil {
		_, inSnapshot = want.Lookup(c.Path)
	}
	switch {
	case c.Contained && !c.Overlaps:
		return invalid("recheck citation checks")
	case c.Valid != (c.InvalidReason == ""):
		return invalid("recheck citation validity")
	case c.Valid && (!inSnapshot || !(c.Overlaps || c.SearchHit)):
		return invalid("recheck citation validity")
	case !c.Valid && !slices.Contains([]string{CitationNotInSnapshot, CitationPathAmbiguous, CitationOutsideFile, CitationNotServed}, c.InvalidReason):
		return invalid("recheck citation reason")
	case !c.Valid && c.InvalidReason != CitationNotInSnapshot && c.InvalidReason != CitationPathAmbiguous && !inSnapshot:
		return invalid("recheck citation outside the snapshot")
	case c.InvalidReason == CitationNotServed && (c.Overlaps || c.SearchHit):
		return invalid("recheck citation reason")
	}
	return nil
}

func slotIndex(slot string) int {
	n := 0
	for _, c := range slot[1:] {
		n = n*10 + int(c-'0')
	}
	return n - 1
}

// checkRecheckUpstream checks the inputs a recheck names: the run's
// session records for a candidate slot, the analyzer tasks' observation
// artifacts for a static slot, each once, with its digest when accepted.
func checkRecheckUpstream(upstream []Upstream, static bool) error {
	seen := map[string]bool{}
	for _, u := range upstream {
		_, session := SessionTask(u.Source)
		switch {
		case seen[u.Source] || static && !AnalyzerTaskKey(u.Source) || !static && !session:
			return invalid("upstream source")
		case u.State == UpstreamAccepted && (!hex64.MatchString(u.SHA256) || u.Reason != ""):
			return invalid("accepted upstream without its artifact digest")
		case u.State != UpstreamAccepted && (u.State != UpstreamFailed && u.State != UpstreamUnavailable && u.State != UpstreamSkipped || u.SHA256 != "" || !ValidCode(u.Reason)):
			return invalid("upstream state")
		}
		seen[u.Source] = true
	}
	return nil
}

// checkRecheckTarget checks the target and that the record names its source
// record among its upstream with the same digest.
func checkRecheckTarget(t RecheckTarget, upstream []Upstream) error {
	switch t.Kind {
	case RecheckTargetCandidate:
		if _, ok := SessionTask(t.Task); !ok || !sessionCandidateID.MatchString(t.CandidateID) || t.ObservationID != "" {
			return invalid("recheck target")
		}
	case RecheckTargetObservation:
		if !observationKey.MatchString(t.ObservationID) || t.CandidateID != "" || !taskKey.MatchString(t.Task) {
			return invalid("recheck target")
		}
	default:
		return invalid("recheck target kind")
	}
	if !hex64.MatchString(t.RecordSHA256) || (t.Severity != "" && !slices.Contains(Severities, t.Severity)) {
		return invalid("recheck target identity")
	}
	if !slices.ContainsFunc(upstream, func(u Upstream) bool {
		return u.Source == t.Task && u.State == UpstreamAccepted && u.SHA256 == t.RecordSHA256
	}) {
		return invalid("recheck target not upstream")
	}
	return nil
}

func checkRecheckRun(run RecheckRun, n int, want Expect, cited map[string]Excerpt, used map[string]bool) error {
	switch {
	case run.Run != n || !slices.Contains(RecheckRunOutcomes, run.Outcome):
		return invalid("recheck run")
	case run.Answered != "" && run.Answered != RunRefuted && run.Answered != RunStands && run.Answered != RunUndetermined:
		return invalid("recheck answer word")
	case run.Outcome == RunFailed && (run.Answered != "" || !ValidCode(run.Failure)):
		return invalid("failed recheck run")
	case run.Outcome != RunFailed && run.Answered == "":
		return invalid("recheck run without an answer")
	case run.Outcome == RunRefuted && (run.Answered != RunRefuted || run.Failure != ""):
		return invalid("refuted recheck run")
	case run.Outcome == RunStands && (run.Answered != RunStands || run.Failure != ""):
		return invalid("recheck run outcome")
	case run.Outcome == RunUndetermined && !(run.Answered == RunUndetermined && run.Failure == "" || run.Answered == RunRefuted && run.Failure == RecheckCitationInvalid):
		return invalid("undetermined recheck run")
	case run.Followups == nil || run.Questions == nil || run.Citations == nil || run.QuestionCount < 0:
		return invalid("recheck run lists")
	case len(run.Questions) > min(run.QuestionCount, MaxRecheckQuestions):
		return inPart(PartQuestion, invalid("recheck run questions"))
	case len(run.Citations) > MaxRecheckCitations || run.CitationsWithheld < 0:
		return inPart(PartCitation, invalid("recheck run citations"))
	case CheckRecheckReason(run.ReasonText) != nil:
		return inPart(PartText, CheckRecheckReason(run.ReasonText))
	case !validSessionTools(run.Tools) || run.Tools.Submissions != 0:
		return invalid("recheck tool summary")
	case run.AnswersBudgetCut && !run.AnswersCut, run.AnswersStepCut && (!run.AnswersCut || run.AnswersBudgetCut):
		return invalid("recheck answers cut")
	case run.CodeLinesServed < 0 || run.CodeLinesServed > 0 && run.Tools.Served == 0 || run.Tools.FilesRead > 0 && run.CodeLinesServed == 0:
		return invalid("recheck lines served")
	case run.Outcome != RunFailed && run.CodeLinesServed == 0:
		return invalid("recheck answer without code served")
	}
	last := -1
	for _, f := range run.Followups {
		i := slices.Index(RecheckSteps, f)
		if f != StepQuestionsFix && f != StepLimit && f != StepParse || i <= last {
			return invalid("recheck follow-ups")
		}
		last = i
	}
	for _, q := range run.Questions {
		if err := CheckRecheckQuestion(q); err != nil {
			return inPart(PartQuestion, err)
		}
	}
	valid := false
	for _, c := range run.Citations {
		if err := CheckRecheckCitation(c, want); err != nil {
			return inPart(PartCitation, err)
		}
		if c.EvidenceID != "" && (!c.Valid || run.Outcome != RunRefuted || c.EndLine-c.StartLine+1 > MaxCitedLines) {
			return inPart(PartCitation, invalid("recheck citation evidence"))
		}
		if c.EvidenceID != "" {
			e, ok := cited[c.EvidenceID]
			if !ok || e.Path != c.Path || e.Start != c.StartLine || e.End != c.EndLine {
				return inPart(PartCitation, invalid("recheck citation evidence"))
			}
			used[c.EvidenceID] = true
		}
		valid = valid || c.Valid
	}
	if run.Outcome == RunRefuted && !valid {
		return inPart(PartCitation, invalid("refutation without a valid citation"))
	}
	if run.Outcome == RunUndetermined && run.Failure == RecheckCitationInvalid && valid {
		return inPart(PartCitation, invalid("refutation citation marked invalid"))
	}
	return nil
}

// checkRecheckCalls checks the messages of a recheck record: role recheck,
// numbered in order, each run's calls after the previous run's, the steps of
// one try in order and a run's second try starting at the question call
// again (only on a retried run). A third try follows only a try whose
// message the provider stopped at its output cap (A196).
func checkRecheckCalls(r Record) error {
	if len(r.Calls) > RecheckMaxCalls {
		return invalid("too many calls")
	}
	runs := map[int]RecheckRun{}
	for _, run := range r.Recheck.Runs {
		runs[run.Run] = run
	}
	lastRun, last, tries, capped := 0, -1, 0, false
	for i, c := range r.Calls {
		step := slices.Index(RecheckSteps, c.SessionStep)
		run, ok := runs[c.Run]
		switch {
		case !ok || c.Run < lastRun || step < 0:
			return invalid("call provenance")
		case c.Run > lastRun:
			lastRun, last, tries, capped = c.Run, -1, 1, false
		}
		if step <= last {
			if step != 0 || !run.Retried || tries >= RecheckCapTries || tries > 1 && !capped {
				return invalid("call provenance")
			}
			tries, capped = tries+1, false
		}
		capped = capped || c.Outcome == StepOutputCapOutcome
		last = step
		if c.Role != StageRecheck || c.Attempt != i+1 || c.Purpose != "" || !ValidCode(c.Outcome) || c.PackID != r.Pack.ID || c.PackVersion != r.Pack.Version ||
			!hex64.MatchString(c.PackDigest) || len(c.PackFiles) == 0 || len(c.PackFiles) > 24 || c.RequestBytes < 0 || c.OutputErrors == nil || !codes(c.OutputErrors) ||
			(c.Usage != nil && (c.Usage.Input < 0 || c.Usage.Output < 0)) || len(c.ToolCalls) != 0 || c.Turns != 0 {
			return invalid("call provenance")
		}
		for j, f := range c.PackFiles {
			if domain.ValidateEvidencePath(f) != nil || Sensitive([]byte(f)) || slices.Contains(c.PackFiles[:j], f) {
				return invalid("pack file")
			}
		}
		accepted := c.Outcome == OutcomeAccepted
		switch {
		case (accepted || c.Model != "") && !ValidModelIdentity(c.Model):
			return invalid("model identity")
		case !ValidCallEffort(c.Effort) || !ValidCallOutputCap(c.OutputCap, c.Outcome) || !ValidCallProvider(c):
			return invalid("model settings")
		case (accepted || c.Version != "") && !ValidClientVersion(c.Version):
			return invalid("model client version")
		case (accepted || c.RequestDigest != "" || c.Usage != nil) && !hex64.MatchString(c.RequestDigest):
			return invalid("request digest")
		}
	}
	// A run without calls failed before it could send one (its session
	// could not be opened).
	for _, run := range r.Recheck.Runs {
		if run.Outcome != RunFailed && !slices.ContainsFunc(r.Calls, func(c Call) bool { return c.Run == run.Run }) {
			return invalid("recheck run without calls")
		}
	}
	return nil
}
