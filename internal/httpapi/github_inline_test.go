package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// The run view's comment block carries the recorded line-comment outcome as
// it was stored: counts, reason and review address, null before an attempt.
func TestRunViewShowsLineCommentOutcome(t *testing.T) {
	pin := domain.PullRequest{Host: "github.com", Repository: "acme/widget", Number: 7, HeadSHA: strings.Repeat("a", 40), BaseSHA: strings.Repeat("b", 40), Comment: true}
	reason := "github_forbidden"
	row := &postgres.PullRequestComment{State: postgres.CommentPosted, Reason: &reason, UpdatedAt: time.Now(),
		Inline: &postgres.InlineOutcome{State: postgres.InlineOutcomePartial, Limit: 10, Posted: 2, Already: 1, Outside: 3, OverLimit: 4, NotPosted: 1, Reason: "review_rejected",
			ReviewURL: "https://github.com/acme/widget/pull/7#pullrequestreview-5"}}
	raw, err := json.Marshal(pullRequestViewOf(&postgres.RunPullRequest{Pin: pin, Comment: row}).Comment)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	want := `{"already_posted":1,"limit":10,"not_posted":1,"outside_changes":3,"over_limit":4,"posted":2,"reason":"review_rejected","review_url":"https://github.com/acme/widget/pull/7#pullrequestreview-5","state":"partial"}`
	inline, _ := json.Marshal(got["inline"])
	if string(inline) != want {
		t.Fatalf("inline %s", inline)
	}
	row.Inline = nil
	raw, _ = json.Marshal(pullRequestViewOf(&postgres.RunPullRequest{Pin: pin, Comment: row}).Comment)
	if !strings.Contains(string(raw), `"inline":null`) {
		t.Fatalf("no outcome %s", raw)
	}
}
