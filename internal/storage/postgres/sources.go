package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// SourceRoot is an operator-registered server-local directory under which
// projects may declare local sources. Its filesystem path is deliberately not
// part of this type: it is never returned to API clients.
type SourceRoot struct{ ID, Label string }

// Provider is an approved public HTTPS Git host. No credentials are stored.
type Provider struct{ ID, Kind, Host, APIURL string }

// AddSourceRoot registers a source root. path must be absolute; whether it
// exists is the caller's (operator CLI) check and is not a claim that any
// project under it will be readable at acquire time.
func (s *Store) AddSourceRoot(ctx context.Context, label, path string) (SourceRoot, error) {
	clean, ok := cleanLabel(label, 100)
	if !ok || path == "" || len(path) > 4096 || !utf8.ValidString(path) || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return SourceRoot{}, domain.ErrInvalid
	}
	r := SourceRoot{ID: domain.NewID(), Label: clean}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if _, err := tx.Exec(ctx, "INSERT INTO source_roots(id,label,path) VALUES($1,$2,$3)", r.ID, r.Label, path); err != nil {
			return false, err
		}
		// The path is the operator's own input; the audit row keeps only the label.
		return true, writeAudit(ctx, tx, principalAudit(OperatorPrincipal(), AuditSourceRootAdded).target("source_root", r.ID).with(map[string]any{"label": r.Label}))
	})
	return r, err
}

// GrantSourceRoot is GrantSourceRootBy the operator CLI.
func (s *Store) GrantSourceRoot(ctx context.Context, root, user string) error {
	return s.GrantSourceRootBy(ctx, OperatorPrincipal(), root, user)
}

// GrantSourceRootBy lets user register projects under root. by is the
// operator or an administrator. Granting twice changes nothing and writes no
// second audit row. An unknown root or user is ErrNotFound.
func (s *Store) GrantSourceRootBy(ctx context.Context, by Principal, root, user string) error {
	if !validIDs(root, user) {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return false, err
		}
		if err := sourceRootAndUser(ctx, tx, root, user); err != nil {
			return false, err
		}
		tag, err := tx.Exec(ctx, "INSERT INTO source_root_grants(source_root_id,user_id) VALUES($1,$2) ON CONFLICT DO NOTHING", root, user)
		if err != nil || tag.RowsAffected() == 0 {
			return false, err
		}
		return true, writeAudit(ctx, tx, principalAudit(by, AuditSourceRootGranted).target("source_root", root).with(map[string]any{"user_id": user}))
	})
	return err
}

// RevokeSourceRootGrant removes user's grant on root. Projects the user
// registered under it stay, but the claim-time re-check refuses their new
// runs. Revoking a missing grant succeeds without an audit row.
func (s *Store) RevokeSourceRootGrant(ctx context.Context, by Principal, root, user string) error {
	if !validIDs(root, user) {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return false, err
		}
		if err := sourceRootAndUser(ctx, tx, root, user); err != nil {
			return false, err
		}
		tag, err := tx.Exec(ctx, "DELETE FROM source_root_grants WHERE source_root_id=$1 AND user_id=$2", root, user)
		if err != nil || tag.RowsAffected() == 0 {
			return false, err
		}
		return true, writeAudit(ctx, tx, principalAudit(by, AuditSourceRootRevoked).target("source_root", root).with(map[string]any{"user_id": user}))
	})
	return err
}

func sourceRootAndUser(ctx context.Context, tx pgx.Tx, root, user string) error {
	var ok bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM source_roots WHERE id=$1) AND EXISTS(SELECT 1 FROM users WHERE id=$2)", root, user).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return nil
}

// SourceRootGrant is one user granted a source root.
type SourceRootGrant struct {
	UserID    string
	Username  *string
	GrantedAt time.Time
}

// SourceRootAccess is a root with its server path (administrators see it to
// manage the folder), whether it is open to everyone, and its grants.
type SourceRootAccess struct {
	ID, Label, Path string
	Everyone        bool
	CreatedAt       time.Time
	Grants          []SourceRootGrant
}

