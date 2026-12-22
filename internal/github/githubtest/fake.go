// Package githubtest is a fake GitHub REST API for tests: pull requests
// with paginated changed files and patches, conversation comments (list,
// create, update), repositories with issues (read, list by creator, create),
// the token's user, pull-request reviews with line comments (create, list,
// list a review's comments), and injected 401/403/404/429 answers.
// It records every request so tests can assert, for example, that a dry run
// never posted a comment.
package githubtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"
)

// File is a changed file of a fake pull request; Patch nil means GitHub
// returned no patch (binary or too large).
type File struct {
	Filename         string  `json:"filename"`
	Status           string  `json:"status"`
	PreviousFilename string  `json:"previous_filename,omitempty"`
	Patch            *string `json:"patch,omitempty"`
}

// PullRequest is a fake pull request.
type PullRequest struct {
	Number   int
	Title    string
	Body     string // the description ("" is sent as null)
	State    string
	BaseRef  string
	BaseSHA  string
	HeadRef  string
	HeadSHA  string
	HeadRepo string // OWNER/REPO of the head repository (a fork when different)
	Files    []File
	// ChangedFiles overrides the reported count (0: len(Files)).
	ChangedFiles int
	// Commentable are the head-side line ranges a review comment may name,
	// per path, as the test declares them (the fake does not read Patch):
	// a comment outside them, or a range across two of them, gets 422.
	Commentable map[string][][2]int
}

// Review is a stored pull-request review.
type Review struct {
	ID       int64
	Author   string
	Body     string
	CommitID string
	Event    string
	Comments []ReviewComment
}

// ReviewComment is a stored line comment of a review.
type ReviewComment struct {
	ID              int64
	Path, Body      string
	Line, StartLine int
	Side, StartSide string
	// Outdated: the line is no longer on the pull request's diff.
	Outdated bool
}

// Comment is a stored conversation comment.
type Comment struct {
	ID     int64
	Body   string
	Author string
}

// Repository is a fake repository for issues. IssuesOff answers an issue
// creation with 410 as GitHub does; ReadOnly logins get 403.
type Repository struct {
	IssuesOff bool
	ReadOnly  map[string]bool
	// CreateDelay holds the answer to an issue creation after the issue is
	// stored (a timeout whose outcome the client cannot know).
	CreateDelay time.Duration
}

// Issue is a stored issue (or, with PullRequest, a pull request as the
// issues listing returns it).
type Issue struct {
	Number      int64
	Title, Body string
	Author      string
	PullRequest bool
}

// Request is one recorded request.
type Request struct {
	Method, Path string
	// Authorized: the request carried "Authorization: Bearer <Token>" (or a
	// token of Users).
	Authorized bool
	// Login is the account of the token the request carried ("" anonymous).
	Login string
}

// Server is the fake API. Token is the accepted bearer token ("" accepts
// anonymous calls only); Login is the token's account.
type Server struct {
	*httptest.Server
	Token string
	Login string
	// Users are more accepted tokens and their accounts (token -> login).
	Users map[string]string
	// Private repositories ("owner/repo" -> the only login that may read
	// it): their pull requests are 404 to anyone else, as GitHub answers.
	Private map[string]string
	// PerPage is the files and comments page size (default 100).
	PerPage int
	// Fail answers every request whose path has this prefix with FailStatus
	// (429 and 403 with "rate limit" set the rate-limit headers).
	FailPrefix string
	FailStatus int
	FailBody   string
	// FailMethod limits the failure to one method ("" for every method).
	FailMethod string
	// reviewLoseAnswer stores a created review and answers 502, as when the
	// answer is lost (the client cannot know the review exists);
	// reviewDelay holds the answer after the review is stored (a timeout
	// whose outcome the client cannot know). SetReviewFault sets both.
	reviewLoseAnswer bool
	reviewDelay      time.Duration
	// reviewHold, when set, keeps each review from being made until it is
	// closed; the review is made even if the client went away meanwhile.
	reviewHold chan struct{}
	// reviewRaw, when set, is the 200 answer's body after a review is
	// stored (an answer the client cannot read).
	reviewRaw []byte

	mu       sync.Mutex
	pulls    map[string]*PullRequest // "owner/repo#n"
	comments map[string][]*Comment   // "owner/repo#n"
	repos    map[string]*Repository  // "owner/repo"
	issues   map[string][]*Issue     // "owner/repo", oldest first
	reviews  map[string][]*Review    // "owner/repo#n", oldest first
	nextID   int64
	requests []Request
}

