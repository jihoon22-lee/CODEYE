package record

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// The record of one direct review session (docs/REVIEW.md#직접-검토-세션,
// A185): schema 0.10, stage session, on the task review.session.dNN. A
// session reads the snapshot through the platform's tools and submits what
// it finds; the record keeps the session's outcome, its messages as calls,
// the tool summary, the accepted submissions and the candidates the platform
// made of them. The tool log is a separate artifact (explore.SessionLogMediaType)
// whose digest the record names.
const (
	SchemaVersionSession = "0.10"
	StageSession         = "session"
	// TaskSessionPrefix starts the key of a session task; the slot is d01..d06.
	TaskSessionPrefix = "review." + StageSession + "."
	// MaxSessions bounds the sessions a run plans.
	MaxSessions = 6
	// SessionMaxCalls bounds the messages of one session task: the first
	// message, its restarts after the step limit (SessionRestarts) and its
	// time-limit follow-up; after a provider failure before any output, the
	// first message and the same again in a new session.
	SessionMaxCalls = 5
	// SessionRestarts bounds how often one session's first message is sent
	// again in a new OpenCode session after the step limit cut it (A190).
	SessionRestarts = 2
	// MaxSessionCandidates bounds a record's candidates (the findings one
	// session accepts, explore.MaxFindings).
	MaxSessionCandidates = 60
	// MaxSessionLocations bounds one finding's or candidate's locations.
	MaxSessionLocations = 10
	// MaxSessionTitle and MaxSessionProse bound a submission's title and its
	// claim and reason (the tool server's own bounds).
	MaxSessionTitle = 200
	MaxSessionProse = 2400
	// MaxSessionAreas bounds the starting areas a message names.
	MaxSessionAreas = 8
)

// Session kinds: a plain session, and the session that compares the
// documents with the code.
const (
	SessionKindCode      = "code"
	SessionKindDocuments = "documents"
)

// Session outcomes (Session.Outcome).
const (
	// SessionCompleted: the session ended its first message itself.
	SessionCompleted = "completed"
	// SessionTimeLimit: the first message reached its time limit and the
	// follow-up was answered or something was submitted; accepted.
	SessionTimeLimit = "time_limit"
	// SessionFailed: no usable result (provider failure, tools never
	// offered, a source failure, nothing at all after the follow-up).
	SessionFailed = "failed"
	// SessionCancelled: the attempt was cancelled.
	SessionCancelled = "cancelled"
	// SessionRecoveryRequired: a process or the session's directory could
	// not be confirmed cleaned up.
	SessionRecoveryRequired = "recovery_required"
)

// SessionOutcomes are the session outcomes, in documentation order.
var SessionOutcomes = []string{SessionCompleted, SessionTimeLimit, SessionFailed, SessionCancelled, SessionRecoveryRequired}

// Session steps of a session's calls (Call.SessionStep).
const (
	StepFirst         = "first"
	StepFollowup      = "followup"
	StepRetry         = "retry"
	StepRetryFollowup = "retry_followup"
	// StepRestart: the first message sent again in a new OpenCode session
	// after the step limit cut it; the tool state continues (A190).
	StepRestart        = "restart"
	OriginSession      = "session"
	OriginSessionFinal = "session_final_text"
	// ReviewStateUnreviewed: no recheck decided the candidate yet.
	ReviewStateUnreviewed = "unreviewed"
)

// SessionSteps are the steps in the order a task sends them.
// A restart follows the first message, the retry or another restart.
var SessionSteps = []string{StepFirst, StepRestart, StepFollowup, StepRetry, StepRetryFollowup}

