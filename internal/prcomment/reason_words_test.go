package prcomment

import (
	"os"
	"regexp"
	"slices"
	"testing"
	"unicode"
)

// declared reads the codes of the constants of a source file whose names start
// with prefix.
func declared(t *testing.T, file, prefix string) []string {
	t.Helper()
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, m := range regexp.MustCompile(`\b`+prefix+`[A-Z][A-Za-z]*\s*=\s*"([a-z_]+)"`).FindAllSubmatch(source, -1) {
		codes = append(codes, string(m[1]))
	}
	if len(codes) == 0 {
		t.Fatalf("no %s constants in %s", prefix, file)
	}
	return codes
}

// TC-1888: the comment left on GitHub gives every reason of its line comments
// in words.
func TestLineCommentReasonsHaveWords(t *testing.T) {
	// A permission reason added to the check counts until it is named here as
	// one that never refuses a comment.
	neverRefusesComment := []string{"read_request_succeeded", "classic_scope", "token_permissions_not_exposed", "issues_disabled",
		"repository_empty", "repository_not_given", "account_unknown"}
	codes := slices.Concat(
		declared(t, "inline.go", "InlineReason"),
		[]string{ReasonStore},
		declared(t, "../github/client.go", "Kind"),
		slices.DeleteFunc(declared(t, "../github/permissions.go", "Reason"), func(c string) bool { return slices.Contains(neverRefusesComment, c) }),
	)
	for _, code := range codes {
		text := inlineReason(code)
		if !slices.ContainsFunc([]rune(text), func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) {
			t.Errorf("%s reads as %q", code, text)
		}
	}
}
