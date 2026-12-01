package record

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Read-only exploration (docs/REVIEW.md#읽기-전용-탐색). An exploring call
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
)

// ToolRefusals lists every refusal code.
var ToolRefusals = []string{ToolNotInSnapshot, ToolExcluded, ToolSymlink, ToolWithheld, ToolOutsideScope, ToolOutsideChange,
	ToolGenerated, ToolTooLarge, ToolUnreadable, ToolInvalid, ToolBudget}

// Bounds of the exploration records. MaxToolCalls bounds the tool calls of
// one model call (the budget, its grace and calls past it until the call
// is cancelled); MaxExploredEvidence the explored excerpts of one record.
const (
	MaxToolCalls        = 96
	MaxSearchHits       = 40
	MaxToolQuery        = 200
	MaxExploredEvidence = RoleMaxCalls * MaxToolCalls
)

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
	Refusal    string   `json:"refusal,omitempty"`
	Bytes      int      `json:"bytes"`
	// Truncated: the call served less than it asked for (a read's range,
	// a search's matches or the listing) because of a cap or the remaining
	// byte budget.
	Truncated bool `json:"truncated,omitempty"`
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
	switch {
	case any && !ExploringStage(r.Stage):
		return invalid("exploration on a stage that does not explore")
	case explored > MaxExploredEvidence:
		return invalid("explored evidence")
	}
	return nil
}

func checkToolCall(t ToolCall, catalog map[string]Excerpt) error {
	path := func(p string) bool {
		return p == "" || (domain.ValidateEvidencePath(p) == nil && !Sensitive([]byte(p)))
	}
	bad := func() error { return invalid("tool call") }
	switch {
	case t.Tool != ToolRead && t.Tool != ToolSearch && t.Tool != ToolList && t.Tool != ToolUnknown:
		return bad()
	case t.Refusal != "" && (!slices.Contains(ToolRefusals, t.Refusal) || t.Bytes != 0 || t.EvidenceID != "" || t.Hits != 0 || t.HitPaths != nil || t.Truncated):
		return bad()
	case !path(t.Path) || t.Bytes < 0 || t.StartLine < 0 || t.EndLine < 0 || t.Hits < 0 || t.Hits > MaxSearchHits || len(t.HitPaths) > t.Hits:
		return bad()
	case t.Query != "" && (t.Tool != ToolSearch || JSONLen(t.Query) > MaxToolQuery+2 || !SafeText(t.Query) || Sensitive([]byte(t.Query))):
		return bad()
	case t.Tool == ToolUnknown && (t.Refusal == "" || t.Path != ""):
		return bad()
	case t.Tool != ToolRead && (t.EvidenceID != "" || t.StartLine != 0 || t.EndLine != 0):
		return bad()
	case t.Tool != ToolSearch && (t.Hits != 0 || t.HitPaths != nil):
		return bad()
	}
	for i, p := range t.HitPaths {
		if p == "" || !path(p) || (i > 0 && t.HitPaths[i-1] >= p) {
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
