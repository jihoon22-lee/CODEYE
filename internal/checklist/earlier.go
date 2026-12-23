package checklist

import "encoding/json"

// MaxSavedBytes bounds a Saved as JSON: it reaches the worker in one message
// of at most 1 MiB (workerproto.MaxLine). A revision and the changed files
// have bounds of their own; Earlier takes what they leave.
const MaxSavedBytes = 960 << 10

// MaxProblems is how many problems one analysis goes on with.
const MaxProblems = 100

// Earlier is what the analysis that last went through the list left for the
// next one to go on from (docs/EXECUTION.md#지난-분석에서-이어받는-것). That
// analysis numbered its own commands, so only a problem names any, with the
// analysis they are of.
type Earlier struct {
	RunID string `json:"run_id"`
	// FinishedAt is when that analysis ended (RFC 3339).
	FinishedAt string `json:"finished_at"`
	// Blockers are what kept its build stage from building or running a part.
	Blockers []Blocker `json:"blockers"`
	// NotTried are the checks it could not make, by stage and reason.
	NotTried []NotTried `json:"not_tried"`
	// Documents are what its documents stage recorded, nil when that is
	// nothing.
	Documents *Documents `json:"documents"`
	// Problems are the problems of its report that still stand, the most severe
	// first and no more than MaxProblems. MoreProblems is how many there were
	// beside them.
	Problems     []Problem `json:"problems"`
	MoreProblems int       `json:"more_problems"`
	// LeftOut is how many entries there was no room for.
	LeftOut int `json:"left_out"`
}

// Blocker is one entry of the build stage's blockers.
type Blocker struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Reason  string `json:"reason"`
	Unblock string `json:"unblock"`
}

// NotTried are the checks a stage could not make for one reason; a stage that
// came to no check at all has none.
type NotTried struct {
	Stage  string    `json:"stage"`
	Reason string    `json:"reason"`
	Checks []Untried `json:"checks"`
}

// Untried is one of them. ID is the checklist item or the promise it is
// about, "" for a run of the project's own tests.
type Untried struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Documents are the documents an analysis found and what they promise.
type Documents struct {
	// Status is how the documents stage ended.
	Status   string     `json:"status"`
	Files    []Document `json:"files"`
	Promises []Promise  `json:"promises"`
}

// Document is one entry of the documents stage's files.
type Document struct {
	Path   string `json:"path"`
	Result string `json:"result"`
	Note   string `json:"note"`
}

// Promise is one entry of the documents stage's promises.
type Promise struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Location string `json:"location"`
}

// Problem is a problem an earlier analysis found and none has found wrong or
// fixed since.
type Problem struct {
	// Stage is the stage that found it.
	Stage string `json:"stage"`
	// Entry is the problem as that stage recorded it and Verdict the last one
	// of the recheck, nil for a problem that has none, both in the shape of the
	// result form. How often it happens is the recheck's word in both, where it
	// has one: a report keeps no other, and one from before the field none.
	// Neither names a command as its evidence: this analysis gives the same
	// numbers to commands of its own.
	Entry   map[string]any `json:"entry"`
	Verdict map[string]any `json:"verdict"`
	// Commands are the commands that show it, and EvidenceRunID is the analysis
	// that ran them and came to the verdict.
	Commands      []string `json:"commands"`
	EvidenceRunID string   `json:"evidence_run_id"`
	// FoundRunID is the analysis that found it first, FoundAt when that one
	// ended (RFC 3339).
	FoundRunID string `json:"found_run_id"`
	FoundAt    string `json:"found_at"`
	// Fingerprint is its identity, which every analysis that goes on with it
	// keeps, and FingerprintBasis what that was made of (docs/REPORT.md).
	Fingerprint      string          `json:"fingerprint"`
	FingerprintBasis json.RawMessage `json:"fingerprint_basis"`
	// Hidden: a person put it aside.
	Hidden bool `json:"hidden"`
	// Changed: its code had changed since it was last seen to be there, and the
	// analysis that left it came to no verdict that says it still is.
	Changed bool `json:"changed,omitempty"`
}

// Carry puts what the last analysis left beside the list. What there is no
// room for is left out and counted, the least important first: the checks
// that were not made, from the last stage on, then the documents, whole,
// because a part of them would pass for all of them, then the problems, from
// the least severe on, and the blockers last.
func (s *Saved) Carry(e Earlier) {
	size := func(v any) int { b, _ := json.Marshal(v); return len(b) }
	s.Earlier = &e
	// A few bytes are for the counts, which grow as entries go.
	over := size(s) + 16 - MaxSavedBytes
	for n := len(e.NotTried) - 1; over > 0 && n >= 0; n-- {
		over -= size(e.NotTried[n])
		e.LeftOut += max(len(e.NotTried[n].Checks), 1)
		e.NotTried = e.NotTried[:n]
	}
	if d := e.Documents; over > 0 && d != nil {
		over -= size(d)
		e.LeftOut += len(d.Files) + len(d.Promises)
		e.Documents = nil
	}
	for n := len(e.Problems) - 1; over > 0 && n >= 0; n-- {
		over -= size(e.Problems[n])
		e.MoreProblems++
		e.Problems = e.Problems[:n]
	}
	for n := len(e.Blockers) - 1; over > 0 && n >= 0; n-- {
		over -= size(e.Blockers[n])
		e.LeftOut++
		e.Blockers = e.Blockers[:n]
	}
}