// ListSourceRootAccess is the administrator's view of every root and who
// may use it.
func (s *Store) ListSourceRootAccess(ctx context.Context, by Principal) ([]SourceRootAccess, error) {
	return transaction(ctx, s, func(tx pgx.Tx) ([]SourceRootAccess, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT r.id::text,r.label,r.path,EXISTS(SELECT 1 FROM source_root_everyone e WHERE e.source_root_id=r.id),r.created_at,g.user_id::text,u.username,g.created_at FROM source_roots r
			LEFT JOIN source_root_grants g ON g.source_root_id=r.id LEFT JOIN users u ON u.id=g.user_id
			ORDER BY r.label,r.id,u.username NULLS LAST,g.user_id`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []SourceRootAccess{}
		for rows.Next() {
			var id, label, path string
			var everyone bool
			var created time.Time
			var user, username *string
			var granted *time.Time
			if err := rows.Scan(&id, &label, &path, &everyone, &created, &user, &username, &granted); err != nil {
				return nil, err
			}
			if len(out) == 0 || out[len(out)-1].ID != id {
				out = append(out, SourceRootAccess{ID: id, Label: label, Path: path, Everyone: everyone, CreatedAt: created.UTC(), Grants: []SourceRootGrant{}})
			}
			if user != nil && granted != nil {
				last := &out[len(out)-1]
				last.Grants = append(last.Grants, SourceRootGrant{UserID: *user, Username: username, GrantedAt: granted.UTC()})
			}
		}
		return out, rows.Err()
	})
}

// ListProvidersBy is the administrator's provider list (with API URLs).
func (s *Store) ListProvidersBy(ctx context.Context, by Principal) ([]Provider, error) {
	return transaction(ctx, s, func(tx pgx.Tx) ([]Provider, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, "SELECT id::text,kind,host,coalesce(api_url,'') FROM providers ORDER BY host,kind")
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[Provider])
	})
}

// ListSourceRoots returns the roots granted to actor, ordered by label.
func (s *Store) ListSourceRoots(ctx context.Context, actor string) ([]SourceRoot, error) {
	if !validIDs(actor) {
		return nil, domain.ErrInvalid
	}
	rows, err := s.pool.Query(ctx, `SELECT r.id::text,r.label FROM source_roots r WHERE `+rootAllowedSQL("r.id", "$1::uuid")+` ORDER BY r.label`, actor)
	if err != nil {
		return nil, classify(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[SourceRoot])
	if out == nil {
		out = []SourceRoot{}
	}
	return out, classify(err)
}

// AddProvider registers an approved public HTTPS GitHub (github.com) or GHES host.
func (s *Store) AddProvider(ctx context.Context, kind, host, apiURL string) (Provider, error) {
	host = strings.ToLower(host)
	if domain.ValidateHost(host) != nil || (kind != "github" && kind != "ghes") || (kind == "github" && host != "github.com") {
		return Provider{}, domain.ErrInvalid
	}
	var api any
	if apiURL != "" {
		if _, err := github.ProviderAPI(host, apiURL); err != nil {
			return Provider{}, err
		}
		api = apiURL
	}
	p := Provider{ID: domain.NewID(), Kind: kind, Host: host, APIURL: apiURL}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if _, err := tx.Exec(ctx, "INSERT INTO providers(id,kind,host,api_url) VALUES($1,$2,$3,$4)", p.ID, kind, host, api); err != nil {
			return false, err
		}
		return true, writeAudit(ctx, tx, principalAudit(OperatorPrincipal(), AuditProviderAdded).target("provider", p.ID).with(map[string]any{"kind": kind, "host": truncateAudit(host)}))
	})
	return p, err
}

// ListProviders returns all approved providers, ordered by host.
func (s *Store) ListProviders(ctx context.Context, actor string) ([]Provider, error) {
	if !validIDs(actor) {
		return nil, domain.ErrInvalid
	}
	rows, err := s.pool.Query(ctx, "SELECT id::text,kind,host,coalesce(api_url,'') FROM providers ORDER BY host,kind")
	if err != nil {
		return nil, classify(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Provider])
	if out == nil {
		out = []Provider{}
	}
	return out, classify(err)
}

// ProjectRegistration is a user's declared project. Registration validates the
// declaration and the registered root or provider; it never
// touches the filesystem or the network.
type ProjectRegistration struct {
	Name        string
	Source      domain.Source
	Description string
	// Analysis are the project's analysis choices; nil means the owner chose
	// none: domain.RegistrationAnalysisChoices apply, stored explicitly
	// when they differ from what domain.DefaultAnalysisChoices reads back
	// for a configuration that records none (a Git source).
	Analysis *domain.AnalysisChoices
}

const maxDescription = 20000

// RegisterProject creates a project whose revision-1 config is
// {"config_version":1,"source":...,"description":...}. An unknown root or
// provider yields ErrNotFound; a repository host that
// differs from the provider host yields ErrInvalid.
func (s *Store) RegisterProject(ctx context.Context, actor string, in ProjectRegistration) (Project, error) {
	if !validIDs(actor) || len(in.Description) > maxDescription || !utf8.ValidString(in.Description) {
		return Project{}, domain.ErrInvalid
	}
	if err := in.Source.Validate(); err != nil {
		return Project{}, err
	}
	name := ""
	if strings.TrimSpace(in.Name) != "" {
		clean, ok := cleanLabel(in.Name, 200)
		if !ok {
			return Project{}, domain.ErrInvalid
		}
		name = clean
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Project, error) {
		var enabled bool
		if err := tx.QueryRow(ctx, "SELECT disabled_at IS NULL FROM users WHERE id=$1 FOR SHARE", actor).Scan(&enabled); err != nil {
			return Project{}, err
		}
		if !enabled {
			return Project{}, domain.ErrForbidden
		}
		derived := ""
		switch in.Source.Kind {
		case domain.SourceLocal:
			var label string
			if err := tx.QueryRow(ctx, "SELECT label FROM source_roots WHERE id=$1", in.Source.SourceRootID).Scan(&label); err != nil {
				return Project{}, err
			}
			derived = label
			if p := in.Source.RelativePath; p != "." {
				derived = p[strings.LastIndex(p, "/")+1:]
			}
		case domain.SourceGit:
			var host string
			if err := tx.QueryRow(ctx, "SELECT host FROM providers WHERE id=$1 FOR SHARE", in.Source.ProviderID).Scan(&host); err != nil {
				return Project{}, err
			}
			got, err := domain.RepositoryHost(in.Source.RepositoryURL)
			if err != nil {
				return Project{}, err
			}
			if got != host {
				return Project{}, domain.ErrInvalid
			}
			derived = domain.RepositoryName(in.Source.RepositoryURL)
		}
		if name == "" {
			if clean, ok := cleanLabel(derived, 200); ok {
				name = clean
			} else {
				name = "project"
			}
		}
		config := map[string]any{"config_version": 1, "source": in.Source}
		switch {
		case in.Analysis != nil:
			config["analysis"] = in.Analysis.Stored()
		case domain.RegistrationNeedsStoredChoices(in.Source.Kind):
			config["analysis"] = domain.RegistrationAnalysisChoices(in.Source.Kind).Stored()
		}
		if strings.TrimSpace(in.Description) != "" {
			config["description"] = in.Description
		}
		raw, err := json.Marshal(config)
		if err != nil {
			return Project{}, domain.ErrInvalid
		}
		canonical, digest, err := normalizeConfig(ctx, tx, raw)
		if err != nil {
			return Project{}, err
		}
		return insertProject(ctx, tx, actor, name, canonical, digest)
	})
}

// RunRef identifies a run and its status.
type RunRef struct {
	ID     string
	Status domain.RunStatus
}

// ProjectSummary is a project as listed to an authorized actor. Source is the
// current revision's config "source" member (nil if the config has none).
type ProjectSummary struct {
	ID       string
	Name     string
	Revision int64
	Source   json.RawMessage
	// Analysis are the current revision's analysis choices (defaults when
	// the configuration records none).
	Analysis domain.AnalysisChoices
	LastRun  *RunRef
	// HasReport is true once any run of the project has a published report.
	HasReport bool
	// Role is the reading actor's role: owner, manager, runner or viewer.
	Role string
	// OwnerID is the web account that registered the project.
	OwnerID string
	// Activity is the representative run's stage view. Store reads
	// always fill it; a hand-built summary has CheckedAt zero.
	Activity Activity
	// ArchivedAt is when the project was archived (nil while it is not):
	// it takes no new run, and its runs and reports stay readable.
	ArchivedAt *time.Time
	// OwnerPersonalToken: the source is a Git repository on a host the
	// owner keeps a personal token for, so the owner's token reads it
	// (A128). Members see only this, never the owner's GitHub account.
	OwnerPersonalToken bool
	// representative is the run chosen per docs/ARCHITECTURE.md#대표-실행-선택 ("" without runs).
	representative string
}

// ProjectPage is one keyset page of ProjectSummary, newest first.
type ProjectPage struct {
	Items      []ProjectSummary
	NextCursor string
}

// nonTerminalRuns are the run states that can still change; activeRuns are
// those executing or settling a cancellation (docs/ARCHITECTURE.md#대표-실행-선택 first group).
const (
	nonTerminalRuns = `('queued','preparing','running','finalizing','cancel_requested','cancelling','recovery_required')`
	activeRuns      = `('preparing','running','finalizing','cancel_requested','cancelling')`
)

// projectSummarySQL selects the project, its latest run (last_run), the
// representative run of docs/ARCHITECTURE.md#대표-실행-선택 (the best non-terminal run by group, then
// requested_at desc, id desc; else the latest run, which then is terminal),
// the count of the other non-terminal runs, the latest published report and
// the read time. Each lateral is an indexed per-project lookup.
const projectSummarySQL = `SELECT p.id::text,p.name,p.current_revision,r.config->'source',r.config->'analysis',p.created_at,lr.id::text,lr.status,
	lp.run_id::text,lp.revision,lp.created_at,COALESCE(act.id,lr.id)::text,
	(SELECT count(*) FROM runs o WHERE o.project_id=p.id AND o.status IN ` + nonTerminalRuns + `)-(CASE WHEN act.id IS NULL THEN 0 ELSE 1 END),
	statement_timestamp(),p.owner_id::text,p.archived_at,
	(SELECT coalesce(array_agg(g.host),'{}') FROM user_git_credentials g WHERE g.user_id=p.owner_id)
	FROM projects p
	JOIN project_revisions r ON r.project_id=p.id AND r.revision=p.current_revision
	LEFT JOIN LATERAL (SELECT id,status FROM runs WHERE project_id=p.id ORDER BY created_at DESC,id DESC LIMIT 1) lr ON true
	LEFT JOIN LATERAL (SELECT id FROM runs WHERE project_id=p.id AND status IN ` + nonTerminalRuns + `
		ORDER BY CASE WHEN status IN ` + activeRuns + ` THEN 0 WHEN status='recovery_required' THEN 1 ELSE 2 END,created_at DESC,id DESC LIMIT 1) act ON true
	LEFT JOIN LATERAL (SELECT run_id,revision,created_at FROM reports WHERE project_id=p.id ORDER BY created_at DESC,run_id DESC,revision DESC LIMIT 1) lp ON true
	WHERE p.deleted_at IS NULL `

type projectCursor struct {
	CreatedAt time.Time `json:"t"`
	ID        string    `json:"id"`
}

func scanSummary(row pgx.Row) (ProjectSummary, time.Time, error) {
	var (
		p          ProjectSummary
		created    time.Time
		source     []byte
		analysis   []byte
		lastID     *string
		lastStat   *string
		reportRun  *string
		reportRev  *int
		reportAt   *time.Time
		represents *string
		// ownerTokens are the hosts the owner keeps a personal token for.
		ownerTokens []string
	)
	if err := row.Scan(&p.ID, &p.Name, &p.Revision, &source, &analysis, &created, &lastID, &lastStat,
		&reportRun, &reportRev, &reportAt, &represents, &p.Activity.OtherActiveRuns, &p.Activity.CheckedAt, &p.OwnerID, &p.ArchivedAt, &ownerTokens); err != nil {
		return p, created, err
	}
	p.ArchivedAt = utc(p.ArchivedAt)
	p.Activity.CheckedAt = p.Activity.CheckedAt.UTC()
	var kind struct {
		Kind domain.SourceKind `json:"kind"`
	}
	_ = json.Unmarshal(source, &kind)
	p.Analysis = domain.AnalysisChoicesOf(analysis, kind.Kind)
	if reportRun != nil && reportRev != nil && reportAt != nil {
		p.HasReport = true
		p.Activity.LastReport = &ReportRef{RunID: *reportRun, Revision: *reportRev, PublishedAt: reportAt.UTC()}
	}
	if represents != nil {
		p.representative = *represents
	}
	if src, err := domain.ParseSource(source); err == nil && src.Kind == domain.SourceGit {
		if host, err := domain.RepositoryHost(src.RepositoryURL); err == nil {
			p.OwnerPersonalToken = slices.Contains(ownerTokens, host)
		}
	}
	if source != nil {
		canonical, err := domain.CanonicalJSON(source)
		if err != nil {
			// A non-object source (only possible via trusted CreateProject) is shown raw.
			canonical = source
		}
		p.Source = canonical
	}
	if lastID != nil && lastStat != nil {
		p.LastRun = &RunRef{ID: *lastID, Status: domain.RunStatus(*lastStat)}
	}
	return p, created, nil
}

// GetProjectSummary returns one project the actor may read.
func (s *Store) GetProjectSummary(ctx context.Context, actor, id string) (ProjectSummary, error) {
	if !validIDs(actor, id) {
		return ProjectSummary{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (ProjectSummary, error) {
		if err := requireProject(ctx, tx, actor, id, false, false); err != nil {
			return ProjectSummary{}, err
		}
		p, _, err := scanSummary(tx.QueryRow(ctx, projectSummarySQL+"AND p.id=$1", id))
		if err != nil {
			return p, err
		}
		items := []ProjectSummary{p}
		if err = attachRoles(ctx, tx, actor, items); err != nil {
			return p, err
		}
		err = attachActivity(ctx, tx, items)
		return items[0], err
	})
}

// ProjectFilter narrows a project listing. Name keeps the projects whose
// name contains it (case-insensitive, "" keeps all). Archived nil lists
// archived and unarchived projects alike; otherwise only those in that state.
type ProjectFilter struct {
	Name     string
	Archived *bool
}

// MaxProjectNameFilter bounds the name filter (characters).
const MaxProjectNameFilter = 200

// ListProjects returns the projects the actor owns or is a member of, newest
// first, archived or not. cursor is the opaque NextCursor of the previous page
// ("" for the first).
func (s *Store) ListProjects(ctx context.Context, actor, cursor string, limit int) (ProjectPage, error) {
	return s.ListProjectsFiltered(ctx, actor, ProjectFilter{}, cursor, limit)
}

// ListProjectsFiltered is ListProjects narrowed by f. A cursor continues the
// listing it came from; the caller passes the same filter again.
func (s *Store) ListProjectsFiltered(ctx context.Context, actor string, f ProjectFilter, cursor string, limit int) (ProjectPage, error) {
	if !validIDs(actor) || limit < 1 || limit > 100 || utf8.RuneCountInString(f.Name) > MaxProjectNameFilter || !utf8.ValidString(f.Name) || strings.ContainsRune(f.Name, 0) {
		return ProjectPage{}, domain.ErrInvalid
	}
	var after *projectCursor
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(raw) > 200 {
			return ProjectPage{}, domain.ErrInvalid
		}
		var c projectCursor
		if domain.DecodeStrict(raw, &c) != nil || !validIDs(c.ID) || c.CreatedAt.IsZero() {
			return ProjectPage{}, domain.ErrInvalid
		}
		after = &c
	}
	var afterTime *time.Time
	var afterID *string
	if after != nil {
		afterTime, afterID = &after.CreatedAt, &after.ID
	}
	// The name filter is a literal substring: LIKE wildcards in it match themselves.
	pattern := "%" + likeEscaper.Replace(strings.TrimSpace(f.Name)) + "%"
	return transaction(ctx, s, func(tx pgx.Tx) (ProjectPage, error) {
		rows, err := tx.Query(ctx, projectSummarySQL+`AND `+readableProjectSQL+`
			AND ($2::timestamptz IS NULL OR (p.created_at,p.id) < ($2::timestamptz,$3::uuid))
			AND p.name ILIKE $5 AND ($6::boolean IS NULL OR (p.archived_at IS NOT NULL)=$6::boolean)
			ORDER BY p.created_at DESC,p.id DESC LIMIT $4`, actor, afterTime, afterID, limit+1, pattern, f.Archived)
		if err != nil {
			return ProjectPage{}, err
		}
		defer rows.Close()
		page := ProjectPage{Items: []ProjectSummary{}}
		var last projectCursor
		for rows.Next() {
			p, created, err := scanSummary(rows)
			if err != nil {
				return ProjectPage{}, err
			}
			if len(page.Items) == limit {
				raw, _ := json.Marshal(last)
				page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
				break
			}
			page.Items = append(page.Items, p)
			last = projectCursor{CreatedAt: created, ID: p.ID}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return ProjectPage{}, err
		}
		// One statement for the stage views of the whole page (no per-project
		// round trip); only queued representatives add waiting-reason reads.
		if err := attachRoles(ctx, tx, actor, page.Items); err != nil {
			return ProjectPage{}, err
		}
		return page, attachActivity(ctx, tx, page.Items)
	})
}

// likeEscaper makes a user's text literal inside a LIKE pattern (the default
// escape character is the backslash).
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// attachRoles fills each summary's Role for actor (one statement per page).
func attachRoles(ctx context.Context, tx pgx.Tx, actor string, items []ProjectSummary) error {
	ids := make([]string, len(items))
	for i, p := range items {
		ids[i] = p.ID
	}
	roles, err := callerRoles(ctx, tx, actor, ids)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].Role = roles[items[i].ID]
	}
	return nil
}

// RunView is a run with task counts for status display. TotalTasks is 0 when
// no plan has created tasks yet.
type RunView struct {
	Run
	AnalysisRevision           *domain.AnalysisRevision
	Agents                     *AgentCounts
	CompletedTasks, TotalTasks int64
	// StartedAt is when a node took the run's latest attempt (the newest
	// attempt.leased event), the same value the run history shows; nil before
	// any lease.
	StartedAt *time.Time
	// WaitingReason is set only for a queued run: a structured reason derived
	// from nodes, grants, snapshot locations and limits (nodeproto.Waiting*),
	// or nil when a capable node with free capacity exists.
	WaitingReason *string
	// LatestReport is the newest published report revision, nil if none.
	LatestReport *ReportSummary
	// Stages is the stage view, computed like the project activity.
	Stages RunStages
	// Origin is the schedule occurrence or webhook; nil for a manual request.
	Origin *RunOrigin
	// RawEvidenceRemovedAt is when retention last removed raw artifact
	// contents of this run (codeye cleanup); nil while they are all kept.
	RawEvidenceRemovedAt *time.Time
	// PullRequest is the pin and comment row of a pull-request run; nil
	// for every other run.
	PullRequest *RunPullRequest
	// Skip is set for a skipped run: why, and the run whose report still
	// stands (A97).
	Skip *RunSkip
	// InputsReason is why the run analysed instead of skipping (A97): a
	// code such as inputs_changed:source or not_scheduled; nil when it
	// skipped or has not decided yet.
	InputsReason *string
	// OperatorRecoveries are the operator confirmations of the run's
	// attempts and whether the node that ran each has acknowledged them
	// (A110); empty for a run no operator recovered.
	OperatorRecoveries []OperatorRecovery
	// SourceCredential is the credential the run's fresh Git fetch used or
	// was to use (A128): the latest attempt that fetched, or the claim that
	// refused a disabled owner's personal token. nil for a folder source,
	// before any claim, and for runs claimed before it was recorded.
	SourceCredential *SourceCredential
	// Recovery says why a recovery_required run waits for a person; nil for
	// every other status.
	Recovery *RunRecovery
}

// Causes of a recovery_required run (RunRecovery.Cause).
const (
	// RecoveryCauseLeaseExpired: the node stopped answering and the
	// attempt's lease expired before it reported an end.
	RecoveryCauseLeaseExpired = "lease_expired"
	// RecoveryCauseCleanupUnconfirmed: the node reported the attempt's end
	// but could not confirm that every program it started had ended.
	RecoveryCauseCleanupUnconfirmed = "cleanup_unconfirmed"
)

// RunRecovery is the attempt a recovery_required run waits on and why: the
// cause follows from whether the node's completion was received (A139), and
// CleanupNotes are the node's reasons for an unconfirmed cleanup (empty
// when none was recorded, and always for an expired lease).
type RunRecovery struct {
	AttemptID    string
	Cause        string
	CleanupNotes []nodeproto.CleanupNote
	// OnConfirm is what confirming the cleanup does to the run:
	// RecoveryOnConfirmFinish or RecoveryOnConfirmRetry (A140).
	OnConfirm string
}

// What confirming a recovery_required run's cleanup does (RunRecovery.OnConfirm).
const (
	// RecoveryOnConfirmFinish: the attempt finished with results; the run
	// ends with them and its report (published already or right after), and
	// nothing runs again.
	RecoveryOnConfirmFinish = "finish"
	// RecoveryOnConfirmRetry: the run is failed and queued again.
	RecoveryOnConfirmRetry = "retry"
)

// loadRunRecovery reads the recovery_required attempt of run, nil when it
// has none.
func loadRunRecovery(ctx context.Context, tx pgx.Tx, run string) (*RunRecovery, error) {
	var rec RunRecovery
	var completed bool
	var notes []byte
	err := tx.QueryRow(ctx, "SELECT id::text,completion_digest IS NOT NULL,cleanup_notes FROM attempts WHERE run_id=$1 AND status='recovery_required'", run).
		Scan(&rec.AttemptID, &completed, &notes)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	end, err := readRecoveryEnd(ctx, tx, rec.AttemptID)
	if err != nil {
		return nil, err
	}
	rec.OnConfirm = RecoveryOnConfirmRetry
	if end.finish {
		rec.OnConfirm = RecoveryOnConfirmFinish
	}
	rec.Cause = RecoveryCauseLeaseExpired
	if completed {
		rec.Cause = RecoveryCauseCleanupUnconfirmed
	}
	if len(notes) > 0 {
		var stored []nodeproto.CleanupNote
		if json.Unmarshal(notes, &stored) == nil {
			rec.CleanupNotes = nodeproto.NormalizeCleanupNotes(stored)
		}
	}
	return &rec, nil
}

// SourceCredential names a credential kind (personal, platform, none, or
// unknown for a node other than the service's agent) and the Git host,
// never a token or an account.
type SourceCredential struct {
	Kind, Host string
}

// RunSkip explains a skipped run. BasisRunID is the schedule's previous run
// with the same analysis inputs; BasisReportRevision is its newest report
// revision now, nil once that run or report is gone (retention, deletion).
type RunSkip struct {
	Reason              string
	BasisRunID          string
	BasisReportRevision *int
}

// GetRunView returns the run and its task counts for an actor who may read it.
func (s *Store) GetRunView(ctx context.Context, actor, id string) (RunView, error) {
	if !validIDs(actor, id) {
		return RunView{}, domain.ErrInvalid
	}
	return lockedProjectRead(ctx, s, func(tx pgx.Tx) (RunView, error) {
		if _, err := authorizeRunProjectRead(ctx, tx, actor, id); err != nil {
			return RunView{}, err
		}
		return buildRunView(ctx, tx, id)
	})
}

// Keep status, the event head, stages, latest report and source in a single
// READ COMMITTED snapshot. The body is never returned by the summary query.
// Credentials from a failed claim are only a fallback for a run with no
// attempt that fetched the source.
var runViewSQL = stageSelect + `,
	x.project_id::text,x.actor_id::text,x.project_revision,x.snapshot_id::text,x.version,x.event_sequence,x.lease_epoch,
	x.schedule_id::text,x.scheduled_for,EXISTS(SELECT 1 FROM github_webhook_deliveries WHERE run_id=x.id),
	COALESCE(rep.id::text,''),COALESCE(rep.revision,0),COALESCE(rep.status,''),COALESCE(rep.quality_verdict,''),
	COALESCE(rep.body_sha256,''),COALESCE(rep.size_bytes,0),COALESCE(rep.created_at,x.created_at),
	(SELECT max(content_removed_at) FROM artifacts WHERE run_id=x.id),
	x.pull_request,` + inputsReasonSQL("x") + `,
	EXISTS(SELECT 1 FROM attempt_operator_recoveries WHERE run_id=x.id),
	COALESCE(cred.source_credential,fallback.kind),COALESCE(cred.source_credential_host,fallback.host),x.analysis_revision,` + runAgentActivitySQL + `
	` + stageFrom + `
	LEFT JOIN LATERAL (SELECT id,revision,status,quality_verdict,body_sha256,octet_length(body) AS size_bytes,created_at
		FROM reports WHERE run_id=x.id ORDER BY revision DESC LIMIT 1) rep ON true
	LEFT JOIN LATERAL (SELECT source_credential,source_credential_host FROM attempts
		WHERE run_id=x.id AND source_credential IS NOT NULL ORDER BY number DESC LIMIT 1) cred ON true
	LEFT JOIN LATERAL (SELECT payload->>'source_credential' AS kind,payload->>'source_credential_host' AS host FROM events
		WHERE x.status='failed' AND cred.source_credential IS NULL AND run_id=x.id AND type='run.failed' AND payload ? 'source_credential'
		ORDER BY sequence DESC LIMIT 1) fallback ON true
	WHERE x.id=$1`

// buildRunView is called only after authorization. Load additional detail
// only for runs that have it.
func buildRunView(ctx context.Context, tx pgx.Tx, id string) (RunView, error) {
	var v RunView
	var rep ReportSummary
	var scheduleID, kind, host *string
	var scheduledFor *time.Time
	var webhook, recovered bool
	var pin, work []byte
	f, err := readStageFacts(tx.QueryRow(ctx, runViewSQL, id),
		&v.ProjectID, &v.ActorID, &v.ProjectRevision, &v.SnapshotID, &v.Version, &v.EventSequence, &v.LeaseEpoch,
		&scheduleID, &scheduledFor, &webhook,
		&rep.ID, &rep.Revision, &rep.Status, &rep.QualityVerdict, &rep.BodySHA256, &rep.SizeBytes, &rep.CreatedAt,
		&v.RawEvidenceRemovedAt, &pin, &v.InputsReason, &recovered, &kind, &host, &v.AnalysisRevision, &work)
	if err != nil {
		return RunView{}, err
	}
	v.Agents, err = runAgentCounts(work)
	if err != nil {
		return RunView{}, err
	}
	v.ID, v.Status, v.CreatedAt = f.id, f.stages.Status, f.stages.RequestedAt
	v.Stages, v.StartedAt = f.stages, f.stages.LastLeaseAt
	v.CompletedTasks, v.TotalTasks = f.completed, f.total
	if scheduleID != nil && scheduledFor != nil {
		v.Origin = &RunOrigin{ScheduleID: *scheduleID, ScheduledFor: scheduledFor.UTC()}
	} else if webhook {
		v.Origin = &RunOrigin{Webhook: true}
	}
	if rep.ID != "" {
		rep.CreatedAt = rep.CreatedAt.UTC()
		v.LatestReport = &rep
	}
	if kind != nil && host != nil {
		v.SourceCredential = &SourceCredential{Kind: *kind, Host: *host}
	}
	if v.PullRequest, err = runPullRequest(ctx, tx, id, pin); err != nil {
		return v, err
	}
	if v.Status == domain.RunSkipped {
		if v.Skip, err = loadRunSkip(ctx, tx, id); err != nil {
			return v, err
		}
	}
	if recovered {
		if v.OperatorRecoveries, err = loadRunRecoveries(ctx, tx, id); err != nil {
			return v, err
		}
	}
	if v.Status == domain.RunRecoveryRequired {
		if v.Recovery, err = loadRunRecovery(ctx, tx, id); err != nil {
			return v, err
		}
	}
	if v.Status != domain.RunQueued {
		return v, nil
	}
	v.WaitingReason, err = waitingReason(ctx, tx, id)
	return v, err
}
