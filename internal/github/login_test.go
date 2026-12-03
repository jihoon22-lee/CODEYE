package github

import (
	"context"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
)

// An account login is bounded and free of spaces, control characters and
// markup; GET /user with another login is KindInvalid.
func TestAccountLoginForm(t *testing.T) {
	for _, ok := range []string{"octo", "Octo-Cat", "a", "user_ent", "first.last", strings.Repeat("a", 100)} {
		if !ValidLogin(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "-lead", "with space", "octo\x1b[31m", "a\nb", "<b>", "x@y", strings.Repeat("a", 101), "é"} {
		if ValidLogin(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
	const token = "ghp_logintesttokenvalue000000000000"
	fake := githubtest.New(token, "octo\tcat")
	defer fake.Close()
	c := &Client{BaseURL: fake.URL, Token: token}
	if _, err := c.User(context.Background()); KindOf(err) != KindInvalid {
		t.Fatalf("odd login: %v", err)
	}
}
