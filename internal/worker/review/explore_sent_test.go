package review

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// sentChecker checks, at every exploring request, that each code or test
// excerpt the request carries opens its file to the tools across the pull
// request's boundary: the record's evidence was complete when the request
// was built. It then answers as exploringCaller does.
type sentChecker struct {
	*exploringCaller
	t       *testing.T
	checked map[string]int // role: excerpt files checked outside the change
	changed map[string]bool
}

func (c *sentChecker) Review(ctx context.Context, r executor.Runner, q opencode.Request) opencode.Reply {
	if q.Explore != nil {
		var walk func(v any)
		walk = func(v any) {
			switch x := v.(type) {
			case map[string]any:
				p, _ := x["path"].(string)
				kind, _ := x["kind"].(string)
				if _, id := x["id"]; id && p != "" && (kind == "code" || kind == "test") && !c.changed[p] {
					if _, code, err := q.Explore.Lines(p); err != nil || code == explore.RefuseOutsideChange {
						c.t.Errorf("%s request: sent %s refused %q %v", q.Role, p, code, err)
					}
					c.checked[q.Role]++
				}
				for _, y := range x {
					walk(y)
				}
			case []any:
				for _, y := range x {
					walk(y)
				}
			}
		}
		var in any
		if json.Unmarshal(q.Input, &in) != nil {
			c.t.Errorf("%s request input", q.Role)
		}
		walk(in)
	}
	return c.exploringCaller.Review(ctx, r, q)
}

// In a pull request, every exploring role's first request already opens
// the files of the code and test excerpts it sends: the record's evidence
// is set before the request (and its tool source) is built.
func TestExploringRequestsOpenTheirSentFiles(t *testing.T) {
	j := exploreJob(t)
	j.PullRequest = &domain.PullRequestJob{Changed: []string{"svc/b/charge.go"}}
	c := &sentChecker{exploringCaller: &exploringCaller{script: validScript(t)}, t: t, checked: map[string]int{}, changed: map[string]bool{"svc/b/charge.go": true}}
	runRole(t, j, vetStub{}, c, "1.30.0")
	t.Logf("sent files outside the change checked: %v", c.checked)
	if c.checked["investigate"] == 0 {
		t.Fatal("no exploring investigation sent a file outside the change: the test checks nothing")
	}
}
