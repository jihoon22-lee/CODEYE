package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

const (
	apiPrefix      = "/api/v1"
	sessionCookie  = "codeye_session"
	csrfHeader     = "X-CODEYE-CSRF"
	maxBodyBytes   = 64 << 10
	storeTimeout   = 15 * time.Second
	readyTimeout   = 3 * time.Second
	tokenBytes     = 32
	maxIdempotency = 200
)

// secureSessionCookie is the session cookie name when the server speaks TLS:
// the __Host- prefix makes browsers accept it only with Secure, Path=/ and
// no Domain.
const secureSessionCookie = "__Host-codeye_session"

type request struct {
	w       http.ResponseWriter
	r       *http.Request
	params  []string
	session postgres.Session
	cookie  string
	node    postgres.NodeIdentity
	// route is the matched route name; epoch is the lease epoch a node
	// claimed (for the stale-write audit).
	route string
	epoch int64
}

// auditNodeProtocol marks node-protocol writes that are not audit events:
// their effects are run, attempt and task events in the run history.
const auditNodeProtocol = "node_protocol"

type route struct {
	method string
	// parts: "{id}" segments must be canonical UUIDs, "{finding}" segments
	// report finding IDs (findingIDPattern).
	parts []string
	name  string
	auth  bool
	body  bool
	// admin requires an enabled administrator (403 FORBIDDEN otherwise).
	admin bool
	// pending lets a session whose user must change the password through
	// (session read, logout, password change); every other route answers 403
	// PASSWORD_CHANGE_REQUIRED.
	pending bool
	// audit lists the audit actions a successful request records (one of
	// them), or auditNodeProtocol. Every state-changing route declares it;
	// the isolation test checks the row exists for the request.
	audit []string
	// node marks node-protocol routes: nodePublic (enroll) or nodeAuth
	// (Bearer node secret). They never read cookies and reject Origin.
	node nodeAuthKind
	// webhook is authenticated with a project-specific GitHub signature.
	webhook bool
	handle  func(*Server, *request)
}

func (rt route) admins() route                  { rt.admin = true; return rt }
func (rt route) allowPending() route            { rt.pending = true; return rt }
func (rt route) audits(actions ...string) route { rt.audit = actions; return rt }
func (rt route) githubWebhook() route           { rt.webhook = true; return rt }

