package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/findingissue"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/prcomment"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// The fix request and the GitHub issue of one finding
// (docs/API.md#발견의-수정-요청문과-github-이슈). Both are built on the server
// from the stored report by report.BuildFixRequest, the one builder.

var findingIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,200}$`)

// issueTimeout bounds one issue creation: a few GitHub calls of at most 30
// seconds each and the two store writes.
const issueTimeout = 100 * time.Second

// findingReport reads the run's revision (0 = latest) for a project reader
// and finds the finding in it. It writes the error response and returns
// false when it cannot.
func (s *Server) findingReport(q *request, ctx context.Context, revision int) (postgres.ReportRecord, report.Report, report.Finding, bool) {
	findingID := q.params[1]
	if !findingIDPattern.MatchString(findingID) {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "the finding ID is malformed", false)
		return postgres.ReportRecord{}, report.Report{}, report.Finding{}, false
	}
	rec, err := s.store.GetReport(ctx, q.session.UserID, q.params[0], revision)
	if err != nil {
		s.storeError(q, err)
		return rec, report.Report{}, report.Finding{}, false
	}
	stored, err := report.OpenStored(rec.Body, rec.BodySHA256)
	if err != nil {
		s.log.Error("stored report failed validation", "report_id", rec.ID, "reason", report.OpenStoredReason(err))
		writeError(q.w, q.r, http.StatusInternalServerError, "REPORT_INVALID", "the report failed validation", false)
		return rec, report.Report{}, report.Finding{}, false
	}
	for _, f := range stored.Findings {
		if f.ID == findingID {
			return rec, stored, f, true
		}
	}
	writeError(q.w, q.r, http.StatusNotFound, "FINDING_NOT_FOUND", "this revision has no such finding", false)
	return rec, report.Report{}, report.Finding{}, false
}

// findingLink is the finding's address in the web app: on the service's
// first public origin, or (for the copied text only) on the address this
// request came to.
func (s *Server) findingLink(q *request, project, run, finding string, forIssue bool) string {
	origin := prcomment.ConfiguredOrigin(s.origins)
	if origin == "" {
		if forIssue {
			return ""
		}
		scheme := "http"
		if q.r.TLS != nil {
			scheme = "https"
		}
		origin = scheme + "://" + q.r.Host
	}
	return prcomment.FindingLink(origin, project, run, finding)
}

func revisionQuery(q *request) (int, bool) {
	if !q.r.URL.Query().Has("revision") {
		return 0, true
	}
	return positiveQuery(q, "revision")
}

// GET /runs/{id}/findings/{fid}/fix-request?revision=N is the text to copy.
func (s *Server) getFixRequest(q *request) {
	if !onlyQuery(q, "revision", "current") {
		return
	}
	revision, ok := revisionQuery(q)
	if !ok {
		return
	}
	// current is the project's current judgement as the comparison the
	// screen read shows it (the comparison's rules decide it, not this
	// route); it only adds a line to the reader's own text.
	current := q.r.URL.Query().Get("current")
	if current != "" && !report.ValidDisposition(current) {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "current must be a disposition", false)
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	rec, stored, f, ok := s.findingReport(q, ctx, revision)
	if !ok {
		return
	}
	out, err := report.BuildFixRequest(report.FixRequestInput{Report: stored, FindingID: f.ID, Link: s.findingLink(q, rec.ProjectID, rec.RunID, f.ID, false), Current: current}, report.Korean)
	if err != nil {
		writeError(q.w, q.r, http.StatusInternalServerError, "REPORT_INVALID", "the fix request could not be built", false)
		return
	}
	q.w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(q.w, http.StatusOK, map[string]any{"run_id": rec.RunID, "revision": rec.Revision, "finding_id": f.ID, "format": "markdown", "title": out.Title, "body": out.Body})
}

// issueTarget is where the finding's issue goes: the project's GitHub
// repository and the platform client of its host, or the reason there is
// none.
type issueTarget struct {
	host, repository string
	client           *github.Client
	login            string
	reason           string
	summary          postgres.ProjectSummary
}

func (s *Server) issueTargetOf(ctx context.Context, q *request, project string, f report.Finding) (issueTarget, error) {
	p, err := s.store.GetProjectSummary(ctx, q.session.UserID, project)
	if err != nil {
		return issueTarget{}, err
	}
	t := issueTarget{summary: p}
	host, repo, ok := projectRepository(p.Source)
	switch {
	case !ok:
		t.reason = findingissue.ReasonNotGitHub
		return t, nil
	case !report.ValidFingerprint(f.Fingerprint) || f.FingerprintBasis == nil:
		t.reason = findingissue.ReasonNoFingerprint
		return t, nil
	case f.Problem != nil && f.Problem.Verdict == report.VerdictFixed:
		t.reason = findingissue.ReasonFixed
		return t, nil
	}
	t.host, t.repository = host, repo
	t.client, t.login = s.platformGitHub(ctx, host)
	switch {
	case t.client == nil:
		t.reason = findingissue.ReasonNotGitHub
	case t.client.Token == "":
		t.reason = findingissue.ReasonNoToken
	}
	return t, nil
}

// projectRepository is the host and OWNER/REPO of a project's Git source;
// ok is false for a folder and for an address GitHub does not use.
func projectRepository(source json.RawMessage) (host, repository string, ok bool) {
	src, err := domain.ParseSource(source)
	if err != nil || src.Kind != domain.SourceGit {
		return "", "", false
	}
	host, err = domain.RepositoryHost(src.RepositoryURL)
	repository = domain.RepositoryPath(src.RepositoryURL)
	if err != nil || strings.Count(repository, "/") != 1 {
		return "", "", false
	}
	return host, repository, true
}

type findingIssueView struct {
	Number     int64      `json:"number"`
	URL        string     `json:"url"`
	Host       string     `json:"host"`
	Repository string     `json:"repository"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  *time.Time `json:"created_at"`
	RunID      string     `json:"run_id"`
	Revision   int        `json:"revision"`
	FindingID  string     `json:"finding_id"`
	// IncludeCode says whether the issue was sent with code excerpts and prose.
	IncludeCode bool `json:"include_code"`
}