// Limitations of a session record.
const (
	// LimDirectReviewNotShown: the report does not show the direct review's
	// candidates yet; the recheck decides them.
	LimDirectReviewNotShown = "direct_review_not_shown"
	// LimSessionFinalText: the session submitted nothing and its candidates
	// were read from the numbered items of its final answer.
	LimSessionFinalText = "session_final_text_candidates"
	// LimSessionLogCut: the tool log artifact stopped taking entries.
	LimSessionLogCut = "session_tool_log_cut"
	// LimSessionToolBudget: the session spent its tool budget.
	LimSessionToolBudget = "session_tool_budget_spent"
	// LimSessionRetried: the first message failed at the provider before
	// any output and the task started a new session.
	LimSessionRetried = "session_retried"
	// LimSessionTextsCut: the record would not fit MaxBytes, so the
	// findings' and candidates' claims and reasons were cut
	// (Session.TextsCut) and, past that, the last findings left out
	// (Session.FindingsDropped); titles, severities and locations stay.
	LimSessionTextsCut = "session_texts_cut"
	// LimSessionAreasFewer: the snapshot had fewer distinct starting areas
	// than plain sessions the run's size wanted, so fewer were planned
	// (Session.PlainPlanned against Session.PlainWanted).
	LimSessionAreasFewer = "session_areas_fewer"
	// LimSessionStepCut: a message of the session was cut by the step limit
	// or not sent because the attempt held the model for it (a call with
	// outcome model_step_timeout; A190).
	LimSessionStepCut = "session_step_cut"
	// StepTimeoutOutcome is the call outcome of the step limit.
	StepTimeoutOutcome = "model_step_timeout"
	// StepOutputCapOutcome is the call outcome of a session-role message the
	// provider stopped at its output cap (A196). Like
	// model_output_incomplete on a review request, it may carry the cap the
	// call declared (Call.OutputCap).
	StepOutputCapOutcome = "model_step_output_cap"
	// SessionCutText is the length a cut claim or reason keeps.
	SessionCutText = 240
)

// PathRef is the review path the attempt runs and why (opencode.PathChoice).
type PathRef struct {
	Setting string `json:"setting"`
	Path    string `json:"path"`
	Reason  string `json:"reason"`
}

// SessionLimits are the bounds the session ran with.
type SessionLimits struct {
	TimeSeconds     int `json:"time_seconds"`
	WrapUpPercent   int `json:"wrap_up_percent"`
	ToolCalls       int `json:"tool_calls"`
	Bytes           int `json:"bytes"`
	FollowupSeconds int `json:"followup_seconds"`
}

// SessionTools summarises the session's tool calls (explore.SessionSummary);
// LogSHA256 is the SHA-256 of the tool log artifact's bytes, "" when no log
// was written.
type SessionTools struct {
	Calls       int    `json:"calls"`
	Reads       int    `json:"reads"`
	Searches    int    `json:"searches"`
	Lists       int    `json:"lists"`
	Submissions int    `json:"submissions"`
	Unknown     int    `json:"unknown"`
	Served      int    `json:"served"`
	Refused     int    `json:"refused"`
	OverBudget  int    `json:"over_budget"`
	Bytes       int    `json:"bytes"`
	FilesRead   int    `json:"files_read"`
	WrapUpCall  int    `json:"wrap_up_call,omitempty"`
	Exhausted   bool   `json:"exhausted,omitempty"`
	LogCut      bool   `json:"log_cut,omitempty"`
	Digest      string `json:"tool_calls_sha256,omitempty"`
	LogSHA256   string `json:"log_sha256,omitempty"`
}

// SessionLocation is one cited range with the platform's checks against
// what the session's tools served: Overlaps (it overlaps a served read),
// Contained (it lies inside one), SearchHit (a search of the session showed
// one of its lines). Valid is Overlaps or SearchHit.
type SessionLocation struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Overlaps  bool   `json:"overlaps_read"`
	Contained bool   `json:"contained_in_read"`
	SearchHit bool   `json:"search_hit"`
	// ResolvedBySuffix: a final-text citation whose path matched one
	// snapshot path by its ending.
	ResolvedBySuffix bool `json:"resolved_by_suffix,omitempty"`
}

// Valid reports a citation the session's own tools back.
func (l SessionLocation) Valid() bool { return l.Overlaps || l.SearchHit }

// SessionFinding is one accepted submission (explore.Finding): the model's
// text, screened and bounded by the tool server, with locations it checked.
type SessionFinding struct {
	ID        string            `json:"id"`
	Title     string            `json:"title"`
	Claim     string            `json:"claim"`
	Reason    string            `json:"reason"`
	Category  string            `json:"category"`
	Severity  string            `json:"severity"`
	Locations []SessionLocation `json:"locations"`
	Message   int               `json:"message"`
	Call      int               `json:"call"`
}

