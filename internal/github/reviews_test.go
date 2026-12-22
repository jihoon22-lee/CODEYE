package github

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The head-side line range of each hunk: added and unchanged lines count,
// deleted lines and "\ No newline" do not, a hunk of deletions only has no
// range, and anything that is not a hunk fails.
func TestDiffHunks(t *testing.T) {
	for _, c := range []struct {
		name, patch string
		want        string
		ok          bool
	}{
		{"added and context", "@@ -1,3 +1,4 @@\n a\n+b\n c\n d", "[[1 4]]", true},
		{"deleted lines take no head number", "@@ -10,4 +10,2 @@\n a\n-b\n-c\n d", "[[10 11]]", true},
		{"two hunks", "@@ -1,2 +1,3 @@\n a\n+b\n c\n@@ -40,2 +41,2 @@\n x\n-y\n+z", "[[1 3] [41 42]]", true},
		{"deletions only", "@@ -5,2 +4,0 @@\n-a\n-b", "[]", true},
		{"new file", "@@ -0,0 +1,2 @@\n+a\n+b", "[[1 2]]", true},
		{"no newline at end", "@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n\\ No newline at end of file", "[[1 1]]", true},
		{"trailing line break", "@@ -1 +1,2 @@\n a\n+b\n", "[[1 2]]", true},
		{"text before the hunk", "diff --git a/x b/x\n@@ -1 +1 @@\n a", "", false},
		{"broken header", "@@ nonsense @@\n a", "", false},
		{"unknown line", "@@ -1 +1 @@\n a\n?b", "", false},
	} {
		got, ok := DiffHunks(c.patch)
		if ok != c.ok || (ok && fmt.Sprint(got) != c.want) {
			t.Errorf("%s: %v %v, want %s %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// One review request: the pinned commit, the COMMENT event, a body, and
// line comments by head-side line (start_line only for a range); the token
// goes in the header only.
func TestCreateReviewRequestShape(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/acme/widget/pulls/7/reviews" {
			http.NotFound(w, r)
			return
		}
		auth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":55,"html_url":"https://github.com/acme/widget/pull/7#pullrequestreview-55","commit_id":"x","state":"COMMENTED","body":"b"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "tok-review-123456")
	rv, err := c.CreateReview(t.Context(), "acme/widget", 7, ReviewRequest{CommitID: strings.Repeat("a", 40), Body: "b", Event: ReviewEventComment, Comments: []ReviewCommentDraft{
		{Path: "a.go", Body: "one", Line: 4, Side: SideRight},
		{Path: "a.go", Body: "range", Line: 6, Side: SideRight, StartLine: 5, StartSide: SideRight},
	}})
	if err != nil || rv.ID != 55 || auth != "Bearer tok-review-123456" {
		t.Fatalf("%+v %v %q", rv, err, auth)
	}
	raw, _ := json.Marshal(got)
	want := `{"body":"b","comments":[{"body":"one","line":4,"path":"a.go","side":"RIGHT"},{"body":"range","line":6,"path":"a.go","side":"RIGHT","start_line":5,"start_side":"RIGHT"}],"commit_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","event":"COMMENT"}`
	if string(raw) != want {
		t.Fatalf("request\n%s\nwant\n%s", raw, want)
	}
	if strings.Contains(string(raw), "tok-review") || strings.Contains(string(raw), "position") {
		t.Fatal("token or position in the body")
	}
}

// A 422 keeps its status (the poster splits the review on it); a rate
// limit and a refusal keep their kinds.
func TestCreateReviewErrors(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		kind   string
	}{
		{422, `{"message":"Unprocessable Entity","errors":["Line could not be resolved"]}`, KindInvalid},
		{403, `{"message":"Resource not accessible by integration"}`, KindForbidden},
		{403, `{"message":"API rate limit exceeded"}`, KindRateLimited},
		{502, `{}`, KindUnavailable},
		// GitHub's documented "the endpoint has been spammed" 422, and a
		// secondary limit's message: a rate limit, not a refused line.
		{422, `{"message":"Validation Failed","errors":["was submitted too quickly"],"documentation_url":"…"} endpoint has been spammed`, KindRateLimited},
		{422, `{"message":"You have exceeded a secondary rate limit"}`, KindRateLimited},
		{422, `{"message":"abuse detection mechanism"}`, KindRateLimited},
		// A 2xx GitHub answered that CODEYE cannot read.
		{200, `{"id": "not a number"`, KindInvalid},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}))
		_, err := New(srv.URL, "tok-review-123456").CreateReview(t.Context(), "acme/widget", 7, ReviewRequest{})
		srv.Close()
		var e *Error
		if KindOf(err) != c.kind || !asError(err, &e) || e.Status != c.status || strings.Contains(err.Error(), "tok-review") {
			t.Errorf("%d %s: %v", c.status, c.body, err)
		}
	}
}

func asError(err error, e **Error) bool {
	x, ok := err.(*Error)
	*e = x
	return ok
}

// The line comments the change no longer shows, over the pages of the pull
// request's listing: GitHub gives those no line.
func TestOutdatedLineComments(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/repos/acme/widget/pulls/7/comments" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`[{"id":3,"position":1,"line":null,"original_line":9}]`))
			return
		}
		w.Header().Set("Link", `<`+srv.URL+`/repos/acme/widget/pulls/7/comments?per_page=100&page=2>; rel="next"`)
		_, _ = w.Write([]byte(`[{"id":1,"position":4,"line":12,"original_line":12},{"id":2,"position":1,"line":null,"original_line":30}]`))
	}))
	defer srv.Close()
	got, err := New(srv.URL, "tok-review-123456").OutdatedLineComments(t.Context(), "acme/widget", 7)
	if err != nil || fmt.Sprint(got) != "map[2:true 3:true]" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := New(srv.URL, "tok-review-123456").OutdatedLineComments(t.Context(), "acme/other", 7); KindOf(err) != KindNotFound {
		t.Fatalf("a missing pull request: %v", err)
	}
}
