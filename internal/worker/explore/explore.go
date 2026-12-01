// Package explore serves the read-only exploration of one model call
// (docs/REVIEW.md#읽기-전용-탐색): a loopback MCP endpoint that OpenCode
// reaches as the remote server "codeye" and whose tools read and search the
// run's fixed snapshot. Every byte it serves comes from a Source, which
// applies the review's gates before anything leaves the platform; every
// tool call, served or refused, is logged in arrival order and the log is
// chained into one digest. The server lives for one call, binds 127.0.0.1
// on a port the OS chooses and answers only requests that carry the call's
// bearer token.
package explore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// Tool names as the server offers them; OpenCode prefixes each with the
// server name (codeye_read_source).
const (
	ToolRead   = "read_source"
	ToolSearch = "search_source"
	ToolList   = "list_files"
)

// Refusal codes of a tool call that served nothing (the call's record and
// the tool result carry the code, never content).
const (
	// The path is not a file of the snapshot manifest, or names a file the
	// snapshot excludes (RefuseExcluded) or a symbolic link (RefuseSymlink).
	RefuseNotInSnapshot = "not_in_snapshot"
	RefuseExcluded      = "excluded_from_snapshot"
	RefuseSymlink       = "symlink"
	// The file is withheld by the secrets screen or names a credential.
	RefuseWithheld = "secret_withheld"
	// The file lies outside the run's scope or a pull request's changed files.
	RefuseOutsideScope  = "outside_scope"
	RefuseOutsideChange = "outside_change"
	// The file is generated (a generated-code header or a minified script).
	RefuseGenerated = "generated_file"
	// The file is larger than the review reads, not UTF-8 text, or does not
	// match the manifest.
	RefuseTooLarge   = "file_too_large"
	RefuseUnreadable = "unreadable"
	// The arguments are not valid: an unknown tool, a malformed path, a
	// range outside the file, an empty or unsafe query.
	RefuseInvalid = "invalid_arguments"
	// The call's budget is spent: the result asks for the final answer.
	RefuseBudget = "exploration_budget_exhausted"
)

// Refusals lists every refusal code (record validation, report labels).
var Refusals = []string{RefuseNotInSnapshot, RefuseExcluded, RefuseSymlink, RefuseWithheld, RefuseOutsideScope, RefuseOutsideChange,
	RefuseGenerated, RefuseTooLarge, RefuseUnreadable, RefuseInvalid, RefuseBudget}

// BudgetMessage is the fixed tool result once the budget is spent.
const BudgetMessage = "The exploration budget of this request is spent. Give your final answer now, without further tool calls."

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
	MaxToolCalls     = 200
	MaxBytes         = 512 << 10
	MaxReadLines     = 1000
	MaxReadBytes     = 40 << 10
	MaxGrace         = 10
	// Search and listing bounds.
	maxSearchHits  = 40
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
		{"read_lines", b.ReadLines, 1, MaxReadLines}, {"read_bytes", b.ReadBytes, 256, MaxReadBytes},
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
type Call struct {
	Tool       string `json:"tool"`
	Path       string `json:"path,omitempty"`
	StartLine  int    `json:"start_line,omitempty"`
	EndLine    int    `json:"end_line,omitempty"`
	Query      string `json:"query,omitempty"`
	EvidenceID string `json:"evidence_id,omitempty"`
	// Hits is the number of matching lines a search served.
	Hits    int    `json:"hits,omitempty"`
	Refusal string `json:"refusal,omitempty"`
	Bytes   int    `json:"bytes"`
}

// Served is one line range the tools sent to the model.
type Served struct {
	Path       string
	Start, End int
	EvidenceID string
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
}

// Digest chains the ordered tool calls: d0 is the SHA-256 of nothing and
// d(i) the SHA-256 of d(i-1) and the JSON of call i, hex. It is "" without
// calls.
func Digest(calls []Call) string {
	if len(calls) == 0 {
		return ""
	}
	h := sha256.Sum256(nil)
	for _, c := range calls {
		b, _ := json.Marshal(c)
		h = sha256.Sum256(append(h[:], b...))
	}
	return hex.EncodeToString(h[:])
}

// ErrBudgetExceeded is the cancel cause of a call the model went on with
// past the budget and its grace.
var ErrBudgetExceeded = errors.New("exploration budget exceeded")