// SessionCandidate is a candidate of the direct path: the accepted
// submissions of one title and set of locations (origin session) or, for a
// session that submitted nothing, a numbered item of its final answer whose
// citation the session's own tools back (origin session_final_text). ID is
// the same for the same title and locations in every session of the run
// (SessionCandidateID), which is how the recheck and the report merge them.
// A session candidate holds no text of its own: Findings name the record's
// findings it stands for, the first of which gives its title, claim,
// reason, category, severity and locations, so a record never holds a
// submission's text twice. A final-text candidate carries its own title,
// claim and locations. State is unreviewed until a recheck decides it.
type SessionCandidate struct {
	ID        string            `json:"id"`
	Origin    string            `json:"origin"`
	Findings  []string          `json:"findings,omitempty"`
	Title     string            `json:"title,omitempty"`
	Claim     string            `json:"claim,omitempty"`
	Reason    string            `json:"reason,omitempty"`
	Category  string            `json:"category,omitempty"`
	Severity  string            `json:"severity,omitempty"`
	Locations []SessionLocation `json:"locations,omitempty"`
	State     string            `json:"review_state"`
}

// CandidateFinding is the finding whose texts a session candidate stands
// for: its first finding for origin session, nil for a final-text
// candidate.
func (s *Session) CandidateFinding(c SessionCandidate) *SessionFinding {
	if c.Origin != OriginSession || len(c.Findings) == 0 {
		return nil
	}
	for i := range s.Findings {
		if s.Findings[i].ID == c.Findings[0] {
			return &s.Findings[i]
		}
	}
	return nil
}

// Session is the session part of a 0.10 record.
type Session struct {
	Key        string        `json:"key"`
	Kind       string        `json:"kind"`
	ReviewPath PathRef       `json:"review_path"`
	Areas      []string      `json:"areas"`
	Limits     SessionLimits `json:"limits"`
	Outcome    string        `json:"outcome"`
	Reason     string        `json:"reason,omitempty"`
	Retried    bool          `json:"retried,omitempty"`
	// Restarts counts the session's restart calls (StepRestart).
	Restarts   int                `json:"restarts,omitempty"`
	Followup   bool               `json:"followup_sent,omitempty"`
	Tools      SessionTools       `json:"tools"`
	Findings   []SessionFinding   `json:"findings"`
	Candidates []SessionCandidate `json:"candidates"`
	// FinalTextItems counts the numbered items of the session's last
	// answer; FinalTextUnsubmitted those that became no candidate.
	FinalTextItems       int    `json:"final_text_items"`
	FinalTextUnsubmitted int    `json:"final_text_unsubmitted"`
	Tokens               *Usage `json:"tokens,omitempty"`
	// PlainWanted is the plain sessions the shipped lines asked for and
	// PlainPlanned those planned: fewer when the snapshot has fewer
	// distinct starting areas (no two plain sessions get the same areas).
	PlainWanted  int `json:"plain_wanted"`
	PlainPlanned int `json:"plain_planned"`
	// TextsCut and FindingsDropped: see LimSessionTextsCut.
	TextsCut        bool `json:"texts_cut,omitempty"`
	FindingsDropped int  `json:"findings_dropped,omitempty"`
}

var sessionKey = regexp.MustCompile(`^d0[1-6]$`)

// SessionSlot is the slot key of session i (0-based): d01..d06.
func SessionSlot(i int) string { return fmt.Sprintf("d%02d", i+1) }

// SessionTask reports a session task key and its slot.
func SessionTask(key string) (string, bool) {
	slot, ok := strings.CutPrefix(key, TaskSessionPrefix)
	return slot, ok && sessionKey.MatchString(slot)
}

// SessionCandidateID is the candidate ID of a title and its locations:
// equal for the same whitespace-normalised title and the same set of
// ranges, whatever their order.
func SessionCandidateID(title string, locs []SessionLocation) string {
	keys := make([]string, len(locs))
	for i, l := range locs {
		keys[i] = fmt.Sprintf("%s:%d-%d", l.Path, l.StartLine, l.EndLine)
	}
	sort.Strings(keys)
	keys = slices.Compact(keys)
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(title), " ") + "\x00" + strings.Join(keys, "\x00")))
	return "sc_" + hex.EncodeToString(sum[:])[:20]
}

var (
	sessionCandidateID = regexp.MustCompile(`^sc_[0-9a-f]{20}$`)
	sessionFindingID   = regexp.MustCompile(`^F[1-9][0-9]{0,2}$`)
)

