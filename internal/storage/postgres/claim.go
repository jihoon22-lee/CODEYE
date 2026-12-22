package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// Default per-attempt reservation (fixed demand; derived from the
// pool/profile policy). Reservations are admission bookkeeping, not OS limits.
const (
	ReserveCPUMillis   = 1000
	ReserveMemoryBytes = 1 << 30
	ReserveDiskBytes   = 1 << 30
)

// candidatePage is how many queued runs one keyset page reads; a claim pages
// through the whole queue until it finds a compatible run.
const candidatePage = 200

// ClaimResult is a claim outcome. Response is nil for "nothing claimable" (204).
type ClaimResult struct {
	Response *nodeproto.ClaimResponse
}

type platformCredentialHostsKey struct{}

// WithPlatformCredentialHosts names the Git hosts the service holds a
// platform token for, so a claim by the service's own agent records which
// credential a fresh acquisition uses (platform or none). Without it every
// such acquisition is recorded as none. Another node reads its own
// machine's credential file, so its acquisitions are recorded as unknown.
func WithPlatformCredentialHosts(ctx context.Context, hosts []string) context.Context {
	return context.WithValue(ctx, platformCredentialHostsKey{}, hosts)
}

func platformCredentialHost(ctx context.Context, host string) bool {
	hosts, _ := ctx.Value(platformCredentialHostsKey{}).([]string)
	return slices.Contains(hosts, host)
}

type offlineGitHostsKey struct{}

// WithOfflineGitHosts restricts fresh Git acquisition to these controller hosts.
func WithOfflineGitHosts(ctx context.Context, hosts []string) context.Context {
	return context.WithValue(ctx, offlineGitHostsKey{}, hosts)
}

func freshGitAllowed(ctx context.Context, host string) bool {
	hosts, offline := ctx.Value(offlineGitHostsKey{}).([]string)
	return !offline || github.HostAllowed(host, true, hosts)
}

// claimedJob is the job a claim hands out for candidate c of project
// projectID before the offer, source and pin are added: the reserved
// resources and every record shape this controller reads (the job's flags).
func claimedJob(c *candidate, projectID string) nodeproto.Job {
	return nodeproto.Job{Profile: c.request.Profile, Scope: c.request.Scope, Analysis: &c.analysis,
		Resources:             nodeproto.Resources{CPUMillis: ReserveCPUMillis, MemoryBytes: ReserveMemoryBytes, DiskBytes: ReserveDiskBytes},
		SourceExcerptEditions: slices.Clone(sourceexcerpt.ReadableEditions), ProjectID: projectID, RepositorySettings: true, ToolSettings: true, ToolOptions: true, LimitStops: true, SessionCapStops: true, StageProgress: true, ExcludedModules: true}
}

type candidate struct {
	runID, projectID, actorID string
	createdAt                 time.Time
	// dispatchedAt is the project's last claim time (-infinity if never):
	// the first key of the round-robin order (fairness).
	dispatchedAt pgtype.Timestamptz
	request      domain.RunRequest
	// pullRequest is the pin of a pull-request run, nil otherwise.
	pullRequest *domain.PullRequest
	source      domain.Source
	analysis    domain.AnalysisChoices
	gitHost     string
	snapshotID  *string
	// personal: the project's owner keeps a personal token for gitHost, so
	// a fresh acquisition reads with it (A128) and only a node that can read
	// the service's personal token files may take it.
	personal bool
}