func (s *Server) apiRoutes() []route {
	r := func(method, path, name string, auth, body bool, h func(*Server, *request)) route {
		return route{method: method, parts: strings.Split(strings.TrimPrefix(path, "/"), "/"), name: name, auth: auth, body: body, handle: h}
	}
	return append([]route{
		r("GET", "health", "health", false, false, (*Server).health),
		r("GET", "ready", "ready", false, false, (*Server).ready),
		r("POST", "github/webhooks/{id}", "github.webhook", false, false, (*Server).githubWebhook).githubWebhook().audits(postgres.AuditRunRequested),
		r("POST", "account/register", "account.register", false, true, (*Server).registerAccount).audits(postgres.AuditUserCreated),
		r("POST", "session", "session.create", false, true, (*Server).createSession).audits(postgres.AuditLoginSucceeded),
		r("GET", "session", "session.get", true, false, (*Server).getSession).allowPending(),
		r("DELETE", "session", "session.delete", true, false, (*Server).deleteSession).allowPending().audits(postgres.AuditLogout),
		r("POST", "session/password", "session.password", true, true, (*Server).changePassword).allowPending().audits(postgres.AuditPasswordChanged),
		r("POST", "session/email", "session.email", true, true, (*Server).setLoginEmail).audits(postgres.AuditLoginEmailSet),
		r("GET", "account/git-credentials", "account.git_credentials.list", true, false, (*Server).listGitCredentials),
		r("PUT", "account/git-credentials", "account.git_credentials.put", true, true, (*Server).saveGitCredential).audits(postgres.AuditGitCredentialSaved),
		r("POST", "account/git-credentials/check", "account.git_credentials.check", true, true, (*Server).checkGitCredential).audits(postgres.AuditGitCredentialChecked),
		r("POST", "account/git-credentials/remove", "account.git_credentials.remove", true, true, (*Server).removeGitCredential).audits(postgres.AuditGitCredentialRemoved),
		r("GET", "source-roots", "source_roots.list", true, false, (*Server).listSourceRoots),
		r("GET", "providers", "providers.list", true, false, (*Server).listProviders),
		r("GET", "projects", "projects.list", true, false, (*Server).listProjects),
		r("POST", "projects", "projects.create", true, true, (*Server).createProject).audits(postgres.AuditProjectRegistered),
		r("GET", "projects/{id}", "projects.get", true, false, (*Server).getProject),
		r("PATCH", "projects/{id}", "projects.update", true, true, (*Server).renameProject).audits(postgres.AuditProjectRenamed),
		r("DELETE", "projects/{id}", "projects.delete", true, false, (*Server).deleteProject).audits(postgres.AuditProjectDeletionRequested),
		r("GET", "project-deletions", "project_deletions.list", true, false, (*Server).listProjectDeletions),
		r("GET", "project-deletions/{id}", "project_deletions.get", true, false, (*Server).getProjectDeletion),
		r("POST", "project-deletions/{id}/retry", "project_deletions.retry", true, false, (*Server).retryProjectDeletion).audits(postgres.AuditProjectDeletionRetried),
		r("PUT", "projects/{id}/archived", "projects.archive", true, true, (*Server).archiveProject).audits(postgres.AuditProjectArchived, postgres.AuditProjectUnarchived),
		r("PUT", "projects/{id}/analysis", "projects.analysis.put", true, true, (*Server).putProjectAnalysis).audits(postgres.AuditProjectRevised),
		r("PATCH", "projects/{id}/analysis", "projects.analysis.update", true, true, (*Server).patchProjectAnalysis).audits(postgres.AuditProjectRevised),
		r("GET", "projects/{id}/checklist", "projects.checklist", true, false, (*Server).getChecklist),
		r("PUT", "projects/{id}/checklist", "projects.checklist.put", true, true, (*Server).putChecklist).audits(postgres.AuditProjectChecklistSaved),
		r("GET", "projects/{id}/members", "members.list", true, false, (*Server).listMembers),
		r("POST", "projects/{id}/members", "members.add", true, true, (*Server).addMember).audits(postgres.AuditMemberSet),
		r("PUT", "projects/{id}/members/{id}", "members.put", true, true, (*Server).putMember).audits(postgres.AuditMemberSet),
		r("DELETE", "projects/{id}/members/{id}", "members.delete", true, false, (*Server).deleteMember).audits(postgres.AuditMemberRemoved),
		r("GET", "projects/{id}/audit", "projects.audit", true, false, (*Server).projectAudit),
		r("GET", "projects/{id}/github-permissions", "projects.github_permissions", true, false, (*Server).projectGitHubPermissions),
		r("GET", "projects/{id}/runs", "runs.list", true, false, (*Server).listProjectRuns),
		r("GET", "projects/{id}/trend", "projects.trend", true, false, (*Server).getProjectTrend),
		r("POST", "projects/{id}/runs", "runs.create", true, true, (*Server).createRun).audits(postgres.AuditRunRequested),
		r("GET", "projects/{id}/schedules", "schedules.list", true, false, (*Server).listSchedules),
		r("POST", "projects/{id}/schedules", "schedules.create", true, true, (*Server).createSchedule).audits(postgres.AuditScheduleCreated),
		r("PATCH", "projects/{id}/schedules/{id}", "schedules.update", true, true, (*Server).updateSchedule).audits(postgres.AuditScheduleUpdated),
		r("DELETE", "projects/{id}/schedules/{id}", "schedules.delete", true, false, (*Server).deleteSchedule).audits(postgres.AuditScheduleDeleted),
		r("GET", "runs/{id}", "runs.get", true, false, (*Server).getRun),
		r("GET", "runs/{id}/events", "runs.events", true, false, (*Server).streamRunEvents),
		r("POST", "runs/{id}/cancel", "runs.cancel", true, false, (*Server).cancelRun).audits(postgres.AuditRunCancelRequested),
		r("POST", "runs/{id}/retry", "runs.retry", true, false, (*Server).retryRun).audits(postgres.AuditRunRequested),
		r("POST", "runs/{id}/recover", "runs.recover", true, true, (*Server).recoverRun).audits(postgres.AuditRecoveryConfirmed),
		r("GET", "setup", "setup.get", true, false, (*Server).getSetup),
		r("GET", "runs/{id}/report", "runs.report", true, false, (*Server).getReport).audits(postgres.AuditReportExported),
		r("GET", "runs/{id}/reports", "runs.reports", true, false, (*Server).listReports),
		r("GET", "runs/{id}/analysis-files/{id}", "runs.analysis_file", true, false, (*Server).getAnalysisFile),
		r("GET", "runs/{id}/comparison", "runs.comparison", true, false, (*Server).getComparison),
		r("GET", "runs/{id}/pull-request-comment", "runs.pull_request_comment", true, false, (*Server).previewPullRequestComment),
		r("GET", "runs/{id}/findings/{finding}/fix-request", "runs.finding_fix_request", true, false, (*Server).getFixRequest),
		r("GET", "runs/{id}/findings/{finding}/issue", "runs.finding_issue", true, false, (*Server).getFindingIssue),
		r("POST", "runs/{id}/findings/{finding}/issue", "runs.finding_issue.create", true, true, (*Server).createFindingIssue).audits(postgres.AuditFindingIssueCreated),
		r("GET", "projects/{id}/finding-reviews", "finding_reviews.list", true, false, (*Server).listFindingReviews),
		r("POST", "projects/{id}/finding-reviews", "finding_reviews.create", true, true, (*Server).setFindingReview).audits(postgres.AuditFindingReviewRecorded),
		r("GET", "admin/users", "admin.users.list", true, false, (*Server).adminListUsers).admins(),
		r("POST", "admin/users", "admin.users.create", true, true, (*Server).adminCreateUser).admins().audits(postgres.AuditUserCreated),
		r("POST", "admin/users/{id}/disable", "admin.users.disable", true, false, (*Server).adminDisableUser).admins().audits(postgres.AuditUserDisabled),
		r("POST", "admin/users/{id}/enable", "admin.users.enable", true, true, (*Server).adminEnableUser).admins().audits(postgres.AuditUserEnabled, postgres.AuditPasswordReset),
		r("PUT", "admin/users/{id}/admin", "admin.users.set_admin", true, true, (*Server).adminSetAdmin).admins().audits(postgres.AuditAdminGranted, postgres.AuditAdminRevoked),
		r("POST", "admin/users/{id}/password-reset", "admin.users.reset_password", true, false, (*Server).adminResetPassword).admins().audits(postgres.AuditPasswordReset),
		r("POST", "admin/users/{id}/git-credentials/remove", "admin.users.git_credentials.remove", true, true, (*Server).adminRemoveGitCredential).admins().audits(postgres.AuditGitCredentialRemoved),
		r("GET", "admin/source-roots", "admin.source_roots.list", true, false, (*Server).adminListSourceRoots).admins(),
		r("POST", "admin/source-roots", "admin.source_roots.create", true, true, (*Server).adminAddSourceRoot).admins().audits(postgres.AuditSourceRootAdded),
		r("PUT", "admin/source-roots/{id}/everyone", "admin.source_roots.everyone", true, true, (*Server).adminSetSourceRootEveryone).admins().audits(postgres.AuditSourceRootEveryone),
		r("PUT", "admin/source-roots/{id}/grants/{id}", "admin.source_roots.grant", true, false, (*Server).adminGrantSourceRoot).admins().audits(postgres.AuditSourceRootGranted),
		r("DELETE", "admin/source-roots/{id}/grants/{id}", "admin.source_roots.revoke", true, false, (*Server).adminRevokeSourceRoot).admins().audits(postgres.AuditSourceRootRevoked),
		r("GET", "admin/providers", "admin.providers.list", true, false, (*Server).adminListProviders).admins(),
		r("POST", "admin/providers", "admin.providers.create", true, true, (*Server).adminAddProvider).admins().audits(postgres.AuditProviderAdded),
		r("GET", "admin/github-credentials", "admin.github_credentials.list", true, false, (*Server).adminGitHubCredentials).admins(),
		r("GET", "admin/github-credentials/permissions", "admin.github_credentials.permissions", true, false, (*Server).adminGitHubPermissions).admins(),
		r("POST", "admin/github-credentials/check", "admin.github_credentials.check", true, true, (*Server).adminCheckGitHubCredential).admins().audits(postgres.AuditGitHubChecked),
		r("PUT", "admin/github-credentials/token", "admin.github_credentials.token.put", true, true, (*Server).adminSaveGitHubToken).admins().audits(postgres.AuditGitHubTokenSet),
		r("POST", "admin/github-credentials/token/remove", "admin.github_credentials.token.remove", true, true, (*Server).adminRemoveGitHubToken).admins().audits(postgres.AuditGitHubTokenRemoved),
		r("GET", "admin/runtime-paths", "admin.runtime_paths.get", true, false, (*Server).adminRuntimePaths).admins(),
		r("PATCH", "admin/runtime-paths", "admin.runtime_paths.update", true, true, (*Server).adminRuntimePaths).admins().audits(postgres.AuditServiceSettingsSet),
		r("GET", "admin/opencode", "admin.opencode.get", true, false, (*Server).adminGetOpenCode).admins(),
		r("PUT", "admin/opencode", "admin.opencode.put", true, true, (*Server).adminPutOpenCode).admins().audits(postgres.AuditServiceSettingsSet),
		r("GET", "admin/opencode/detected", "admin.opencode.detected", true, false, (*Server).adminDetectOpenCode).admins(),
		r("POST", "admin/opencode/probe", "admin.opencode.probe", true, false, (*Server).adminProbeOpenCode).admins().audits(postgres.AuditServiceSettingsSet),
		r("GET", "admin/settings", "admin.settings.get", true, false, (*Server).adminGetSettings).admins(),
		r("PUT", "admin/settings", "admin.settings.put", true, true, (*Server).adminPutSettings).admins().audits(postgres.AuditServiceSettingsSet),
		r("GET", "audit", "audit.list", true, false, (*Server).listAudit).admins(),
		r("GET", "admin/retention", "admin.retention.get", true, false, (*Server).adminRetention).admins(),
	}, s.nodeRoutes()...)
}