// validateSession checks a 0.10 record: the common identity, then the
// session part. The record's evidence, observations and upstream are empty
// lists: a session reads the snapshot itself and its tool log holds what it
// read.
func validateSession(r Record, want Expect) error {
	s := r.Session
	switch {
	case r.Stage != StageSession || (want.Stage != "" && want.Stage != r.Stage):
		return invalid("stage")
	case s == nil || r.Recheck != nil || r.Slice != nil || want.Slice != "":
		return invalid("session record shape")
	case !packID.MatchString(r.Pack.ID) || !version.MatchString(r.Pack.Version):
		return invalid("pack identity")
	case !hex64.MatchString(r.Snapshot) || !domain.ValidID(r.RunID) || !domain.ValidID(r.AttemptID):
		return invalid("snapshot or attempt identifiers")
	case want.Lookup == nil || r.Snapshot != want.Snapshot || r.RunID != want.RunID || r.AttemptID != want.AttemptID:
		return invalid("record belongs to another snapshot or attempt")
	case r.Upstream == nil || r.Evidence == nil || r.Observations == nil || r.Limitations == nil || r.Calls == nil:
		return invalid("missing list")
	case len(r.Upstream) != 0 || len(r.Evidence) != 0 || len(r.Observations) != 0 || len(r.Candidates) != 0 || len(r.Verifications) != 0 ||
		r.EnvironmentNotes != nil || r.Contracts != nil || r.Conflicts != nil || r.Questions != nil || r.InstructionNotes != nil ||
		r.DocumentQuality != nil || r.WorkflowSelections != nil || r.WorkflowReading != nil || r.Strengths != nil ||
		r.ContractComparisons != nil || r.PartialSupport != nil || r.ContractProbe != nil || r.Limits != nil ||
		r.TriageGroups != nil || r.LeadLimit != 0 || r.Leads != nil || r.LeadFollowup != nil || r.SearchShown != nil ||
		r.ChangeContext != nil || r.ReviewOptions != nil || r.Passes != nil || r.RepositoryMap != nil:
		return invalid("excerpt-path content on a session record")
	case !codes(r.Limitations):
		return invalid("limitations")
	case !sessionKey.MatchString(s.Key) || (s.Kind != SessionKindCode && s.Kind != SessionKindDocuments):
		return invalid("session key or kind")
	case !validPathRef(s.ReviewPath):
		return invalid("review path")
	case len(s.Areas) > MaxSessionAreas:
		return invalid("areas")
	case !slices.Contains(SessionOutcomes, s.Outcome) || (s.Reason != "" && !ValidCode(s.Reason)):
		return invalid("session outcome")
	case s.Findings == nil || s.Candidates == nil || len(s.Findings) > MaxSessionCandidates || len(s.Candidates) > MaxSessionCandidates:
		return invalid("session findings")
	case s.FinalTextItems < 0 || s.FinalTextUnsubmitted < 0 || s.FinalTextUnsubmitted > s.FinalTextItems:
		return invalid("final text counts")
	case s.Tokens != nil && (s.Tokens.Input < 0 || s.Tokens.Output < 0):
		return invalid("tokens")
	case !validSessionTools(s.Tools):
		return invalid("tool summary")
	case s.PlainPlanned < 0 || s.PlainPlanned > s.PlainWanted || s.PlainWanted > MaxSessions || (s.PlainPlanned < s.PlainWanted) != slices.Contains(r.Limitations, LimSessionAreasFewer) ||
		s.FindingsDropped < 0 || (s.TextsCut || s.FindingsDropped > 0) != slices.Contains(r.Limitations, LimSessionTextsCut) || (s.FindingsDropped > 0 && !s.TextsCut):
		return invalid("session plan or cut")
	case s.Restarts > SessionRestarts || s.Restarts != countSteps(r.Calls, StepRestart) || stepCut(r.Calls) != slices.Contains(r.Limitations, LimSessionStepCut):
		return invalid("session restarts or step cut")
	case s.Limits.TimeSeconds <= 0 || s.Limits.WrapUpPercent <= 0 || s.Limits.WrapUpPercent > 100 || s.Limits.ToolCalls <= 0 || s.Limits.Bytes <= 0 || s.Limits.FollowupSeconds <= 0:
		return invalid("session limits")
	}
	accepted := s.Outcome == SessionCompleted || s.Outcome == SessionTimeLimit
	switch {
	case accepted && (r.Outcome != OutcomeAccepted || r.FailureReason != ""):
		return invalid("accepted session with a failed record")
	case !accepted && (r.Outcome != OutcomeFailed || !ValidCode(r.FailureReason)):
		return invalid("failed session without failure_reason")
	case !accepted && len(s.Candidates) != 0:
		return invalid("candidates of a failed session")
	}
	for _, a := range s.Areas {
		if !ValidSessionArea(a) {
			return invalid("area path")
		}
	}
	ids := map[string]*SessionFinding{}
	for i := range s.Findings {
		f := &s.Findings[i]
		if !sessionFindingID.MatchString(f.ID) || ids[f.ID] != nil || f.Message < 1 || f.Message > SessionMaxCalls || f.Call < 1 {
			return invalid("finding identity")
		}
		ids[f.ID] = f
		if err := CheckSessionFinding(*f, want); err != nil {
			return inPart(PartCandidate, err)
		}
	}
	seen, member := map[string]bool{}, map[string]bool{}
	for _, c := range s.Candidates {
		switch {
		case !sessionCandidateID.MatchString(c.ID) || seen[c.ID]:
			return inPart(PartCandidate, invalid("candidate identity"))
		case c.State != ReviewStateUnreviewed:
			return inPart(PartCandidate, invalid("candidate review state"))
		case c.Origin == OriginSession:
			if len(c.Findings) == 0 || c.Title != "" || c.Claim != "" || c.Reason != "" || c.Category != "" || c.Severity != "" || c.Locations != nil {
				return inPart(PartCandidate, invalid("candidate findings"))
			}
			for _, id := range c.Findings {
				f := ids[id]
				if f == nil || member[id] || SessionCandidateID(f.Title, f.Locations) != c.ID {
					return inPart(PartCandidate, invalid("candidate findings"))
				}
				member[id] = true
			}
		case c.Origin == OriginSessionFinal:
			if len(s.Findings) != 0 {
				return inPart(PartCandidate, invalid("final-text candidate of a session that submitted"))
			}
			if err := CheckFinalTextCandidate(c, want); err != nil {
				return inPart(PartCandidate, err)
			}
		default:
			return inPart(PartCandidate, invalid("candidate origin"))
		}
		seen[c.ID] = true
	}
	if accepted && len(s.Findings) != len(member) {
		return inPart(PartCandidate, invalid("finding without a candidate"))
	}
	return inPart(PartCall, checkSessionCalls(r))
}