// nodeView is a node's scheduling state. Accounting model (docs/EXECUTION.md): CPU is a
// policy budget (reported cores) minus all active reservations; memory and
// disk are the host's observed free amounts (which already exclude running
// processes) minus only the reservations made after the last heartbeat, which
// that observation cannot reflect yet. Observed free space is never reduced
// by every reservation again (no double counting).
type nodeView struct {
	id                 string
	poolID             string
	scaling            string
	maxWorkers         int
	caps               map[string]bool
	roots              map[string]bool
	snapshots          map[string]bool
	cpuMillis          int64
	freeMemory         int64
	freeDisk           int64
	activeReservations int64
	reservedCPU        int64
	unseenMemory       int64
	unseenDisk         int64
	lastBeatOK         bool
	// serviceAgent: the operator CLI marked this node as the agent
	// `codeye up`/`start` runs on the service machine (nodes.service_agent).
	// It is a server-side fact, never taken from the node's own report, and
	// it alone lets a node fetch with a personal token (A128).
	serviceAgent bool
	// quotaExceeded are the storage areas the node last reported at or over
	// their limit; a non-empty list refuses new attempts on the node.
	quotaExceeded []string
}

func (n nodeView) eligible(c candidate) bool {
	if !n.caps[nodeproto.AnalysisCapability(c.request.Profile)] {
		return false
	}
	// A node on the controller's machine takes every approved root and host.
	follows := n.caps[nodeproto.ControllerSourcesCapability]
	switch c.source.Kind {
	case domain.SourceLocal:
		if !follows && (!n.caps[nodeproto.LocalSourceCapability(c.source.SourceRootID)] || !n.roots[c.source.SourceRootID]) {
			return false
		}
	case domain.SourceGit:
		if c.gitHost == "" || (!follows && !n.caps[nodeproto.GitSourceCapability(c.gitHost)]) {
			return false
		}
		// A personal token never leaves the service machine: only its own
		// agent, which reads the token files, fetches with one. Which node
		// that is comes from nodes.service_agent, not from the capabilities a
		// node reports about itself.
		if c.personal && c.snapshotID == nil && !n.personalFetcher() {
			return false
		}
	default:
		return false
	}
	return c.snapshotID == nil || n.snapshots[*c.snapshotID]
}

// personalFetcher: the node is the service's own agent (server-side mark)
// and reports that it was given the personal token directory.
func (n nodeView) personalFetcher() bool {
	return n.serviceAgent && n.caps[nodeproto.ControllerSourcesCapability] && n.caps[nodeproto.UserGitCredentialsCapability]
}

func (n nodeView) hasRoom() bool {
	return (n.scaling != nodeproto.ScalingController || n.activeReservations < int64(n.maxWorkers)) &&
		n.reservedCPU+ReserveCPUMillis <= n.cpuMillis &&
		n.freeMemory-n.unseenMemory >= ReserveMemoryBytes &&
		n.freeDisk-n.unseenDisk >= ReserveDiskBytes
}

// loadNode reads a node's scheduling view. lock takes the node row FOR UPDATE.
func loadNode(ctx context.Context, tx pgx.Tx, id string, lock bool) (nodeView, *time.Time, error) {
	q := `SELECT revoked_at,capabilities,coalesce(cpu_cores,0),coalesce(memory_available_bytes,0),coalesce(disk_available_bytes,0),
		coalesce(last_heartbeat_at>clock_timestamp()-$2*interval '1 millisecond',false),pool_id::text,worker_scaling,coalesce(max_workers,0),storage_quota_exceeded,service_agent FROM nodes WHERE id=$1`
	if lock {
		q += " FOR UPDATE"
	}
	n := nodeView{id: id, caps: map[string]bool{}, roots: map[string]bool{}, snapshots: map[string]bool{}}
	var revoked *time.Time
	var caps []string
	var cores float64
	if err := tx.QueryRow(ctx, q, id, NodeStaleAfter.Milliseconds()).Scan(&revoked, &caps, &cores, &n.freeMemory, &n.freeDisk, &n.lastBeatOK, &n.poolID, &n.scaling, &n.maxWorkers, &n.quotaExceeded, &n.serviceAgent); err != nil {
		return n, nil, err
	}
	for _, c := range caps {
		n.caps[c] = true
	}
	n.cpuMillis = int64(cores * 1000)
	rows, err := tx.Query(ctx, "SELECT source_root_id::text FROM node_source_roots WHERE node_id=$1", id)
	if err != nil {
		return n, revoked, err
	}
	roots, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return n, revoked, err
	}
	for _, r := range roots {
		n.roots[r] = true
	}
	rows, err = tx.Query(ctx, "SELECT snapshot_id::text FROM snapshot_locations WHERE node_id=$1", id)
	if err != nil {
		return n, revoked, err
	}
	snaps, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return n, revoked, err
	}
	for _, s := range snaps {
		n.snapshots[s] = true
	}
	err = tx.QueryRow(ctx, `SELECT count(*),coalesce(sum(c.cpu_millis),0),
		coalesce(sum(c.memory_bytes) FILTER (WHERE n.last_heartbeat_at IS NULL OR c.created_at>n.last_heartbeat_at),0),
		coalesce(sum(c.disk_bytes) FILTER (WHERE n.last_heartbeat_at IS NULL OR c.created_at>n.last_heartbeat_at),0)
		FROM capacity_reservations c JOIN nodes n ON n.id=c.node_id WHERE c.node_id=$1 AND c.released_at IS NULL`, id).Scan(&n.activeReservations, &n.reservedCPU, &n.unseenMemory, &n.unseenDisk)
	return n, revoked, err
}