func (rt route) match(segs []string) ([]string, bool) {
	if len(segs) != len(rt.parts) {
		return nil, false
	}
	var params []string
	for i, p := range rt.parts {
		if p == "{id}" || p == "{finding}" {
			params = append(params, segs[i])
			continue
		}
		if p != segs[i] {
			return nil, false
		}
	}
	return params, true
}

// validParams checks each path parameter by its kind: a UUID for "{id}", a
// report finding ID for "{finding}".
func (rt route) validParams(params []string) bool {
	i := 0
	for _, p := range rt.parts {
		switch p {
		case "{id}":
			if !domain.ValidID(params[i]) {
				return false
			}
		case "{finding}":
			if !findingIDPattern.MatchString(params[i]) {
				return false
			}
		default:
			continue
		}
		i++
	}
	return true
}

func unsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// serveAPI routes an /api request and returns the route name for logging.
func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request) string {
	if !strings.HasPrefix(r.URL.Path, apiPrefix+"/") {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "not found", false)
		return "not_found"
	}
	segs := strings.Split(strings.TrimPrefix(r.URL.Path, apiPrefix+"/"), "/")
	var allowed []string
	for _, rt := range s.routes {
		params, ok := rt.match(segs)
		if !ok {
			continue
		}
		if rt.method != r.Method {
			allowed = append(allowed, rt.method)
			continue
		}
		if !rt.validParams(params) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "not found", false)
			return rt.name
		}
		r = r.WithContext(s.inst.gitSourceContext(r.Context()))
		s.dispatch(rt, &request{w: w, r: r, params: params, route: rt.name})
		return rt.name
	}
	if len(allowed) > 0 {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		writeError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", false)
		return "method_not_allowed"
	}
	writeError(w, r, http.StatusNotFound, "NOT_FOUND", "not found", false)
	return "not_found"
}