// CheckSessionFinding is the record's rule for one accepted submission's
// text and locations. The tool server applies the same bounds when the
// submission arrives (explore's submit), so a finding the server accepted
// passes it; the validator applies it to every finding.
func CheckSessionFinding(f SessionFinding, want Expect) error {
	return checkSessionText(f.Title, f.Claim, f.Reason, f.Category, f.Severity, f.Locations, want, true)
}

// CheckFinalTextCandidate is the record's rule for one candidate read from
// a session's final text: its ID is the one of its title and locations, it
// names no finding, its text and locations are within the record's bounds,
// and the session's own tools back every location. The worker counts an
// item it refuses as unsubmitted (Session.FinalTextUnsubmitted); the
// validator applies it to every final-text candidate.
func CheckFinalTextCandidate(c SessionCandidate, want Expect) error {
	if c.Origin != OriginSessionFinal || c.Findings != nil || c.ID != SessionCandidateID(c.Title, c.Locations) {
		return invalid("final-text candidate identity")
	}
	if err := checkSessionText(c.Title, c.Claim, c.Reason, c.Category, c.Severity, c.Locations, want, false); err != nil {
		return err
	}
	if slices.ContainsFunc(c.Locations, func(l SessionLocation) bool { return !l.Valid() }) {
		return invalid("final-text candidate location not backed by the session")
	}
	return nil
}

// ValidSessionArea reports a starting area a record holds: "." or a
// snapshot-relative path that is not credential-shaped.
func ValidSessionArea(a string) bool { return ValidScopePath(a) && !Sensitive([]byte(a)) }

func validPathRef(p PathRef) bool {
	return (p.Setting == "direct" || p.Setting == "auto") && p.Path == "direct" && ValidCode(p.Reason)
}

func validSessionTools(t SessionTools) bool {
	for _, n := range []int{t.Calls, t.Reads, t.Searches, t.Lists, t.Submissions, t.Unknown, t.Served, t.Refused, t.OverBudget, t.Bytes, t.FilesRead, t.WrapUpCall} {
		if n < 0 {
			return false
		}
	}
	return t.Reads+t.Searches+t.Lists+t.Submissions+t.Unknown == t.Calls && t.Served+t.Refused == t.Calls && t.WrapUpCall <= t.Calls &&
		(t.Digest == "" || hex64.MatchString(t.Digest)) && (t.LogSHA256 == "" || hex64.MatchString(t.LogSHA256)) && (t.Calls == 0) == (t.Digest == "")
}