// New starts a fake API.
func New(token, login string) *Server {
	s := &Server{Token: token, Login: login, pulls: map[string]*PullRequest{}, comments: map[string][]*Comment{},
		repos: map[string]*Repository{}, issues: map[string][]*Issue{}, reviews: map[string][]*Review{}, nextID: 1000}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func key(repo string, n int) string { return strings.ToLower(repo) + "#" + strconv.Itoa(n) }

// AddPullRequest registers pr in repo (OWNER/REPO).
func (s *Server) AddPullRequest(repo string, pr PullRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := pr
	s.pulls[key(repo, pr.Number)] = &c
}

// SetHead moves a pull request's head commit (a new push).
func (s *Server) SetHead(repo string, n int, sha string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.pulls[key(repo, n)]; p != nil {
		p.HeadSHA = sha
	}
}

// AddComment stores a comment written by author.
func (s *Server) AddComment(repo string, n int, author, body string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	s.comments[key(repo, n)] = append(s.comments[key(repo, n)], &Comment{ID: s.nextID, Body: body, Author: author})
	return s.nextID
}

// Comments returns a copy of a pull request's comments.
func (s *Server) Comments(repo string, n int) []Comment {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Comment
	for _, c := range s.comments[key(repo, n)] {
		out = append(out, *c)
	}
	return out
}

// SetReviewFault makes the next review creations lose their answer (502
// after the review is stored) or answer only after delay.
func (s *Server) SetReviewFault(lose bool, delay time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reviewLoseAnswer, s.reviewDelay = lose, delay
}

// SetReviewAnswer makes GitHub answer each review it stores with 200 and
// body as it is (nil restores the review's JSON).
func (s *Server) SetReviewAnswer(body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reviewRaw = body
}

// HoldReviews keeps GitHub making the reviews it is asked for until release
// is called: each review is stored only then, whether or not the client
// still waits, as a request still in flight when another poster looks.
func (s *Server) HoldReviews() (release func()) {
	hold := make(chan struct{})
	s.mu.Lock()
	s.reviewHold = hold
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			s.reviewHold = nil
			s.mu.Unlock()
			close(hold)
		})
	}
}

// Reviews returns a copy of a pull request's reviews, oldest first.
func (s *Server) Reviews(repo string, n int) []Review {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Review
	for _, r := range s.reviews[key(repo, n)] {
		c := *r
		c.Comments = append([]ReviewComment(nil), r.Comments...)
		out = append(out, c)
	}
	return out
}

// SetOutdated makes the line comments of a pull request on path outdated, as
// a push that changes their lines does, or current again.
func (s *Server) SetOutdated(repo string, n int, path string, outdated bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rv := range s.reviews[key(repo, n)] {
		for i := range rv.Comments {
			if rv.Comments[i].Path == path {
				rv.Comments[i].Outdated = outdated
			}
		}
	}
}

// DeleteReviewComments deletes the line comments of a pull request.
func (s *Server) DeleteReviewComments(repo string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rv := range s.reviews[key(repo, n)] {
		rv.Comments = nil
	}
}

// AddReview stores a review written by its Author (someone else's review,
// or a reply the test wants kept).
func (s *Server) AddReview(repo string, n int, rv Review) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	rv.ID = s.nextID
	s.reviews[key(repo, n)] = append(s.reviews[key(repo, n)], &rv)
	return rv.ID
}

// AddRepository registers repo (OWNER/REPO) for issues.
func (s *Server) AddRepository(repo string, r Repository) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := r
	s.repos[strings.ToLower(repo)] = &c
}

// AddIssue stores an issue (or a pull request) written by author and
// returns its number.
func (s *Server) AddIssue(repo string, in Issue) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := strings.ToLower(repo)
	in.Number = int64(len(s.issues[k]) + 1)
	s.issues[k] = append(s.issues[k], &in)
	return in.Number
}

// Issues returns a copy of a repository's issues, oldest first.
func (s *Server) Issues(repo string) []Issue {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Issue
	for _, i := range s.issues[strings.ToLower(repo)] {
		out = append(out, *i)
	}
	return out
}

// Requests returns the recorded requests.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Writes counts recorded POST and PATCH requests.
func (s *Server) Writes() int {
	n := 0
	for _, r := range s.Requests() {
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			n++
		}
	}
	return n
}

