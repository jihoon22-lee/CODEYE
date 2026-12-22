// Package record holds what the report needs to read the model review of an
// earlier release: its task keys, its codes and bounds, and the rules its
// excerpts, comparisons and prose follow. It also holds the path rules every
// report uses (PathClass, ResultPathClass, SourceKind). It does no I/O and
// imports no process or model code, so a published report can be checked on
// its own.
package record

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Media types of the artifacts a review left.
const (
	MediaType      = "application/vnd.codeye.review+json"
	ScopeMediaType = "application/vnd.codeye.review-scope+json"
	// SessionLogMediaType is the tool log of a review session.
	SessionLogMediaType = "application/vnd.codeye.review-session+json"
)

// Schema versions of a review record that report builders tell apart.
const (
	// SchemaVersionWorkflow added accepted HTTP route selections to the
	// documents record.
	SchemaVersionWorkflow = "0.5"
	// SchemaVersionWorkflowReading kept the submitted HTTP source context of
	// a whole-run investigation.
	SchemaVersionWorkflowReading = "0.6"
	// SchemaVersionCitedLines sent whole files and declarations with line
	// numbers: the evidence holds the line ranges the model cited,
	// candidates explain their mechanism and the prose bounds are wider.
	SchemaVersionCitedLines = "0.7"
	// SchemaVersionTriage is the classification of the tool diagnostics.
	SchemaVersionTriage = "0.8"
	// SchemaVersionLeads added the leads of an investigation and their
	// follow-up.
	SchemaVersionLeads = "0.9"
)

const (
	// LimCandidateNotShipped marks an investigation candidate the review did
	// not check again: all of its code and test evidence lies on paths that
	// are not shipped code (PathClass).
	LimCandidateNotShipped = "candidate_not_shipped"
	// LimHypothesisNotShipped marks a finding of an interpretation hypothesis
	// whose tool diagnostics and code evidence all lie on paths that are not
	// shipped code (HypothesisNotShipped).
	LimHypothesisNotShipped = "hypothesis_not_shipped"

	// Items of a role's output left out because a fault of form could not be
	// resolved in them. The report shows each as a gap of its section.
	LimCandidateOmitted      = "review_candidate_omitted"
	LimInterpretItemsOmitted = "interpretation_items_omitted"
)

// Task reasons of a verify task that left candidates unreviewed: the model
// gave no acceptable verdict for some (ReasonOutputIncomplete), or the
// request could not carry them (ReasonInputIncomplete). The task failed; the
// report shows the accepted verdicts (docs/DECISIONS.md A59).
const (
	ReasonOutputIncomplete = "review_output_incomplete"
	ReasonInputIncomplete  = "review_input_incomplete"
)

const (
	// MaxSourceBytes bounds a snapshot file a model is shown, and so the
	// number of lines of a non-empty file.
	MaxSourceBytes = 512 << 10
	// LegacyProseText bounds the JSON-encoded size of one model prose field
	// before SchemaVersionCitedLines, MaxProseText from it on.
	LegacyProseText = 400
	MaxProseText    = 1200
)

// Excerpt is one evidence item: a line range of a snapshot file.
type Excerpt struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256,omitempty"`
	Start  int    `json:"start_line"`
	End    int    `json:"end_line"`
	Kind   string `json:"kind"`
	Origin string `json:"origin,omitempty"`
	Symbol string `json:"symbol,omitempty"`
	// DirectivePath is the authored guide that brought a docstring or rustdoc into
	// the public docs. Path still identifies the actual .py blob and lines.
	DirectivePath    string           `json:"directive_path,omitempty"`
	PackageReference PackageReference `json:"package_reference,omitzero"`
}

// CandidateText is what an investigation said of one candidate.
type CandidateText struct {
	ID           string `json:"id,omitempty"`
	Title        string `json:"title"`
	Condition    string `json:"condition"`
	Impact       string `json:"impact"`
	Improvement  string `json:"improvement"`
	Counterpoint string `json:"counterpoint"`
	// Mechanism is how the cited lines produce the failure
	// (SchemaVersionCitedLines).
	Mechanism string   `json:"mechanism,omitempty"`
	Evidence  []string `json:"evidence_ids"`
}

// Candidate is a candidate with its origin stage and, for interpret, the
// tool observations it is linked to.
type Candidate struct {
	CandidateText
	Origin         string   `json:"origin"`
	ObservationIDs []string `json:"observation_ids,omitempty"`
}

// ExcerptID binds an evidence ID to the snapshot, path, blob and line range.
func ExcerptID(snapshot, path, sha string, start, end int) string {
	id := domain.Digest(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%d:%d", snapshot, path, sha, start, end))
	return "ev_" + id[:24]
}

// Sensitive reports credential-like content that must not reach a model or
// a report.
func Sensitive(b []byte) bool { return credshape.Credential(b) }

// safeText bounds model prose a report keeps.
func safeText(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 2400 && !Sensitive([]byte(s))
}

// ProseText reports model prose of at most limit JSON-encoded bytes that
// holds nothing credential-like and claims no execution.
func ProseText(s string, limit int) bool {
	return safeText(s) && JSONLen(s) <= limit && !ClaimsExecution(s)
}

// JSONLen is the size of s encoded as a JSON string by encoding/json
// (HTML-escaped, so <, > and & take six bytes each).
func JSONLen(s string) int {
	b, _ := json.Marshal(s)
	return len(b)
}

// Execution claims: affirmative past-tense statements of running, executing,
// passing tests or reproducing. Negations ("실행하지 않았다") and reported
// speech ("실행했다고 볼 수 없다") do not match. This is a heuristic guard on
// model prose, not a proof that a claim is absent.
var executionClaim = regexp.MustCompile(`(재현|실행|통과)(됨|된 것|되는 것)[을를] 확인(했|하였)|(재현|실행|구동|통과)(했|하였|됐|되었|해 ?봤|해 ?보았|해 ?본 결과)(다|고|으며|음|습니다|으나|지만|으므로|는데)?(?:[.,!\s)]|$)|(?i:\b(?:i|we)\s+(?:have\s+)?(?:ran|run|executed|reproduced|re-ran)\b)|(?i:\b(?:successfully|was|were|been)\s+reproduced\b)|(?i:\btests?\s+(?:passed|have\s+passed)\b)`)

// ClaimsExecution reports model prose that claims an execution or a
// reproduction the platform never performed.
func ClaimsExecution(s string) bool { return executionClaim.MatchString(s) }

var (
	code  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ValidCode reports a fixed reason/limitation code.
func ValidCode(s string) bool { return code.MatchString(s) }

// ValidScopePath accepts "." or a snapshot-relative path.
func ValidScopePath(p string) bool { return p == "." || domain.ValidateEvidencePath(p) == nil }

// ScopeUnder reports whether p is dir or lies below it.
func ScopeUnder(p, dir string) bool { return dir == "." || p == dir || strings.HasPrefix(p, dir+"/") }

// refs checks 1..max unique IDs of the catalog whose kinds are in want.
func refs(ids []string, catalog map[string]Excerpt, max int, want ...string) bool {
	if len(ids) == 0 || len(ids) > max {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		e, ok := catalog[id]
		if !ok || seen[id] || !slices.Contains(want, e.Kind) {
			return false
		}
		seen[id] = true
	}
	return true
}
