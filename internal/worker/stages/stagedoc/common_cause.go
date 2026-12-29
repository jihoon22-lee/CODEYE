package stagedoc

import (
	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

// Cause binds a judgment to a single line and a digest of the cause,
// trigger and effect, without including another copy of model prose.
type Cause struct {
	ProblemID string `json:"problem_id"`
	Location  string `json:"location"`
	Signature string `json:"signature"`
}

// Within reports whether the same source line was cited in a record.
func (c Cause) Within(locations []string) bool {
	p, ok := guide.ParsePlace(c.Location)
	if !ok || p.Start <= 0 || p.Start != p.End {
		return false
	}
	for _, s := range locations {
		at, ok := guide.ParsePlace(s)
		if ok && p.Path == at.Path && at.Start <= p.Start && p.Start <= at.End {
			return true
		}
	}
	return false
}