func (s *Server) perPage(r *http.Request) int {
	n := s.PerPage
	if n <= 0 {
		n = 100
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("per_page")); err == nil && v > 0 && v < n {
		n = v
	}
	return n
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// loginOf is the account of the request's bearer token ("" for none or
// an unknown token).
func (s *Server) loginOf(auth string) string {
	token, ok := strings.CutPrefix(auth, "Bearer ")
	if !ok || token == "" {
		return ""
	}
	if s.Token != "" && token == s.Token {
		return s.Login
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Users[token]
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	login := s.loginOf(auth)
	authorized := login != ""
	s.mu.Lock()
	s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, Authorized: authorized, Login: login})
	s.mu.Unlock()
	if s.FailPrefix != "" && strings.HasPrefix(r.URL.Path, s.FailPrefix) && (s.FailMethod == "" || s.FailMethod == r.Method) {
		if s.FailStatus == http.StatusTooManyRequests || strings.Contains(s.FailBody, "rate limit") {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("Retry-After", "60")
		}
		writeJSON(w, s.FailStatus, map[string]string{"message": s.FailBody})
		return
	}
	if auth != "" && !authorized {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Bad credentials"})
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/user":
		if !authorized {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Requires authentication"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"login": login, "id": 42})
	case len(parts) == 3 && parts[0] == "repos" && r.Method == http.MethodGet:
		s.serveRepository(w, parts[1]+"/"+parts[2])
	case len(parts) == 4 && parts[0] == "repos" && parts[3] == "issues":
		s.serveIssues(w, r, parts[1]+"/"+parts[2], login)
	case len(parts) >= 5 && parts[0] == "repos" && parts[3] == "pulls":
		if len(parts) >= 6 && parts[5] == "reviews" {
			n, _ := strconv.Atoi(parts[4])
			s.serveReviews(w, r, parts[1]+"/"+parts[2], n, parts[6:], login)
			return
		}
		if len(parts) == 6 && parts[5] == "comments" && r.Method == http.MethodGet {
			n, _ := strconv.Atoi(parts[4])
			s.serveLineComments(w, r, parts[1]+"/"+parts[2], n)
			return
		}
		s.servePull(w, r, parts[1]+"/"+parts[2], parts[4:], login)
	case len(parts) == 6 && parts[0] == "repos" && parts[3] == "issues" && parts[5] == "comments":
		n, _ := strconv.Atoi(parts[4])
		s.serveComments(w, r, parts[1]+"/"+parts[2], n, login)
	case len(parts) == 6 && parts[0] == "repos" && parts[3] == "issues" && parts[4] == "comments" && r.Method == http.MethodPatch:
		id, _ := strconv.ParseInt(parts[5], 10, 64)
		s.updateComment(w, r, parts[1]+"/"+parts[2], id, login)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
	}
}

func (s *Server) servePull(w http.ResponseWriter, r *http.Request, repo string, rest []string, login string) {
	n, _ := strconv.Atoi(rest[0])
	s.mu.Lock()
	p := s.pulls[key(repo, n)]
	var pr PullRequest
	if p != nil {
		pr = *p
	}
	s.mu.Unlock()
	s.mu.Lock()
	reader, private := s.Private[strings.ToLower(repo)]
	s.mu.Unlock()
	if p == nil || r.Method != http.MethodGet || (private && reader != login) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	if len(rest) == 1 {
		count := pr.ChangedFiles
		if count == 0 {
			count = len(pr.Files)
		}
		headRepo := pr.HeadRepo
		if headRepo == "" {
			headRepo = repo
		}
		state := pr.State
		if state == "" {
			state = "open"
		}
		var body any
		if pr.Body != "" {
			body = pr.Body
		}
		writeJSON(w, http.StatusOK, map[string]any{"number": pr.Number, "state": state, "title": pr.Title, "body": body, "draft": false, "changed_files": count,
			"base": map[string]any{"ref": pr.BaseRef, "sha": pr.BaseSHA, "repo": map[string]string{"full_name": repo}},
			"head": map[string]any{"ref": pr.HeadRef, "sha": pr.HeadSHA, "repo": map[string]string{"full_name": headRepo}}})
		return
	}
	if len(rest) == 2 && rest[1] == "files" {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		size := s.perPage(r)
		from := (page - 1) * size
		to := min(from+size, len(pr.Files))
		batch := []File{}
		if from < len(pr.Files) {
			batch = pr.Files[from:to]
		}
		if to < len(pr.Files) {
			w.Header().Set("Link", fmt.Sprintf(`<%s%s?per_page=%d&page=%d>; rel="next"`, s.URL, r.URL.Path, size, page+1))
		}
		writeJSON(w, http.StatusOK, batch)
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
}

func (s *Server) commentJSON(repo string, c *Comment) map[string]any {
	return map[string]any{"id": c.ID, "body": c.Body, "html_url": fmt.Sprintf("https://github.com/%s/pull/0#issuecomment-%d", repo, c.ID), "user": map[string]any{"login": c.Author, "id": 7}}
}

func (s *Server) serveComments(w http.ResponseWriter, r *http.Request, repo string, n int, login string) {
	authorized := login != ""
	s.mu.Lock()
	_, known := s.pulls[key(repo, n)]
	s.mu.Unlock()
	if !known {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.mu.Lock()
		all := s.comments[key(repo, n)]
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		size := s.perPage(r)
		from := (page - 1) * size
		to := min(from+size, len(all))
		out := []map[string]any{}
		for i := from; i < to; i++ {
			out = append(out, s.commentJSON(repo, all[i]))
		}
		s.mu.Unlock()
		if to < len(all) {
			w.Header().Set("Link", fmt.Sprintf(`<%s%s?per_page=%d&page=%d>; rel="next"`, s.URL, r.URL.Path, size, page+1))
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		if !authorized {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Requires authentication"})
			return
		}
		var in struct {
			Body string `json:"body"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Body == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "Validation Failed"})
			return
		}
		s.mu.Lock()
		s.nextID++
		c := &Comment{ID: s.nextID, Body: in.Body, Author: login}
		s.comments[key(repo, n)] = append(s.comments[key(repo, n)], c)
		out := s.commentJSON(repo, c)
		s.mu.Unlock()
		writeJSON(w, http.StatusCreated, out)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
	}
}

func (s *Server) updateComment(w http.ResponseWriter, r *http.Request, repo string, id int64, login string) {
	authorized := login != ""
	if !authorized {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Requires authentication"})
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.Body == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "Validation Failed"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, list := range s.comments {
		if !strings.HasPrefix(k, strings.ToLower(repo)+"#") {
			continue
		}
		for _, c := range list {
			if c.ID == id {
				if c.Author != login {
					writeJSON(w, http.StatusForbidden, map[string]string{"message": "Resource not accessible by integration"})
					return
				}
				c.Body = in.Body
				writeJSON(w, http.StatusOK, s.commentJSON(repo, c))
				return
			}
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
}

func (s *Server) repository(repo string) *Repository {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.repos[strings.ToLower(repo)]
}

func (s *Server) serveRepository(w http.ResponseWriter, repo string) {
	rp := s.repository(repo)
	if rp == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"full_name": repo, "has_issues": !rp.IssuesOff, "private": false})
}

func (s *Server) issueJSON(repo string, i *Issue) map[string]any {
	out := map[string]any{"number": i.Number, "title": i.Title, "body": i.Body,
		"html_url": fmt.Sprintf("https://code.example.test/%s/issues/%d", repo, i.Number), "user": map[string]any{"login": i.Author, "id": 7}}
	if i.PullRequest {
		out["pull_request"] = map[string]any{"url": "x"}
	}
	return out
}

// serveIssues lists a repository's issues newest first (filtered by
// creator, paginated) or creates one.
func (s *Server) serveIssues(w http.ResponseWriter, r *http.Request, repo, login string) {
	rp := s.repository(repo)
	if rp == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	k := strings.ToLower(repo)
	switch r.Method {
	case http.MethodGet:
		creator := r.URL.Query().Get("creator")
		s.mu.Lock()
		var all []*Issue
		for j := len(s.issues[k]) - 1; j >= 0; j-- {
			if i := s.issues[k][j]; creator == "" || strings.EqualFold(i.Author, creator) {
				all = append(all, i)
			}
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		size := s.perPage(r)
		from := (page - 1) * size
		to := min(from+size, len(all))
		out := []map[string]any{}
		for j := from; j < to; j++ {
			out = append(out, s.issueJSON(repo, all[j]))
		}
		s.mu.Unlock()
		if to < len(all) {
			w.Header().Set("Link", fmt.Sprintf(`<%s%s?creator=%s&state=all&per_page=%d&page=%d>; rel="next"`, s.URL, r.URL.Path, creator, size, page+1))
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		if login == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Requires authentication"})
			return
		}
		if rp.IssuesOff {
			writeJSON(w, http.StatusGone, map[string]string{"message": "Issues are disabled for this repo"})
			return
		}
		if rp.ReadOnly[login] {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "Resource not accessible by personal access token"})
			return
		}
		var in struct {
			Title string `json:"title"`
			Body  string `json:"body"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Title == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "Validation Failed"})
			return
		}
		s.mu.Lock()
		i := &Issue{Number: int64(len(s.issues[k]) + 1), Title: in.Title, Body: in.Body, Author: login}
		s.issues[k] = append(s.issues[k], i)
		out := s.issueJSON(repo, i)
		s.mu.Unlock()
		if rp.CreateDelay > 0 {
			time.Sleep(rp.CreateDelay)
		}
		writeJSON(w, http.StatusCreated, out)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
	}
}