// checkSessionText bounds a finding's or candidate's text and checks its
// locations against the snapshot manifest. A submission carries every
// field; a final-text candidate's reason, category and severity may be
// empty (its item names none).
func checkSessionText(title, claim, reason, category, severity string, locs []SessionLocation, want Expect, submitted bool) error {
	switch {
	case !SafeText(title) || len(title) > MaxSessionTitle || strings.ContainsAny(title, "\r\n"):
		return invalid("session title")
	case !SafeText(claim) || len(claim) > MaxSessionProse:
		return invalid("session claim")
	case (submitted || reason != "") && (!SafeText(reason) || len(reason) > MaxSessionProse):
		return invalid("session reason")
	case (submitted || category != "") && !slices.Contains(Categories, category):
		return invalid("session category")
	case (submitted || severity != "") && severity != "high" && severity != "medium" && severity != "low":
		return invalid("session severity")
	case len(locs) == 0 || len(locs) > MaxSessionLocations:
		return invalid("session locations")
	}
	for _, l := range locs {
		if domain.ValidateEvidencePath(l.Path) != nil || Sensitive([]byte(l.Path)) || l.StartLine < 1 || l.EndLine < l.StartLine {
			return invalid("session location")
		}
		if _, ok := want.Lookup(l.Path); !ok {
			return invalid("session location outside the snapshot")
		}
		if l.Contained && !l.Overlaps {
			return invalid("session location checks")
		}
	}
	return nil
}

// checkSessionCalls checks the messages of a session record: role session,
// numbered in order, the steps in the order a task sends them, the same
// provenance rules as the excerpt path's calls.
func checkSessionCalls(r Record) error {
	if len(r.Calls) > SessionMaxCalls {
		return invalid("too many calls")
	}
	if !sessionCallOrder(r.Calls) {
		return invalid("call provenance")
	}
	for i, c := range r.Calls {
		if c.Role != StageSession || c.Attempt != i+1 || c.Run != 0 || c.Purpose != "" || !ValidCode(c.Outcome) || c.PackID != r.Pack.ID || c.PackVersion != r.Pack.Version ||
			!hex64.MatchString(c.PackDigest) || len(c.PackFiles) == 0 || len(c.PackFiles) > 24 || c.RequestBytes < 0 || c.OutputErrors == nil || !codes(c.OutputErrors) ||
			(c.Usage != nil && (c.Usage.Input < 0 || c.Usage.Output < 0)) || len(c.ToolCalls) != 0 || c.Turns != 0 {
			return invalid("call provenance")
		}
		for j, f := range c.PackFiles {
			if domain.ValidateEvidencePath(f) != nil || Sensitive([]byte(f)) || slices.Contains(c.PackFiles[:j], f) {
				return invalid("pack file")
			}
		}
		ok := c.Outcome == OutcomeAccepted
		switch {
		case (ok || c.Model != "") && !ValidModelIdentity(c.Model):
			return invalid("model identity")
		case !ValidCallEffort(c.Effort) || !ValidCallOutputCap(c.OutputCap, c.Outcome) || !ValidCallProvider(c):
			return invalid("model settings")
		case (ok || c.Version != "") && !ValidClientVersion(c.Version):
			return invalid("model client version")
		case (ok || c.RequestDigest != "" || c.Usage != nil) && !hex64.MatchString(c.RequestDigest):
			return invalid("request digest")
		}
	}
	return nil
}

// sessionCallOrder reports whether calls keep the order a task sends them:
// each step of SessionSteps after the earlier ones, except that a restart
// follows the first message, the retry or a restart, at most
// SessionRestarts in a row.
func sessionCallOrder(calls []Call) bool {
	last, restarts := -1, 0
	for i, c := range calls {
		step := slices.Index(SessionSteps, c.SessionStep)
		if step < 0 {
			return false
		}
		if c.SessionStep != StepRestart {
			if step <= last {
				return false
			}
			last, restarts = step, 0
			continue
		}
		restarts++
		if i == 0 || restarts > SessionRestarts {
			return false
		}
		if prev := calls[i-1].SessionStep; prev != StepFirst && prev != StepRetry && prev != StepRestart {
			return false
		}
	}
	return true
}

// countSteps counts the calls of step.
func countSteps(calls []Call, step string) int {
	n := 0
	for _, c := range calls {
		if c.SessionStep == step {
			n++
		}
	}
	return n
}

// stepCut reports a call the step limit cut or that its hold kept from
// being sent.
func stepCut(calls []Call) bool {
	return slices.ContainsFunc(calls, func(c Call) bool { return c.Outcome == StepTimeoutOutcome })
}
