package record

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Read-only exploration (docs/REVIEW.md#모델-직접-읽기). An exploring call
// reads and searches the snapshot through the platform's tools; its call
// record keeps the turns of the reply and every tool call in arrival order,
// chained into one digest, and the record's evidence keeps every line
// range a read served (OriginExplored), cited or not, so the exposure
// record stays complete.

// OriginExplored marks a line range the platform served to an exploring
// call on the model's request (codeye_read_source).
const OriginExplored = "explored"

// Tools of the exploration as a call record names them; ToolUnknown is a
// call of a name the server does not offer.
const (
	ToolRead    = "read_source"
	ToolSearch  = "search_source"
	ToolList    = "list_files"
	ToolUnknown = "unknown"
)

// Refusal codes of a tool call that served nothing.
const (
	ToolNotInSnapshot = "not_in_snapshot"
	ToolExcluded      = "excluded_from_snapshot"
	ToolSymlink       = "symlink"
	ToolWithheld      = "secret_withheld"
	ToolOutsideScope  = "outside_scope"
	ToolOutsideChange = "outside_change"
	ToolGenerated     = "generated_file"
	ToolTooLarge      = "file_too_large"
	ToolUnreadable    = "unreadable"
	ToolInvalid       = "invalid_arguments"
	ToolBudget        = "exploration_budget_exhausted"
	// ToolLineTooLong: the first line asked for is longer than one read
	// serves; the budget is not spent.
	ToolLineTooLong = "line_too_long"
	// ToolLineOverBudget: the first line asked for fits one read but is
	// longer than the bytes the call's budget has left; the budget is not
	// spent and other reads may still be served.
	ToolLineOverBudget = "line_exceeds_remaining_budget"
	// ToolNotProjectSource: a file below a build-output or installed
	// dependency directory (build, dist, target, coverage, htmlcov,
	// site-packages, venv, __pycache__, node_modules), which is not the
	// project's source.
	ToolNotProjectSource = "not_project_source"
)

// ToolRefusals lists every refusal code.
var ToolRefusals = []string{ToolNotInSnapshot, ToolExcluded, ToolSymlink, ToolWithheld, ToolOutsideScope, ToolOutsideChange,
	ToolGenerated, ToolTooLarge, ToolUnreadable, ToolInvalid, ToolBudget, ToolLineTooLong, ToolNotProjectSource,
	ToolLineOverBudget}

// LimExplorationReduced marks a record whose tool calls could not be
// stored whole: the calls that fail the record's checks were left out and
// the digest is of the calls kept; every served range is still in the
// evidence.
const LimExplorationReduced = "exploration_record_reduced"

// Bounds of the exploration records. MaxToolCalls bounds the tool calls of
// one model call (the budget, its grace and calls past it until the call
// is cancelled); MaxExploredEvidence the explored excerpts of one record.
const (
	MaxToolCalls        = 96
	MaxSearchHits       = 40
	MaxToolQuery        = 200
	MaxExploredEvidence = RoleMaxCalls * MaxToolCalls
	// MaxCallExplorationBytes bounds the JSON a model call's exploration
	// adds to its record: its tool calls and the excerpts its reads served.
	// The tool server stops serving before a call would pass it, so the
	// exploration of a record (RoleMaxCalls calls) stays within 240 KiB of
	// MaxBytes.
	MaxCallExplorationBytes = 80 << 10
	// MaxArgumentBytes bounds the recorded length of a refused argument.
	MaxArgumentBytes = 1 << 20
)

// ShownLines is one file a search showed the model, with the matching
// lines it showed (absent when the search's record did not keep them).
type ShownLines struct {
	Path  string `json:"path"`
	Lines []int  `json:"lines,omitempty"`
}

// MaxSearchShown bounds a record's SearchShown: every search of its calls
// could name MaxSearchHits files.
const MaxSearchShown = RoleMaxCalls * MaxToolCalls * MaxSearchHits

// RecordablePath reports a path a tool call record may name: a snapshot
// evidence path that does not look like a credential. The tool server
// stores no other path.
func RecordablePath(p string) bool {
	return domain.ValidateEvidencePath(p) == nil && !Sensitive([]byte(p))
}

// RecordableQuery reports a search text a tool call record may hold.
func RecordableQuery(q string) bool {
	return SafeText(q) && JSONLen(q) <= MaxToolQuery+2 && !strings.ContainsAny(q, "\x00\r\n")
}

// CheckToolCalls validates the tool calls of one model call against the
// excerpts its reads served (by ID), as a record's validation does.
func CheckToolCalls(calls []ToolCall, served map[string]Excerpt) error {
	if len(calls) > MaxToolCalls {
		return invalid("exploration of a call")
	}
	for _, t := range calls {
		if err := checkToolCall(t, served); err != nil {
			return err
		}
	}
	return nil
}

// ToolCall is one tool call of an exploring model call: the tool, its path
// (a read's file, a search's or listing's path prefix), a read's served
// range and its evidence ID, a search's query, the number of matching lines
// and their files, the refusal code of a call that served nothing, and the
// bytes served.
type ToolCall struct {
	Tool       string   `json:"tool"`
	Path       string   `json:"path,omitempty"`
	StartLine  int      `json:"start_line,omitempty"`
	EndLine    int      `json:"end_line,omitempty"`
	Query      string   `json:"query,omitempty"`
	EvidenceID string   `json:"evidence_id,omitempty"`
	Hits       int      `json:"hits,omitempty"`
	HitPaths   []string `json:"hit_paths,omitempty"`
	// HitLines are the line numbers of the matching lines a search showed,
	// per HitPaths entry, ascending.
	HitLines [][]int `json:"hit_lines,omitempty"`
	Refusal  string  `json:"refusal,omitempty"`
	Bytes    int     `json:"bytes"`
	// Truncated: the call served less than it asked for (a read's range,
	// a search's matches or the listing) because of a cap or the remaining
	// byte budget.
	Truncated bool `json:"truncated,omitempty"`
	// ScanLimited: a search stopped at its scan bound before every file
	// under its prefix was searched.
	ScanLimited bool `json:"scan_limited,omitempty"`
	// ArgumentBytes is the length of a refused argument the record cannot
	// hold (a path or search text that is no evidence path, looks like a
	// credential or is too long); the value itself is not stored.
	ArgumentBytes int `json:"argument_bytes,omitempty"`
}

// Served reports a tool call that sent source lines (a read's range or a
// search's matching lines).
func (c ToolCall) Served() bool { return c.Refusal == "" && (c.EvidenceID != "" || c.Hits > 0) }

// ToolDigest chains the ordered tool calls: d0 is the SHA-256 of nothing
// and d(i) the SHA-256 of d(i-1) and the JSON of call i, hex; "" without
// calls. The same calls in the same order give the same digest.
func ToolDigest(calls []ToolCall) string {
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

// ExploringStage reports a stage whose calls may explore.
func ExploringStage(stage string) bool { return stage == StageInvestigate || stage == StageVerify }

// checkExploration validates the exploration fields of a record's calls: an
// exploring stage, known tools and refusal codes, safe paths and queries,
// a read's evidence an explored excerpt of exactly its range, and the
// digest recomputed from the calls.
func checkExploration(r Record, catalog map[string]Excerpt) error {
	explored := exploredEvidence(r)
	any := explored > 0
	for _, c := range r.Calls {
		if c.Turns == 0 && c.ToolCalls == nil && c.ToolDigest == "" {
			continue
		}
		any = true
		// A call with tool calls had at least one step (opencode.stepsSeen):
		// the report counts a call as exploring by its turns.
		if c.Turns < 1 || len(c.ToolCalls) > MaxToolCalls || c.ToolDigest != ToolDigest(c.ToolCalls) {
			return invalid("exploration of a call")
		}
		for _, t := range c.ToolCalls {
			if err := checkToolCall(t, catalog); err != nil {
				return err
			}
		}
	}
	if err := checkSearchShown(r); err != nil {
		return err
	}
	any = any || len(r.SearchShown) > 0
	switch {
	case any && !ExploringStage(r.Stage):
		return invalid("exploration on a stage that does not explore")
	case explored > MaxExploredEvidence:
		return invalid("explored evidence")
	}
	return nil
}

// checkSearchShown validates the search hits of a reduced record: only
// with LimExplorationReduced, recordable paths in ascending order, each
// once, with ascending line numbers.
func checkSearchShown(r Record) error {
	if r.SearchShown == nil {
		return nil
	}
	bad := invalid("search_shown")
	if len(r.SearchShown) == 0 || len(r.SearchShown) > MaxSearchShown || !slices.Contains(r.Limitations, LimExplorationReduced) {
		return bad
	}
	for i, s := range r.SearchShown {
		if !RecordablePath(s.Path) || (i > 0 && r.SearchShown[i-1].Path >= s.Path) || (s.Lines != nil && len(s.Lines) == 0) {
			return bad
		}
		for k, l := range s.Lines {
			if l < 1 || (k > 0 && s.Lines[k-1] >= l) {
				return bad
			}
		}
	}
	return nil
}

func checkToolCall(t ToolCall, catalog map[string]Excerpt) error {
	path := func(p string) bool { return p == "" || RecordablePath(p) }
	bad := func() error { return invalid("tool call") }
	switch {
	case t.Tool != ToolRead && t.Tool != ToolSearch && t.Tool != ToolList && t.Tool != ToolUnknown:
		return bad()
	case t.Refusal != "" && (!slices.Contains(ToolRefusals, t.Refusal) || t.Bytes != 0 || t.EvidenceID != "" || t.Hits != 0 || t.HitPaths != nil ||
		t.HitLines != nil || t.Truncated || t.ScanLimited):
		return bad()
	case t.ArgumentBytes < 0 || t.ArgumentBytes > MaxArgumentBytes || (t.ArgumentBytes > 0 && t.Refusal == ""):
		return bad()
	case !path(t.Path) || t.Bytes < 0 || t.StartLine < 0 || t.EndLine < 0 || t.Hits < 0 || t.Hits > MaxSearchHits || len(t.HitPaths) > t.Hits:
		return bad()
	case t.Query != "" && (t.Tool != ToolSearch || !RecordableQuery(t.Query)):
		return bad()
	case t.Tool == ToolUnknown && (t.Refusal == "" || t.Path != ""):
		return bad()
	case t.Tool != ToolRead && (t.EvidenceID != "" || t.StartLine != 0 || t.EndLine != 0):
		return bad()
	case t.Tool != ToolSearch && (t.Hits != 0 || t.HitPaths != nil || t.HitLines != nil || t.ScanLimited):
		return bad()
	case t.HitLines != nil && len(t.HitLines) != len(t.HitPaths):
		return bad()
	}
	for i, p := range t.HitPaths {
		if p == "" || !path(p) || (i > 0 && t.HitPaths[i-1] >= p) {
			return bad()
		}
	}
	if t.HitLines != nil {
		n := 0
		for _, lines := range t.HitLines {
			if len(lines) == 0 {
				return bad()
			}
			for i, l := range lines {
				if l < 1 || (i > 0 && lines[i-1] >= l) {
					return bad()
				}
			}
			n += len(lines)
		}
		if n != t.Hits {
			return bad()
		}
	}
	if t.Tool == ToolRead && t.Refusal == "" {
		e, ok := catalog[t.EvidenceID]
		if !ok || e.Path != t.Path || e.Start != t.StartLine || e.End != t.EndLine || t.Bytes == 0 {
			return invalid("tool call evidence")
		}
	}
	return nil
}

func exploredEvidence(r Record) int {
	n := 0
	for _, e := range r.Evidence {
		if e.Origin == OriginExplored {
			n++
		}
	}
	return n
}

// ExploredLines is the number of distinct source lines an exploring record
// was served by reads: the union of its explored ranges per path.
func ExploredLines(r Record) int {
	lines := map[string]map[int]bool{}
	for _, e := range r.Evidence {
		if e.Origin != OriginExplored {
			continue
		}
		if lines[e.Path] == nil {
			lines[e.Path] = map[int]bool{}
		}
		for n := e.Start; n <= e.End; n++ {
			lines[e.Path][n] = true
		}
	}
	n := 0
	for _, l := range lines {
		n += len(l)
	}
	return n
}
