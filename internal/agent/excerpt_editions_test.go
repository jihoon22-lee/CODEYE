package agent

import (
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// TC-456: the worker learns the excerpt editions its controller reads from
// the job; an older controller sends none, so the worker keeps to the
// editions every controller reads.
func TestBuildJobPassesTheControllerExcerptEditions(t *testing.T) {
	ag := Agent{cfg: Config{}}
	a := activeAttempt{}
	a.job.Source = nodeproto.JobSource{Kind: "git"}
	if j := ag.buildJob(&a); j.SourceExcerptEditions != nil {
		t.Fatalf("editions %v from a controller that named none", j.SourceExcerptEditions)
	}
	a.job.SourceExcerptEditions = sourceexcerpt.ReadableEditions
	if j := ag.buildJob(&a); !slices.Contains(j.SourceExcerptEditions, sourceexcerpt.WideVersion) {
		t.Fatalf("editions %v lost on the way to the worker", j.SourceExcerptEditions)
	}
}