const candidateSQL = `SELECT r.id::text,r.project_id::text,r.actor_id::text,r.request,pr.config->'source',pr.config->'analysis',r.snapshot_id::text,s.manifest_digest,r.created_at,
	coalesce(pd.last_dispatched_at,'-infinity'::timestamptz),r.pull_request,
	(SELECT coalesce(array_agg(g.host),'{}') FROM user_git_credentials g WHERE g.user_id=p.owner_id)
	FROM runs r
	JOIN projects p ON p.id=r.project_id AND p.deleted_at IS NULL
	JOIN project_revisions pr ON pr.project_id=r.project_id AND pr.revision=r.project_revision
	LEFT JOIN snapshots s ON s.id=r.snapshot_id
	LEFT JOIN project_dispatch pd ON pd.project_id=r.project_id
	WHERE r.status='queued' AND r.request IS NOT NULL `

// fairOrder is the claim order: projects round-robin by their last
// dispatch (never-dispatched first), then oldest run, then ID. Within one
// claim transaction (serialized by the scheduler_limits lock) the key is
// stable, so keyset paging over it is exact.
const fairKey = `(coalesce(pd.last_dispatched_at,'-infinity'::timestamptz),r.created_at,r.id)`

// projectActiveSQL counts a project's active (unreleased) reservations.
const projectActiveSQL = `(SELECT count(*) FROM capacity_reservations c JOIN attempts a ON a.id=c.attempt_id JOIN runs ar ON ar.id=a.run_id
	WHERE c.released_at IS NULL AND ar.project_id=r.project_id)`

func scanCandidate(row pgx.Row) (candidate, bool, error) {
	var c candidate
	var req, src, analysis, pin []byte
	var manifest *string
	var ownerTokens []string
	if err := row.Scan(&c.runID, &c.projectID, &c.actorID, &req, &src, &analysis, &c.snapshotID, &manifest, &c.createdAt, &c.dispatchedAt, &pin, &ownerTokens); err != nil {
		return c, false, err
	}
	// A pull-request run without a pin that decodes (or a pin without the
	// request naming it) is never dispatched.
	if pin != nil {
		p, err := domain.ParsePullRequest(pin)
		if err != nil {
			return c, false, nil
		}
		c.pullRequest = &p
	}
	// A stored request or source that does not decode under the current rules
	// is never dispatched (it stays queued; it is not reinterpreted).
	if domain.DecodeStrict(req, &c.request) != nil || c.request.Validate() != nil || src == nil {
		return c, false, nil
	}
	if (c.request.PullRequest != nil) != (c.pullRequest != nil) || (c.pullRequest != nil && c.pullRequest.Number != c.request.PullRequest.Number) {
		return c, false, nil
	}
	parsed, err := domain.ParseSource(src)
	if err != nil {
		return c, false, nil
	}
	c.source = parsed
	c.analysis = domain.AnalysisChoicesOf(analysis, parsed.Kind)
	if parsed.Kind == domain.SourceGit {
		host, err := domain.RepositoryHost(parsed.RepositoryURL)
		if err != nil {
			return c, false, nil
		}
		c.gitHost = host
		c.personal = slices.Contains(ownerTokens, host)
	}
	// A snapshot taken before node protocol manifests has no manifest digest and no location: never pinned-retried.
	if c.snapshotID != nil && manifest == nil {
		return c, false, nil
	}
	return c, true, nil
}

