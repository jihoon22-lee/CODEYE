package domain

import "testing"

// TC-1352: only a head in the base repository itself is the project's own
// code; another repository, or one GitHub no longer names, is a fork head,
// and the node job carries it.
func TestPullRequestHeadFromFork(t *testing.T) {
	for head, fork := range map[string]bool{"acme/widget": false, "ACME/Widget": false, "someone/widget": true, "": true} {
		p := PullRequest{Repository: "acme/widget", HeadRepository: head, BaseSHA: "1", HeadSHA: "2"}
		if p.HeadFromFork() != fork || p.Job().HeadFork != fork {
			t.Fatalf("head %q: fork %v, job %v", head, p.HeadFromFork(), p.Job().HeadFork)
		}
	}
}
