package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/prcomment"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// platformGitHub resolves an approved host to the installation’s GitHub client.
func (s *Server) platformGitHub(ctx context.Context, host string) (*github.Client, string) {
	provider, err := s.store.ProviderForHost(ctx, host)
	if err != nil {
		return nil, ""
	}
	return s.inst.platform().Client(provider.Host, provider.APIURL)
}

// Why a project's personal-token reading cannot go ahead (A128). None of
// them falls back to the platform token.
var (
	errPersonalTokenUnavailable   = errors.New(nodeproto.ReasonGitPersonalTokenUnavailable)
	errPersonalTokenOwnerDisabled = errors.New(nodeproto.ReasonGitPersonalTokenOwnerDisabled)
)

// sourceClient reads a project's registered repository through the GitHub
// API: with the project owner's personal token when the owner keeps one for
// the host (personal, owner), else with the platform's. Only read-only
// calls that register and analyse the source use it (pull-request lookup
// and pinning); comments, issues and the mention account stay with the
// platform client.
type sourceClient struct {
	client   *github.Client
	personal bool
	owner    string
}

// sourceGitHub resolves the client for project's repository on host, read
// for actor (who must be able to read the project).
func (s *Server) sourceGitHub(ctx context.Context, actor, project, host string) (sourceClient, error) {
	owner, err := s.store.ProjectSourceCredential(ctx, actor, project, host)
	if err != nil {
		return sourceClient{}, err
	}
	if !owner.Personal {
		client, _ := s.platformGitHub(ctx, host)
		return sourceClient{client: client}, nil
	}
	if owner.Disabled {
		return sourceClient{personal: true, owner: owner.OwnerID}, errPersonalTokenOwnerDisabled
	}
	provider, err := s.store.ProviderForHost(ctx, host)
	if err != nil {
		return sourceClient{personal: true, owner: owner.OwnerID}, github.ErrNotGitHubProject
	}
	client, _, err := s.inst.platform().PersonalClient(owner.OwnerID, provider.Host, provider.APIURL)
	if errors.Is(err, github.ErrPersonalTokenUnavailable) {
		err = errPersonalTokenUnavailable
	}
	return sourceClient{client: client, personal: true, owner: owner.OwnerID}, err
}

// personalTokenRefused records that the host refused the owner's personal
// token (its state becomes rejected).
func (s *Server) personalTokenRefused(ctx context.Context, sc sourceClient, host string) {
	if !sc.personal {
		return
	}
	if err := s.store.MarkGitCredentialRejected(ctx, sc.owner, host, "token_refused"); err != nil {
		s.log.Warn("personal token state not recorded", "error_class", errorClass(err))
	}
}