// ClaimAttempt atomically assigns the oldest compatible queued run to worker
// of node. One transaction locks, in order, the scheduler_limits row, the node
// row, then (per candidate) the project and run rows; it checks the global
// limit, node freshness/capability/grants/snapshot location, reserved capacity
// and the actor's run permission, then creates the attempt (epoch+1), the
// reservation, the run transition and the attempt.leased event, and stores the
// response under (node, key). The same key from the same worker replays the
// stored response; from another worker it is ErrIdempotencyConflict. An
// unknown/stopped worker of this node, or one that still owns a leased or
// recovery_required attempt, is ErrConflict.
func (s *Store) ClaimAttempt(ctx context.Context, node, worker, key string) (ClaimResult, error) {
	if !validIDs(node, worker) || !validIdemKey(key) {
		return ClaimResult{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (ClaimResult, error) {
		var limit, projectLimit int64
		var artifactQuota *int64
		if err := tx.QueryRow(ctx, "SELECT global_max_running,project_max_running,artifact_quota_bytes FROM scheduler_limits WHERE singleton FOR UPDATE").Scan(&limit, &projectLimit, &artifactQuota); err != nil {
			return ClaimResult{}, err
		}
		n, revoked, err := loadNode(ctx, tx, node, true)
		if err != nil {
			return ClaimResult{}, err
		}
		if revoked != nil {
			return ClaimResult{}, domain.ErrUnauthenticated
		}
		var storedWorker string
		var stored []byte
		err = tx.QueryRow(ctx, "SELECT worker_id::text,response FROM node_claims WHERE node_id=$1 AND idempotency_key=$2", node, key).Scan(&storedWorker, &stored)
		if err == nil {
			if storedWorker != worker {
				return ClaimResult{}, ErrIdempotencyConflict
			}
			if stored == nil {
				return ClaimResult{}, nil
			}
			var resp nodeproto.ClaimResponse
			if err := json.Unmarshal(stored, &resp); err != nil {
				return ClaimResult{}, err
			}
			if resp.Job.Snapshot == nil && resp.Job.Source.Kind == "git" && !freshGitAllowed(ctx, resp.Job.Source.Host) {
				return ClaimResult{}, nil
			}
			return ClaimResult{Response: &resp}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return ClaimResult{}, err
		}
		var state string
		if err := tx.QueryRow(ctx, "SELECT state FROM workers WHERE id=$1 AND node_id=$2 FOR UPDATE", worker, node).Scan(&state); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ClaimResult{}, domain.ErrConflict
			}
			return ClaimResult{}, err
		}
		var busy bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM attempts WHERE worker_id=$1 AND status IN ('leased','recovery_required'))", worker).Scan(&busy); err != nil {
			return ClaimResult{}, err
		}
		// Only a worker the agent last reported idle, owning no active attempt,
		// may claim (starting/busy/draining/stopped/failed are refused). A
		// worker the autoscaler already told to drain or stop is refused too,
		// even before the agent applied the command.
		var leaving bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM node_commands WHERE worker_id=$1 AND node_id=$2 AND kind IN ('drain_worker','stop_worker'))", worker, node).Scan(&leaving); err != nil {
			return ClaimResult{}, err
		}
		if busy || leaving || state != nodeproto.WorkerIdle {
			return ClaimResult{}, domain.ErrConflict
		}
		if _, err := tx.Exec(ctx, "DELETE FROM node_claims WHERE node_id=$1 AND created_at<clock_timestamp()-interval '1 day'", node); err != nil {
			return ClaimResult{}, err
		}
		none := func() (ClaimResult, error) {
			_, err := tx.Exec(ctx, "INSERT INTO node_claims(node_id,idempotency_key,worker_id) VALUES($1,$2,$3)", node, key, worker)
			return ClaimResult{}, err
		}
		var active int64
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM capacity_reservations WHERE released_at IS NULL").Scan(&active); err != nil {
			return ClaimResult{}, err
		}
		if !n.lastBeatOK || active >= limit || !n.hasRoom() {
			return none()
		}
		// Storage quota (docs/OPERATIONS.md#저장-영역과-상한): admission only. New attempts are
		// refused; running attempts and their uploads are never affected.
		if len(n.quotaExceeded) > 0 {
			return none()
		}
		if reached, err := artifactQuotaReached(ctx, tx, artifactQuota); err != nil || reached {
			if err != nil {
				return ClaimResult{}, err
			}
			return none()
		}
		// Pool budget: active reservations of all nodes in the pool stay
		// below the pool's current max_workers (max 0 pauses the pool).
		pol, err := currentPolicy(ctx, tx, n.poolID)
		if err != nil {
			return ClaimResult{}, err
		}
		var poolActive int64
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM capacity_reservations c JOIN nodes n ON n.id=c.node_id WHERE c.released_at IS NULL AND n.pool_id=$1", n.poolID).Scan(&poolActive); err != nil {
			return ClaimResult{}, err
		}
		if poolActive >= int64(pol.MaxWorkers) {
			return none()
		}
		// Page through the whole queue in fair order so incompatible runs at
		// the head never starve a compatible one behind them.
		var after *candidate
		for {
			page, last, err := candidatePageFor(ctx, tx, n, projectLimit, after)
			if err != nil {
				return ClaimResult{}, err
			}
			for _, c := range page {
				resp, ok, err := claimCandidate(ctx, tx, c, node, worker, n.caps[nodeproto.ControllerSourcesCapability], n.personalFetcher(), n.serviceAgent)
				if err != nil {
					return ClaimResult{}, err
				}
				if !ok {
					continue
				}
				encoded, err := json.Marshal(resp)
				if err != nil {
					return ClaimResult{}, err
				}
				if _, err := tx.Exec(ctx, "INSERT INTO node_claims(node_id,idempotency_key,worker_id,attempt_id,response) VALUES($1,$2,$3,$4,$5)", node, key, worker, resp.Lease.AttemptID, encoded); err != nil {
					return ClaimResult{}, err
				}
				return ClaimResult{Response: resp}, nil
			}
			if last == nil {
				break
			}
			after = last
		}
		return none()
	})
}

