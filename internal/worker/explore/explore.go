// Package explore serves the read-only exploration of one model call
// (docs/REVIEW.md#모델-직접-읽기): a loopback MCP endpoint that OpenCode
// reaches as the remote server "codeye" and whose tools read and search the
// run's fixed snapshot. Every byte it serves comes from a Source, which
// applies the review's gates before anything leaves the platform; every
// tool call, served or refused, is logged in arrival order and the log is
// chained into one digest. The server lives for one call, binds 127.0.0.1
// on a port the OS chooses and answers only requests that carry the call's
// bearer token. The session profile (session.go) serves one message of a
// long review session per server and keeps the session's state across them.
package explore

import (
	"encoding/json"
	"errors"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// Tool names as the server offers them; OpenCode prefixes each with the
// server name (codeye_read_source).
const (
	ToolRead   = record.ToolRead
	ToolSearch = record.ToolSearch
	ToolList   = record.ToolList
)

// Refusal codes of a tool call that served nothing (the call's record and
// the tool result carry the code, never content): a path that is no file
// of the manifest, a file the snapshot excludes or a symbolic link; a file
// the secrets screen withholds or whose path names a credential; outside
// the run's scope or a pull request's changed files; a generated file; a
// file larger than the review reads, not UTF-8 text or not matching the
// manifest; invalid arguments (an unknown tool, a malformed path, a range
// outside the file, an empty or unsafe query); and the spent budget.
const (
	RefuseNotInSnapshot  = record.ToolNotInSnapshot
	RefuseExcluded       = record.ToolExcluded
	RefuseSymlink        = record.ToolSymlink
	RefuseWithheld       = record.ToolWithheld
	RefuseOutsideScope   = record.ToolOutsideScope
	RefuseOutsideChange  = record.ToolOutsideChange
	RefuseGenerated      = record.ToolGenerated
	RefuseTooLarge       = record.ToolTooLarge
	RefuseUnreadable     = record.ToolUnreadable
	RefuseInvalid        = record.ToolInvalid
	RefuseBudget         = record.ToolBudget
	RefuseLineTooLong    = record.ToolLineTooLong
	RefuseLineOverBudget = record.ToolLineOverBudget
	RefuseNotProject     = record.ToolNotProjectSource
)

// BudgetMessage is the fixed tool result once the budget is spent.
// It says what the platform does next: no further call is served, and the
// model call is cancelled once the grace is spent.
const BudgetMessage = "The exploration budget of this request is spent: no further tool call will be served, and more tool calls end this request as a failure. " +
	"Stop calling tools and give your final answer now, from what you have read; state what you could not check."

// Budget bounds the tools of one model call (agent.model.explore_budget).
// A zero field takes its default.
type Budget struct {
	// ToolCalls is the most tool calls served or refused before the budget
	// message; Bytes the most bytes of source (and listing) served.
	ToolCalls int `json:"tool_calls,omitempty"`
	Bytes     int `json:"bytes,omitempty"`
	// ReadLines and ReadBytes bound one read.
	ReadLines int `json:"read_lines,omitempty"`
	ReadBytes int `json:"read_bytes,omitempty"`
	// Grace is how many further tool calls the model may make after the
	// budget message before the worker cancels the call.
	Grace int `json:"grace,omitempty"`
}

// Defaults and bounds of the budget. One read stays below what OpenCode
// 1.19.6 passes to the model whole (2,000 lines and 50 KiB; a longer tool
// result is cut and the rest stored in the call's home directory), so a
// served range is a range the model saw.
const (
	DefaultToolCalls = 24
	DefaultBytes     = 96 << 10
	DefaultReadLines = 200
	DefaultReadBytes = 16 << 10
	DefaultGrace     = 2
	MaxToolCalls     = record.MaxToolCalls
	MaxBytes         = 512 << 10
	MaxReadLines     = 1000
	MaxReadBytes     = 40 << 10
	MaxGrace         = 10
	// MaxSearchFiles and MaxSearchBytes bound the files one search reads
	// and their manifest sizes, as the lead follow-up's scan is bounded.
	MaxSearchFiles = 80
	MaxSearchBytes = 8 << 20
	// MinReadBytes is the smallest read cap; the byte budget counts as
	// spent once less than this is left.
	MinReadBytes = 256
	// Search and listing bounds.
	maxSearchHits  = record.MaxSearchHits
	maxHitBytes    = 240
	maxListEntries = 400
	maxQueryBytes  = 200
)

// Resolved is b with every zero field set to its default.
func (b Budget) Resolved() Budget {
	def := func(v, d int) int {
		if v == 0 {
			return d
		}
		return v
	}
	return Budget{ToolCalls: def(b.ToolCalls, DefaultToolCalls), Bytes: def(b.Bytes, DefaultBytes), ReadLines: def(b.ReadLines, DefaultReadLines),
		ReadBytes: def(b.ReadBytes, DefaultReadBytes), Grace: def(b.Grace, DefaultGrace)}
}

// Validate reports a budget field outside its bounds ("" when valid): the
// setting's name and rule.
func (b Budget) Validate() (field, rule string) {
	check := []struct {
		name      string
		v, lo, hi int
	}{
		{"tool_calls", b.ToolCalls, 1, MaxToolCalls}, {"bytes", b.Bytes, 1024, MaxBytes},
		{"read_lines", b.ReadLines, 1, MaxReadLines}, {"read_bytes", b.ReadBytes, MinReadBytes, MaxReadBytes},
		{"grace", b.Grace, 0, MaxGrace},
	}
	for _, c := range check {
		if c.v != 0 && (c.v < c.lo || c.v > c.hi) {
			return c.name, "must be between " + itoa(c.lo) + " and " + itoa(c.hi) + " (0 = the default)"
		}
	}
	if b.Grace < 0 {
		return "grace", "must be between 0 and " + itoa(MaxGrace)
	}
	// Every call the budget lets through is recorded: its tool calls, the
	// grace calls after the budget message and the call that ends the
	// model call.
	if r := b.Resolved(); r.ToolCalls+r.Grace+1 > record.MaxToolCalls {
		return "tool_calls", "plus grace plus one must be at most " + itoa(record.MaxToolCalls) + ", the tool calls one call record holds"
	}
	return "", ""
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// File is one path a read may be asked for, with its size.
type File struct {
	Path string
	Size int64
}

// Source is the screened snapshot of one review task. The review stage
// implements it with the gates it applies to every model input.
type Source interface {
	// Files lists the paths that pass the path-level gates, sorted.
	Files() []File
	// Lines returns the text lines of path after every gate, or the
	// refusal code. An error is a failure of the snapshot itself.
	Lines(path string) ([]string, string, error)
	// EvidenceID is the platform evidence ID of lines start..end of path
	// (record.ExcerptID).
	EvidenceID(path string, start, end int) string
}

// Call is the record of one tool call.
type Call = record.ToolCall

// Served is one line range a read sent to the model, with the lines'
// text: the excerpt the record and the citations hold is made from it, so
// no file a tool read is kept beyond the call.
type Served struct {
	Path       string
	Start, End int
	EvidenceID string
	Text       string
}

// Log is what the server did during one call.
type Log struct {
	Calls  []Call
	Served []Served
	// Listed: OpenCode listed the tools (the model was offered them).
	Listed bool
	// Exhausted: the budget message was sent; Cancelled: the model went on
	// past the grace and the server asked for the call to be cancelled.
	Exhausted, Cancelled bool
	// SourceFailed: reading the snapshot failed (a blob that no longer
	// matches the manifest, an I/O error); the server asked for the call to
	// be cancelled with ErrSourceFailed.
	SourceFailed bool
}

// Digest chains the ordered tool calls (record.ToolDigest).
func Digest(calls []Call) string { return record.ToolDigest(calls) }

// ErrBudgetExceeded is the cancel cause of a call the model went on with
// past the budget and its grace.
var ErrBudgetExceeded = errors.New("exploration budget exceeded")

// ErrSourceFailed is the cancel cause of a call whose source failed while a
// tool read it: the task fails as one whose input could not be built.
var ErrSourceFailed = errors.New("exploration source failed")