// pinPullRequest checks the project role before contacting the approved host.
func (s *Server) pinPullRequest(q *request, project string, ref domain.PullRequestRef) (domain.PullRequest, bool) {
	ctx, cancel := q.ctx()
	defer cancel()
	p, err := s.store.GetProjectSummary(ctx, q.session.UserID, project)
	if err != nil {
		s.storeError(q, err)
		return domain.PullRequest{}, false
	}
	if p.Role == string(domain.RoleViewer) {
		s.storeError(q, domain.ErrForbidden)
		return domain.PullRequest{}, false
	}
	src, _ := domain.ParseSource(p.Source)
	host, _ := domain.RepositoryHost(src.RepositoryURL)
	var sc sourceClient
	if src.Kind == domain.SourceGit && domain.ValidateHost(host) == nil {
		if sc, err = s.sourceGitHub(ctx, q.session.UserID, project, host); err != nil && !errors.Is(err, github.ErrNotGitHubProject) {
			s.personalTokenError(q, err)
			return domain.PullRequest{}, false
		}
	}
	pin, err := github.PinForProject(ctx, sc.client, p.Source, ref, p.Analysis.CommentOnPullRequest, time.Now())
	if err == nil {
		return pin, true
	}
	if sc.personal {
		switch github.KindOf(err) {
		case github.KindUnauthorized:
			s.personalTokenRefused(ctx, sc, host)
			writeError(q.w, q.r, http.StatusUnprocessableEntity, "GIT_PERSONAL_TOKEN_REJECTED", "GitHub refused the project owner's personal token; the platform token is not used in its place", false)
			return domain.PullRequest{}, false
		case github.KindNotFound:
			writeError(q.w, q.r, http.StatusUnprocessableEntity, "PULL_REQUEST_NOT_FOUND", "GitHub shows no such pull request to the account of the project owner's personal token", false)
			return domain.PullRequest{}, false
		case github.KindForbidden:
			writeError(q.w, q.r, http.StatusUnprocessableEntity, "GITHUB_FORBIDDEN", "the account of the project owner's personal token may not read this pull request", false)
			return domain.PullRequest{}, false
		}
	}
	switch kind := github.KindOf(err); {
	case errors.Is(err, github.ErrNotGitHubProject):
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "PULL_REQUEST_UNSUPPORTED", "pull requests require a GitHub API on an approved host", false)
	case kind == github.KindNotFound:
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "PULL_REQUEST_NOT_FOUND", "GitHub shows no such pull request to the platform account. Grant that account access to private repositories.", false)
	case kind == github.KindUnauthorized:
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "GITHUB_TOKEN_REFUSED", "GitHub refused the platform credential", false)
	case kind == github.KindForbidden:
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "GITHUB_FORBIDDEN", "the platform GitHub account may not read this pull request", false)
	case kind == github.KindRateLimited:
		writeError(q.w, q.r, http.StatusServiceUnavailable, "GITHUB_RATE_LIMITED", "the GitHub API rate limit is exhausted; try again later", true)
	default:
		writeError(q.w, q.r, http.StatusBadGateway, "GITHUB_UNAVAILABLE", "the GitHub API could not be reached or answered unexpectedly", true)
	}
	return domain.PullRequest{}, false
}