// candidatePageFor reads one keyset page of queued runs after the row after
// (fair order; nil = from the start) whose project is below projectLimit
// active attempts (projectLimit <= 0 disables that filter), and returns
// those node n may run, plus the page's last row (nil when the queue is
// exhausted).
func candidatePageFor(ctx context.Context, tx pgx.Tx, n nodeView, projectLimit int64, after *candidate) ([]candidate, *candidate, error) {
	page, last, err := fairPage(ctx, tx, projectLimit, after)
	if err != nil {
		return nil, nil, err
	}
	var out []candidate
	for _, c := range page {
		if n.eligible(c) {
			out = append(out, c)
		}
	}
	return out, last, nil
}

// fairPage reads one keyset page of decodable queued runs in fair order.
func fairPage(ctx context.Context, tx pgx.Tx, projectLimit int64, after *candidate) ([]candidate, *candidate, error) {
	var afterKey pgtype.Timestamptz
	var afterTime *time.Time
	var afterID *string
	if after != nil {
		afterKey, afterTime, afterID = after.dispatchedAt, &after.createdAt, &after.runID
	}
	rows, err := tx.Query(ctx, candidateSQL+"AND ($1::timestamptz IS NULL OR "+fairKey+">($4::timestamptz,$1::timestamptz,$2::uuid)) AND ($5<=0 OR "+projectActiveSQL+"<$5) ORDER BY "+fairKey+" LIMIT $3",
		afterTime, afterID, candidatePage, afterKey, projectLimit)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []candidate
	var last *candidate
	count := 0
	for rows.Next() {
		c, ok, err := scanCandidate(rows)
		if err != nil {
			return nil, nil, err
		}
		count++
		lc := c
		last = &lc
		if ok && (c.snapshotID != nil || c.source.Kind != domain.SourceGit || freshGitAllowed(ctx, c.gitHost)) {
			out = append(out, c)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if count < candidatePage {
		last = nil
	}
	return out, last, nil
}

func validIdemKey(k string) bool {
	if k == "" || len(k) > 200 {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < 0x21 || k[i] > 0x7e {
			return false
		}
	}
	return true
}

// claimCandidate locks project -> run, re-checks the run and its actor, and
// creates the lease. ok=false means the candidate is no longer claimable.
// follows is the node's ControllerSourcesCapability: it gets the root path.
// userCredentials is nodeView.personalFetcher (the service's own agent, by
// the server-side mark, given the token directory): it may fetch with a
// project owner's personal token. serviceAgent is the server-side mark
// alone: such a node reads the service's own platform credential file.
func claimCandidate(ctx context.Context, tx pgx.Tx, c candidate, node, worker string, follows, userCredentials, serviceAgent bool) (*nodeproto.ClaimResponse, bool, error) {
	var owner string
	if err := tx.QueryRow(ctx, "SELECT owner_id::text FROM projects WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", c.projectID).Scan(&owner); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	r, err := lockRun(ctx, tx, c.runID)
	if err != nil {
		return nil, false, err
	}
	if r.Status != domain.RunQueued {
		return nil, false, nil
	}
	var unreleased bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM attempts WHERE run_id=$1 AND status!='released')", r.ID).Scan(&unreleased); err != nil {
		return nil, false, err
	}
	if unreleased {
		return nil, false, nil
	}
	allowed, err := actorMayRun(ctx, tx, r.ActorID, r.ProjectID, owner)
	if err != nil {
		return nil, false, err
	}
	if !allowed {
		// The requester lost run permission (or was disabled) while the run
		// waited: it must not execute on their behalf.
		if _, err := tx.Exec(ctx, "UPDATE tasks SET status='skipped_policy',version=version+1,reason=$2,finished_at=clock_timestamp() WHERE run_id=$1 AND status IN ('queued','blocked')", r.ID, nodeproto.ReasonActorRevoked); err != nil {
			return nil, false, err
		}
		return nil, false, transitionRun(ctx, tx, &r, domain.RunFailed, "run.failed", map[string]any{"status": domain.RunFailed, "reason": nodeproto.ReasonActorRevoked})
	}
	// The credential of a fresh Git acquisition is chosen now, from the
	// current owner (A128): the owner's personal token for the host, else
	// the platform token the service holds for it, else none. A node other
	// than the service's agent reads its own machine's credential file,
	// which the controller cannot see: unknown.
	var credential, credentialHost any
	personal := false
	if c.source.Kind == domain.SourceGit && r.SnapshotID == nil {
		var disabled bool
		if err := tx.QueryRow(ctx, `SELECT u.disabled_at IS NOT NULL,EXISTS(SELECT 1 FROM user_git_credentials g WHERE g.user_id=u.id AND g.host=$2)
			FROM users u WHERE u.id=$1`, owner, c.gitHost).Scan(&disabled, &personal); err != nil {
			return nil, false, err
		}
		switch {
		case personal && disabled:
			// A disabled account's token is not used, and the platform's is
			// not used in its place: the run fails until the ownership
			// changes or an administrator removes the stored token.
			if _, err := tx.Exec(ctx, "UPDATE tasks SET status='skipped_policy',version=version+1,reason=$2,finished_at=clock_timestamp() WHERE run_id=$1 AND status IN ('queued','blocked')", r.ID, nodeproto.ReasonGitPersonalTokenOwnerDisabled); err != nil {
				return nil, false, err
			}
			return nil, false, transitionRun(ctx, tx, &r, domain.RunFailed, "run.failed", map[string]any{"status": domain.RunFailed, "reason": nodeproto.ReasonGitPersonalTokenOwnerDisabled,
				"source_credential": SourceCredentialPersonal, "source_credential_host": c.gitHost})
		case personal && (!follows || !userCredentials):
			// The token was saved after this page was read: another node
			// takes the run.
			return nil, false, nil
		case personal:
			credential = SourceCredentialPersonal
		case !serviceAgent:
			credential = SourceCredentialUnknown
		case platformCredentialHost(ctx, c.gitHost):
			credential = SourceCredentialPlatform
		default:
			credential = SourceCredentialNone
		}
		credentialHost = c.gitHost
	}
	a, err := readAttempt(tx.QueryRow(ctx, "INSERT INTO attempts(id,run_id,node_id,worker_id,number,epoch,expires_at,status,source_credential,source_credential_host) SELECT $1,$2,$3,$4,coalesce(max(number),0)+1,$5,clock_timestamp()+$6*interval '1 second','leased',$7,$8 FROM attempts WHERE run_id=$2 RETURNING "+attemptColumns,
		domain.NewID(), r.ID, node, worker, r.LeaseEpoch+1, LeaseTTL.Seconds(), credential, credentialHost))
	if err != nil {
		return nil, false, err
	}
	if _, err = tx.Exec(ctx, "UPDATE runs SET lease_epoch=$2,status='preparing' WHERE id=$1", r.ID, a.Epoch); err != nil {
		return nil, false, err
	}
	r.Status, r.LeaseEpoch = domain.RunPreparing, a.Epoch
	if c.request.Profile == domain.ProfileStages {
		if err = pinChecklist(ctx, tx, r.ID); err != nil {
			return nil, false, err
		}
	}
	if _, err = tx.Exec(ctx, "INSERT INTO capacity_reservations(attempt_id,node_id,worker_id,cpu_millis,memory_bytes,disk_bytes) VALUES($1,$2,$3,$4,$5,$6)", a.ID, node, worker, ReserveCPUMillis, ReserveMemoryBytes, ReserveDiskBytes); err != nil {
		return nil, false, err
	}
	if _, err = tx.Exec(ctx, "UPDATE workers SET state='busy',attempt_id=$2,state_since=CASE WHEN state='busy' THEN state_since ELSE clock_timestamp() END WHERE id=$1", worker, a.ID); err != nil {
		return nil, false, err
	}
	// Round-robin key: this project was served now.
	if _, err = tx.Exec(ctx, `INSERT INTO project_dispatch(project_id,last_dispatched_at,dispatch_count) VALUES($1,clock_timestamp(),1)
		ON CONFLICT(project_id) DO UPDATE SET last_dispatched_at=excluded.last_dispatched_at,dispatch_count=project_dispatch.dispatch_count+1`, r.ProjectID); err != nil {
		return nil, false, err
	}
	leased := map[string]any{"attempt_id": a.ID, "epoch": a.Epoch, "node_id": node, "worker_id": worker}
	if credential != nil {
		leased["source_credential"], leased["source_credential_host"] = credential, credentialHost
	}
	if err = appendEvent(ctx, tx, &r, "attempt.leased", leased, true); err != nil {
		return nil, false, err
	}
	resp := &nodeproto.ClaimResponse{
		Lease: nodeproto.Lease{RunID: r.ID, AttemptID: a.ID, WorkerID: worker, LeaseEpoch: a.Epoch, ExpiresAt: a.ExpiresAt.UTC(),
			ProjectRevision: r.ProjectRevision, SnapshotID: r.SnapshotID, RunVersion: r.Version},
		Job: claimedJob(&c, r.ProjectID),
	}
	// The service’s analysis offer follows the requesting web account.
	offer, err := analysisOffer(ctx, tx, r.ActorID)
	if err != nil {
		return nil, false, err
	}
	if c.pullRequest != nil && c.pullRequest.HeadFromFork() {
		// A fork's head never runs its repository code (A157); the job's
		// head_fork says why to the agents that know it.
		offer.BuildScripts = false
	}
	resp.Job.Offered = &offer
	switch c.source.Kind {
	case domain.SourceLocal:
		resp.Job.Source = nodeproto.JobSource{Kind: "local", SourceRootID: c.source.SourceRootID, RelativePath: c.source.RelativePath}
		if follows {
			if err := tx.QueryRow(ctx, "SELECT path FROM source_roots WHERE id=$1", c.source.SourceRootID).Scan(&resp.Job.Source.RootPath); err != nil {
				return nil, false, err
			}
		}
	case domain.SourceGit:
		resp.Job.Source = nodeproto.JobSource{Kind: "git", RepositoryURL: c.source.RepositoryURL, Branch: c.source.Branch, Host: c.gitHost}
		if personal {
			// The owner's account names the token file on the service
			// machine; the token itself never travels.
			resp.Job.Source.Credential = &nodeproto.JobCredential{Kind: nodeproto.CredentialPersonal, UserID: owner}
		}
		if c.pullRequest != nil {
			resp.Job.PullRequest = c.pullRequest.Job()
		}
	}
	if r.SnapshotID != nil {
		snap := nodeproto.JobSnapshot{ID: *r.SnapshotID}
		if err = tx.QueryRow(ctx, "SELECT manifest_digest,consistency,source_sha FROM snapshots WHERE id=$1", *r.SnapshotID).Scan(&snap.ManifestDigest, &snap.Consistency, &snap.SourceSHA); err != nil {
			return nil, false, err
		}
		snap.Kind = snapshotKind(snap.Consistency)
		resp.Job.Snapshot = &snap
	}
	return resp, true, nil
}