// dispatch applies, in order: the node-route split, the Origin check for
// every state-changing user request (including POST /session), the session
// cookie, CSRF, the administrator and pending-password gates, and the body
// media type. Nothing reaches a handler around these checks.
func (s *Server) dispatch(rt route, q *request) {
	w, r := q.w, q.r
	if rt.node != nodeNone {
		s.dispatchNode(rt, q)
		return
	}
	if rt.webhook {
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
			writeError(w, r, http.StatusForbidden, "ORIGIN_REJECTED", "webhooks require server delivery", false)
			return
		}
		rt.handle(s, q)
		return
	}
	if unsafeMethod(r.Method) {
		// Cross-site and DNS-rebinding defence: the browser-sent Origin must be
		// exactly this server's origin (Host was already allowlisted).
		if origin := r.Header.Get("Origin"); origin == "" || origin != s.requestOrigin(r) {
			writeError(w, r, http.StatusForbidden, "ORIGIN_REJECTED", "origin is not allowed", false)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
			writeError(w, r, http.StatusForbidden, "ORIGIN_REJECTED", "cross-site request is not allowed", false)
			return
		}
	}
	if rt.auth {
		c, err := r.Cookie(s.faceOf(r).cookieName)
		if err != nil || !validToken(c.Value) {
			writeError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required", false)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), storeTimeout)
		sess, err := s.store.SessionByTokenHash(ctx, domain.Digest([]byte(c.Value)))
		cancel()
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				writeError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required", false)
			} else {
				s.storeError(q, err)
			}
			return
		}
		q.session, q.cookie = sess, c.Value
		// Audit rows of a session that began from an administrator's login
		// link name that administrator.
		q.r = q.r.WithContext(postgres.WithSession(q.r.Context(), sess))
		if unsafeMethod(r.Method) {
			got := r.Header.Get(csrfHeader)
			if subtle.ConstantTimeCompare([]byte(got), []byte(csrfToken(c.Value))) != 1 {
				writeError(w, r, http.StatusForbidden, "CSRF_REJECTED", "missing or invalid CSRF token", false)
				return
			}
		}
		if sess.MustChangePassword && !rt.pending {
			writeError(w, r, http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED", "the password must be changed first", false)
			return
		}
		if rt.admin && !sess.IsAdmin {
			// The store re-checks the role in the same transaction as the work.
			writeError(w, r, http.StatusForbidden, "FORBIDDEN", "administrator role required", false)
			return
		}
	}
	if rt.body {
		mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "application/json" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
			writeError(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
			return
		}
	}
	rt.handle(s, q)
}