// postComments works through the due pull-request comments once. A failure
// is logged and left for the next pass; it never touches
// the run or its report.
func (s *Server) postComments(ctx context.Context) {
	if s.commenter == nil {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if _, err := s.commenter.Run(cctx); err != nil && ctx.Err() == nil {
		s.log.Warn("pull request comments failed", "error_class", errorClass(err))
	}
}

// pullRequestView is the pull_request block of GET /runs/{id}: the pinned
// pull request and the state of its comment.
type pullRequestView struct {
	Number         int                     `json:"number"`
	URL            string                  `json:"url"`
	Repository     string                  `json:"repository"`
	Title          string                  `json:"title"`
	BaseRef        string                  `json:"base_ref"`
	BaseSHA        string                  `json:"base_sha"`
	HeadRef        string                  `json:"head_ref"`
	HeadSHA        string                  `json:"head_sha"`
	HeadRepository string                  `json:"head_repository"`
	ChangedFiles   int                     `json:"changed_files"`
	ResolvedAt     time.Time               `json:"resolved_at"`
	Comment        pullRequestCommentState `json:"comment"`
}

// pullRequestCommentState: requested is the run's choice; state is
// not_requested, waiting_for_report, or the comment row's state (pending,
// posted, superseded, failed).
type pullRequestCommentState struct {
	Requested     bool       `json:"requested"`
	State         string     `json:"state"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt *time.Time `json:"next_attempt_at"`
	Reason        *string    `json:"reason"`
	URL           *string    `json:"url"`
	UpdatedAt     *time.Time `json:"updated_at"`
	// Inline is what the run's line comments came to; nil before a posting
	// attempt reached them (docs/GITHUB.md#변경-줄-댓글).
	Inline *inlineCommentState `json:"inline"`
}

// inlineCommentState: state is off, nothing, posted, partial, skipped,
// failed or pending; the counts are findings (action items).
type inlineCommentState struct {
	State     string  `json:"state"`
	Limit     int     `json:"limit"`
	Posted    int     `json:"posted"`
	Already   int     `json:"already_posted"`
	Outside   int     `json:"outside_changes"`
	OverLimit int     `json:"over_limit"`
	NotPosted int     `json:"not_posted"`
	Reason    *string `json:"reason"`
	ReviewURL *string `json:"review_url"`
}

func pullRequestViewOf(p *postgres.RunPullRequest) *pullRequestView {
	if p == nil {
		return nil
	}
	pin := p.Pin
	v := &pullRequestView{Number: pin.Number, URL: pin.URL, Repository: pin.Host + "/" + pin.Repository, Title: pin.Title, BaseRef: pin.BaseRef, BaseSHA: pin.BaseSHA,
		HeadRef: pin.HeadRef, HeadSHA: pin.HeadSHA, HeadRepository: pin.HeadRepository, ChangedFiles: pin.ChangedFiles, ResolvedAt: pin.ResolvedAt.UTC(),
		Comment: pullRequestCommentState{Requested: pin.Comment, State: "not_requested"}}
	if pin.Comment {
		v.Comment.State = "waiting_for_report"
	}
	if c := p.Comment; c != nil {
		updated := c.UpdatedAt
		v.Comment.State, v.Comment.Attempts, v.Comment.Reason, v.Comment.URL, v.Comment.UpdatedAt = c.State, c.Attempts, c.Reason, c.CommentURL, &updated
		if c.State == postgres.CommentPending {
			next := c.NextAttemptAt
			v.Comment.NextAttemptAt = &next
		}
		if in := c.Inline; in != nil {
			st := &inlineCommentState{State: in.State, Limit: in.Limit, Posted: in.Posted, Already: in.Already, Outside: in.Outside, OverLimit: in.OverLimit, NotPosted: in.NotPosted}
			if in.Reason != "" {
				r := in.Reason
				st.Reason = &r
			}
			if in.ReviewURL != "" {
				u := in.ReviewURL
				st.ReviewURL = &u
			}
			v.Comment.Inline = st
		}
	}
	return v
}

// previewPullRequestComment (GET /runs/{id}/pull-request-comment) renders
// the comment the run posts, or would post, without posting anything: the
// body, the analyzed and current head, and the comment state.
func (s *Server) previewPullRequestComment(q *request) {
	revision := 0
	if raw := q.r.URL.Query().Get("revision"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "revision must be a positive integer", false)
			return
		}
		revision = n
	}
	ctx, cancel := q.ctx()
	defer cancel()
	src, err := s.store.PullRequestCommentPreview(ctx, q.session.UserID, q.params[0], revision)
	if errors.Is(err, domain.ErrUnsupported) {
		writeError(q.w, q.r, http.StatusNotFound, "NOT_A_PULL_REQUEST_RUN", "this run does not analyze a pull request", false)
		return
	}
	if err != nil {
		s.storeError(q, err)
		return
	}
	if revision > 0 && src.ReportBody == nil {
		writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "no such report revision", false)
		return
	}
	client, _ := s.platformGitHub(ctx, src.Pin.Host)
	body, current, err := prcomment.Preview(ctx, client, src, prcomment.ConfiguredOrigin(s.origins))
	if err != nil {
		s.storeError(q, err)
		return
	}
	var rev *int
	if src.ReportBody != nil {
		rev = &src.ReportRevision
	}
	var currentHead *string
	if current != "" {
		currentHead = &current
	}
	writeJSON(q.w, http.StatusOK, map[string]any{
		"run_id": src.RunID, "report_revision": rev, "format": "markdown", "body": body,
		"head_sha": src.Pin.HeadSHA, "current_head_sha": currentHead, "head_moved": current != "" && current != src.Pin.HeadSHA,
		"comment": pullRequestViewOf(&postgres.RunPullRequest{Pin: src.Pin, Comment: src.Comment}).Comment,
	})
}

// personalTokenError answers a project whose owner's personal token cannot
// be used now (A128).
func (s *Server) personalTokenError(q *request, err error) {
	switch {
	case errors.Is(err, errPersonalTokenOwnerDisabled):
		writeError(q.w, q.r, http.StatusConflict, "GIT_PERSONAL_TOKEN_OWNER_DISABLED", "the project owner's account is disabled, so its personal token is not used; the platform token is not used in its place", false)
	case errors.Is(err, errPersonalTokenUnavailable):
		writeError(q.w, q.r, http.StatusConflict, "GIT_PERSONAL_TOKEN_UNAVAILABLE", "the project owner's personal token cannot be read on this service; the owner saves it again or removes it", false)
	default:
		s.storeError(q, err)
	}
}