func issueViewOf(i postgres.FindingIssue) *findingIssueView {
	if i.Number == nil || i.URL == nil {
		return nil
	}
	return &findingIssueView{*i.Number, *i.URL, i.Host, i.Repository, i.ActorUsername, i.CreatedAt, i.RunID, i.Revision, i.FindingID, i.IncludeCode}
}

func includeCodeQuery(q *request) (bool, bool) {
	switch q.r.URL.Query().Get("include_code") {
	case "", "false":
		return false, true
	case "true":
		return true, true
	}
	writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "include_code must be true or false", false)
	return false, false
}

// GET /runs/{id}/findings/{fid}/issue?revision=N&include_code=… is the
// finding's issue (any run of the same finding identity made it), or
// whether one can be made and the issue it would be.
func (s *Server) getFindingIssue(q *request) {
	if !onlyQuery(q, "revision", "include_code") {
		return
	}
	revision, ok := revisionQuery(q)
	if !ok {
		return
	}
	includeCode, ok := includeCodeQuery(q)
	if !ok {
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	rec, stored, f, ok := s.findingReport(q, ctx, revision)
	if !ok {
		return
	}
	t, err := s.issueTargetOf(ctx, q, rec.ProjectID, f)
	if err != nil {
		s.storeError(q, err)
		return
	}
	fp := ""
	if t.reason != findingissue.ReasonNoFingerprint {
		fp = f.Fingerprint
	}
	view, err := s.store.FindingIssueOf(ctx, q.session.UserID, rec.ProjectID, fp)
	if err != nil {
		s.storeError(q, err)
		return
	}
	out := map[string]any{"run_id": rec.RunID, "revision": rec.Revision, "finding_id": f.ID, "issue": nil, "can_create": false, "unavailable_reason": nil, "preview": nil,
		"github_permission": nil}
	var permission github.Capability
	if view.Issue == nil && t.reason == "" && view.CanCreate {
		// What GitHub reports about issue writing, before the button is
		// pressed: only a definite missing permission takes the button away;
		// unknown and not_checked leave it (GitHub decides on the request).
		check, at := s.repositoryPermissions(q.r.Context(), t.host, t.repository, t.client, issueCheckTimeout)
		permission = check.Capability(github.CapWriteIssues)
		out["github_permission"] = map[string]any{"capability": permission.Name, "state": permission.State, "reason": permission.Reason,
			"token_kind": check.TokenKind, "checked_at": at.UTC().Format(time.RFC3339)}
	}
	switch {
	case view.Issue != nil:
		out["issue"] = issueViewOf(*view.Issue)
	case t.reason != "":
		out["unavailable_reason"] = t.reason
	case !view.CanCreate:
		out["unavailable_reason"] = findingissue.ReasonRole
	case permission.State == github.StateMissing:
		out["unavailable_reason"] = issueReasonOfPermission(permission.Reason)
	default:
		out["can_create"] = true
		link := ""
		if !t.summary.Analysis.OmitCommentReportLink {
			link = s.findingLink(q, rec.ProjectID, rec.RunID, f.ID, true)
		}
		// The marker's ID is chosen when the issue is made; the preview
		// shows its place.
		body, err := findingissue.Body(stored, f.ID, link, includeCode, findingissue.Marker("…"))
		if err == nil {
			out["preview"] = map[string]any{"title": body.Title, "body": body.Body, "include_code": includeCode, "repository": t.repository, "host": t.host}
		}
	}
	q.w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(q.w, http.StatusOK, out)
}

// POST /runs/{id}/findings/{fid}/issue {revision, include_code} creates
// the finding's issue with the platform GitHub account, once per project
// and finding identity (Idempotency-Key required).
func (s *Server) createFindingIssue(q *request) {
	key := q.r.Header.Get("Idempotency-Key")
	if !validIdempotencyKey(key) {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "Idempotency-Key header must be 1..200 visible ASCII characters", false)
		return
	}
	body, ok := q.readBody()
	if !ok {
		return
	}
	var in struct {
		Revision    int   `json:"revision"`
		IncludeCode *bool `json:"include_code"`
	}
	if domain.DecodeStrict(body, &in) != nil || in.Revision < 1 || in.IncludeCode == nil {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "body must be {revision, include_code}", false)
		return
	}
	// The creation goes on when the browser goes away: an issue GitHub made
	// is recorded either way.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(q.r.Context()), issueTimeout)
	defer cancel()
	rec, stored, f, ok := s.findingReport(q, ctx, in.Revision)
	if !ok {
		return
	}
	t, err := s.issueTargetOf(ctx, q, rec.ProjectID, f)
	if err != nil {
		s.storeError(q, err)
		return
	}
	if t.summary.Role == string(domain.RoleViewer) {
		s.storeError(q, domain.ErrForbidden)
		return
	}
	if t.reason != "" {
		writeErrorDetails(q.w, q.r, http.StatusUnprocessableEntity, "ISSUE_UNAVAILABLE", "this finding's issue cannot be created", false, map[string]any{"reason": t.reason})
		return
	}
	link := ""
	if !t.summary.Analysis.OmitCommentReportLink {
		link = s.findingLink(q, rec.ProjectID, rec.RunID, f.ID, true)
	}
	out, err := findingissue.Create(ctx, s.store, findingissue.Request{Actor: q.session.UserID, Project: rec.ProjectID, Report: stored, Link: link,
		Client: t.client, Login: t.login,
		Claim: postgres.IssueClaimRequest{Fingerprint: f.Fingerprint, RunID: rec.RunID, Revision: rec.Revision, FindingID: f.ID,
			Host: t.host, Repository: t.repository, IncludeCode: *in.IncludeCode, Key: key}})
	var refusal *findingissue.Refusal
	switch {
	case errors.As(err, &refusal):
		s.log.Info("finding issue not created", "run_id", rec.RunID, "reason", refusal.Reason)
		details := map[string]any{"reason": refusal.Reason}
		switch refusal.Reason {
		case findingissue.ReasonRateLimited:
			if refusal.RetryAfter > 0 {
				q.w.Header().Set("Retry-After", strconv.Itoa(int(refusal.RetryAfter.Seconds()+0.5)))
			}
			writeErrorDetails(q.w, q.r, http.StatusServiceUnavailable, "GITHUB_RATE_LIMITED", "the GitHub API rate limit is exhausted; try again later", true, details)
		case findingissue.ReasonUnavailable:
			writeErrorDetails(q.w, q.r, http.StatusBadGateway, "GITHUB_UNAVAILABLE", "GitHub could not be reached or answered unexpectedly; a retry does not create a second issue", true, details)
		default:
			writeErrorDetails(q.w, q.r, http.StatusUnprocessableEntity, "ISSUE_UNAVAILABLE", "GitHub did not create the issue", false, details)
		}
		return
	case errors.Is(err, postgres.ErrIssueInProgress):
		writeError(q.w, q.r, http.StatusConflict, "ISSUE_IN_PROGRESS", "this finding's issue is being created; try again shortly", true)
		return
	case err != nil:
		s.storeError(q, err)
		return
	}
	s.log.Info("finding issue", "run_id", rec.RunID, "created", out.Created, "adopted", out.Adopted, "existing", out.Existing)
	status := http.StatusOK
	if out.Created || out.Adopted {
		status = http.StatusCreated
	}
	writeJSON(q.w, status, map[string]any{"issue": issueViewOf(out.Issue), "created": out.Created, "adopted": out.Adopted, "existing": out.Existing})
}