func snapshotKind(consistency string) string {
	if consistency == "git_commit" {
		return "git"
	}
	return "local"
}

// actorMayRun: enabled user who owns the project or is a runner/manager member.
func actorMayRun(ctx context.Context, tx pgx.Tx, actor, project, owner string) (bool, error) {
	var enabled bool
	if err := tx.QueryRow(ctx, "SELECT disabled_at IS NULL FROM users WHERE id=$1", actor).Scan(&enabled); err != nil {
		return false, err
	}
	if !enabled {
		return false, nil
	}
	if actor == owner {
		return true, nil
	}
	var role domain.Role
	err := tx.QueryRow(ctx, "SELECT role FROM project_members WHERE project_id=$1 AND user_id=$2", project, actor).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return role.Valid() && role.CanRun(), nil
}

// ArtifactUsageSQL is the controller artifact store accounting: the total size
// of the distinct contents the artifacts rows reference (finalized or
// announced) and that retention has not removed. The store is
// content-addressed, so one blob is counted once. Files the database does not
// reference (a crash between the blob write and its row, interrupted uploads
// under tmp/) are not counted; doctor measures the directory itself.
const ArtifactUsageSQL = `SELECT coalesce(sum(size_bytes),0)::bigint FROM (SELECT DISTINCT ON (sha256) sha256,size_bytes FROM artifacts WHERE content_removed_at IS NULL ORDER BY sha256) a`

// artifactQuotaReached reports whether the artifact accounting reached quota
// (nil = no limit).
func artifactQuotaReached(ctx context.Context, tx pgx.Tx, quota *int64) (bool, error) {
	if quota == nil {
		return false, nil
	}
	var used int64
	if err := tx.QueryRow(ctx, ArtifactUsageSQL).Scan(&used); err != nil {
		return false, err
	}
	return used >= *quota, nil
}
