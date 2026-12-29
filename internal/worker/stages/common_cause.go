package stages

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// These descriptions are compared as a set of exact values. The code
// locations and checked source ranges are verified independently.
type commonCause struct {
	Location string `json:"location"`
	Cause    string `json:"cause"`
	Trigger  string `json:"trigger"`
	Effect   string `json:"effect"`
}

func (p *pen) noteCause(raw json.RawMessage, spec *commonCause) {
	var verdict guide.Entry
	if json.Unmarshal(raw, &verdict) != nil {
		return
	}
	id := verdict.Str("problem_id")
	delete(p.causes, id)
	if spec == nil || !slices.Contains([]string{guide.VerdictByCode, guide.VerdictReproduced}, verdict.Str("verdict")) {
		return
	}
	point := stagedoc.Cause{ProblemID: id, Location: spec.Location}
	if !point.Within(p.subjects[id].Strs("locations")) || !point.Within(verdict.Strs("locations")) {
		return
	}
	keys := []string{normalized(spec.Cause), normalized(spec.Trigger), normalized(spec.Effect)}
	for _, s := range keys {
		if len([]rune(s)) < 4 || s != p.mask(s) || strings.ToLower(s) == "unknown" {
			return
		}
	}
	point.Signature = inputHash(point.Location, keys)
	p.causes[id] = point
}
