package githubtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) reviewJSON(repo string, n int, rv *Review) map[string]any {
	return map[string]any{"id": rv.ID, "body": rv.Body, "commit_id": rv.CommitID, "state": "COMMENTED",
		"html_url": fmt.Sprintf("https://github.com/%s/pull/%d#pullrequestreview-%d", repo, n, rv.ID), "user": map[string]any{"login": rv.Author, "id": 7}}
}

func (s *Server) reviewCommentJSON(repo string, n int, rv *Review, c ReviewComment) map[string]any {
	out := map[string]any{"id": c.ID, "path": c.Path, "body": c.Body, "line": c.Line, "side": c.Side, "pull_request_review_id": rv.ID, "start_line": nil,
		"html_url": fmt.Sprintf("https://github.com/%s/pull/%d#discussion_r%d", repo, n, c.ID), "user": map[string]any{"login": rv.Author, "id": 7}}
	if c.StartLine > 0 {
		out["start_line"] = c.StartLine
	}
	return out
}

// serveLineComments lists the line comments of all reviews of a pull request.
// Unlike the listing of one review it says where each stands now: line is null
// for an outdated comment.
func (s *Server) serveLineComments(w http.ResponseWriter, r *http.Request, repo string, n int) {
	s.mu.Lock()
	all := []map[string]any{}
	for _, rv := range s.reviews[key(repo, n)] {
		for _, c := range rv.Comments {
			out := s.reviewCommentJSON(repo, n, rv, c)
			out["original_line"] = c.Line
			if c.Outdated {
				out["line"], out["start_line"] = nil, nil
			}
			all = append(all, out)
		}
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := s.perPage(r)
	s.mu.Unlock()
	from := min((page-1)*size, len(all))
	to := min(from+size, len(all))
	if to < len(all) {
		w.Header().Set("Link", fmt.Sprintf(`<%s%s?per_page=%d&page=%d>; rel="next"`, s.URL, r.URL.Path, size, page+1))
	}
	writeJSON(w, http.StatusOK, all[from:to])
}

// serveReviews answers the reviews of a pull request: list, create (event
// COMMENT, the current head as commit_id, line comments checked against the
// declared Commentable ranges), and one review's comments.
func (s *Server) serveReviews(w http.ResponseWriter, r *http.Request, repo string, n int, rest []string, login string) {
	s.mu.Lock()
	p := s.pulls[key(repo, n)]
	var pr PullRequest
	if p != nil {
		pr = *p
	}
	reader, private := s.Private[strings.ToLower(repo)]
	s.mu.Unlock()
	if p == nil || (private && reader != login) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	switch {
	case len(rest) == 0 && r.Method == http.MethodGet:
		s.mu.Lock()
		all := s.reviews[key(repo, n)]
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		size := s.perPage(r)
		from := (page - 1) * size
		to := min(from+size, len(all))
		out := []map[string]any{}
		for i := from; i < to; i++ {
			out = append(out, s.reviewJSON(repo, n, all[i]))
		}
		s.mu.Unlock()
		if to < len(all) {
			w.Header().Set("Link", fmt.Sprintf(`<%s%s?per_page=%d&page=%d>; rel="next"`, s.URL, r.URL.Path, size, page+1))
		}
		writeJSON(w, http.StatusOK, out)
	case len(rest) == 0 && r.Method == http.MethodPost:
		s.createReview(w, r, repo, n, pr, login)
	case len(rest) == 2 && rest[1] == "comments" && r.Method == http.MethodGet:
		id, _ := strconv.ParseInt(rest[0], 10, 64)
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, rv := range s.reviews[key(repo, n)] {
			if rv.ID == id {
				out := []map[string]any{}
				for _, c := range rv.Comments {
					out = append(out, s.reviewCommentJSON(repo, n, rv, c))
				}
				writeJSON(w, http.StatusOK, out)
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
	}
}

func (s *Server) createReview(w http.ResponseWriter, r *http.Request, repo string, n int, pr PullRequest, login string) {
	if login == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Requires authentication"})
		return
	}
	var in struct {
		CommitID string `json:"commit_id"`
		Body     string `json:"body"`
		Event    string `json:"event"`
		Comments []struct {
			Path      string `json:"path"`
			Body      string `json:"body"`
			Line      int    `json:"line"`
			Side      string `json:"side"`
			StartLine *int   `json:"start_line"`
			StartSide string `json:"start_side"`
			Position  *int   `json:"position"`
		} `json:"comments"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.Event != "COMMENT" || in.Body == "" || in.CommitID != pr.HeadSHA {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Unprocessable Entity", "errors": []string{"review is not valid"}})
		return
	}
	rv := &Review{Author: login, Body: in.Body, CommitID: in.CommitID, Event: in.Event}
	for _, c := range in.Comments {
		ok := c.Path != "" && c.Body != "" && c.Line > 0 && c.Side == "RIGHT" && c.Position == nil
		start := c.Line
		if c.StartLine != nil {
			start = *c.StartLine
			ok = ok && start >= 1 && start < c.Line && c.StartSide == "RIGHT"
		}
		inHunk := false
		for _, h := range pr.Commentable[c.Path] {
			if start >= h[0] && c.Line <= h[1] {
				inHunk = true
			}
		}
		if !ok || !inHunk {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Unprocessable Entity", "errors": []string{"Line could not be resolved"}})
			return
		}
		rv.Comments = append(rv.Comments, ReviewComment{Path: c.Path, Body: c.Body, Line: c.Line, StartLine: start * boolInt(c.StartLine != nil), Side: c.Side, StartSide: c.StartSide})
	}
	s.mu.Lock()
	hold := s.reviewHold
	s.mu.Unlock()
	if hold != nil {
		<-hold
	}
	s.mu.Lock()
	s.nextID++
	rv.ID = s.nextID
	for i := range rv.Comments {
		s.nextID++
		rv.Comments[i].ID = s.nextID
	}
	s.reviews[key(repo, n)] = append(s.reviews[key(repo, n)], rv)
	out := s.reviewJSON(repo, n, rv)
	lose, delay, raw := s.reviewLoseAnswer, s.reviewDelay, s.reviewRaw
	s.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	if lose {
		writeJSON(w, http.StatusBadGateway, map[string]string{"message": "Server Error"})
		return
	}
	if raw != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