// readBody reads at most maxBodyBytes. It writes the error response itself.
func (q *request) readBody() ([]byte, bool) { return q.readBodyUpTo(maxBodyBytes) }

func (q *request) readBodyUpTo(limit int64) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(q.w, q.r.Body, limit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(q.w, q.r, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body is too large", false)
		} else {
			writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "cannot read request body", false)
		}
		return nil, false
	}
	return body, true
}

func (q *request) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(q.r.Context(), storeTimeout)
}

// storeError maps storage error classes to the public envelope without detail.
func (s *Server) storeError(q *request, err error) {
	var throttled *postgres.ThrottledError
	switch {
	case errors.As(err, &throttled):
		secs := throttled.RetryAfterSeconds()
		q.w.Header().Set("Retry-After", itoa(secs))
		writeErrorDetails(q.w, q.r, http.StatusTooManyRequests, "RATE_LIMITED", "too many failed attempts; retry later", true, map[string]any{"retry_after_seconds": secs})
	case errors.Is(err, domain.ErrNotFound):
		writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "not found", false)
	case errors.Is(err, domain.ErrForbidden):
		writeError(q.w, q.r, http.StatusForbidden, "FORBIDDEN", "insufficient role", false)
	case errors.Is(err, domain.ErrStaleAttempt):
		writeError(q.w, q.r, http.StatusConflict, "STALE_ATTEMPT", "the attempt lease is not held by this worker and epoch", false)
	case errors.Is(err, postgres.ErrProjectArchived):
		writeError(q.w, q.r, http.StatusConflict, "PROJECT_ARCHIVED", "the project is archived and takes no new run or schedule; unarchive it first", false)
	case errors.Is(err, postgres.ErrProjectBusy):
		writeError(q.w, q.r, http.StatusConflict, "PROJECT_HAS_ACTIVE_RUNS", "the project has a run that awaits a recovery confirmation; confirm it on the run page first", false)
	case errors.Is(err, domain.ErrConflict):
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "the request conflicts with the current state", false)
	case errors.Is(err, domain.ErrUnsupported):
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "SOURCE_UNSUPPORTED", "this source form is not supported", false)
	case errors.Is(err, domain.ErrProfileReplaced):
		writeError(q.w, q.r, http.StatusBadRequest, "PROFILE_REPLACED", "every analysis now goes through the same stages; the profiles "+strings.Join(domain.ReplacedProfiles, ", ")+" are gone; send \""+domain.ProfileStages+"\" or leave profile out", false)
	case errors.Is(err, domain.ErrInvalid):
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "the request failed validation", false)
	default:
		writeError(q.w, q.r, http.StatusServiceUnavailable, "UNAVAILABLE", "service temporarily unavailable", true)
	}
}
