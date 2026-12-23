package checklist

import "encoding/json"

// MaxSavedBytes bounds a Saved as JSON: it reaches the worker in one message
// of at most 1 MiB (workerproto.MaxLine). A revision and the changed files
// have bounds of their own; Earlier takes what they leave.
const MaxSavedBytes = 960 << 10

// Earlier is what the analysis that last went through the list left for the
// next one to go on from (docs/EXECUTION.md#지난-분석에서-이어받는-것). That
// analysis numbered its own commands, so none is named here.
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

// Carry puts what the last analysis left beside the list. What there is no
// room for is left out and counted, the least important first: the checks
// that were not made, from the last stage on, then the documents, whole,
// because a part of them would pass for all of them, and the blockers last.
func (s *Saved) Carry(e Earlier) {
	size := func(v any) int { b, _ := json.Marshal(v); return len(b) }
	s.Earlier = &e
	// A few bytes are for the count, which grows as entries go.
	over := size(s) + 8 - MaxSavedBytes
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
	for n := len(e.Blockers) - 1; over > 0 && n >= 0; n-- {
		over -= size(e.Blockers[n])
		e.LeftOut++
		e.Blockers = e.Blockers[:n]
	}
}
