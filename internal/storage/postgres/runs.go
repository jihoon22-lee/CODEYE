package postgres

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

type Run struct {
	ID, ProjectID, ActorID             string
	ProjectRevision                    int64
	SnapshotID                         *string
	Status                             domain.RunStatus
	Version, EventSequence, LeaseEpoch int64
	CreatedAt                          time.Time
}
type Event struct {
	Sequence, EntityVersion int64
	Type                    string
	Payload                 json.RawMessage
	// CreatedAt is the database time the event was recorded.
	CreatedAt time.Time
}

const runColumns = "id::text,project_id::text,actor_id::text,project_revision,snapshot_id::text,status,version,event_sequence,lease_epoch,created_at"

func (r *Run) targets() []any {
	return []any{&r.ID, &r.ProjectID, &r.ActorID, &r.ProjectRevision, &r.SnapshotID, &r.Status, &r.Version, &r.EventSequence, &r.LeaseEpoch, &r.CreatedAt}
}

func readRun(row pgx.Row) (Run, error) {
	var r Run
	err := row.Scan(r.targets()...)
	return r, err
}
func lockRun(ctx context.Context, tx pgx.Tx, id string) (Run, error) {
	return readRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM runs WHERE id=$1 FOR UPDATE", id))
}

// Lock order for every writer: project -> run -> attempt -> task rows.

// authorizeRun checks the actor against the run's project, then locks the run FOR UPDATE.
func authorizeRun(ctx context.Context, tx pgx.Tx, actor, id string, run bool) (Run, error) {
	project, err := runProject(ctx, tx, id)
	if err != nil {
		return Run{}, err
	}
	if err = requireProject(ctx, tx, actor, project, false, run); err != nil {
		return Run{}, err
	}
	return lockRun(ctx, tx, id)
}

// authorizeRunRead is authorizeRun for pure reads: the project is locked FOR SHARE
// and the run row is not locked.
func authorizeRunRead(ctx context.Context, tx pgx.Tx, actor, id string) (Run, error) {
	if _, err := authorizeRunProjectRead(ctx, tx, actor, id); err != nil {
		return Run{}, err
	}
	return readRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM runs WHERE id=$1", id))
}

// The event head bounds an SSE page. The role is checked in a separate
// statement after the project lock, even if the lock had to wait.
func authorizeRunProjectRead(ctx context.Context, tx pgx.Tx, actor, id string) (int64, error) {
	var project, owner string
	var head int64
	err := tx.QueryRow(ctx, `SELECT p.id::text,p.owner_id::text,r.event_sequence FROM projects p
		JOIN runs r ON r.project_id=p.id WHERE r.id=$1 AND p.deleted_at IS NULL FOR SHARE OF p`, id).Scan(&project, &owner, &head)
	if err != nil {
		return 0, err
	}
	if err := checkProjectRole(ctx, tx, actor, project, owner, false, false); err != nil {
		return 0, err
	}
	return head, nil
}

// runProject is safe to read unlocked because runs.project_id is immutable.
func runProject(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	var project string
	err := tx.QueryRow(ctx, "SELECT project_id::text FROM runs WHERE id=$1", id).Scan(&project)
	return project, err
}

// transitionRun moves the locked run to next and appends the event. A same-state
// call only appends the event. Moves outside domain.CanTransitionRun are refused,
// so stored status changes follow the domain table.
func transitionRun(ctx context.Context, tx pgx.Tx, r *Run, next domain.RunStatus, kind string, payload map[string]any) error {
	if r.Status != next {
		if !domain.CanTransitionRun(r.Status, next) {
			return domain.ErrConflict
		}
		if _, err := tx.Exec(ctx, "UPDATE runs SET status=$2 WHERE id=$1", r.ID, next); err != nil {
			return err
		}
		r.Status = next
	}
	return appendEvent(ctx, tx, r, kind, payload, true)
}
func appendEvent(ctx context.Context, tx pgx.Tx, r *Run, kind string, payload any, bump bool) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return domain.ErrInvalid
	}
	inc := int64(0)
	if bump {
		inc = 1
	}
	if err = tx.QueryRow(ctx, "UPDATE runs SET event_sequence=event_sequence+1,version=version+$2 WHERE id=$1 RETURNING event_sequence,version", r.ID, inc).Scan(&r.EventSequence, &r.Version); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO events(run_id,sequence,entity_version,type,payload,created_at) VALUES($1,$2,$3,$4,$5,clock_timestamp())", r.ID, r.EventSequence, r.Version, kind, encoded)
	return err
}
func (s *Store) Enqueue(ctx context.Context, actor, project, key string, body json.RawMessage) (Run, error) {
	if !validIDs(actor, project) || strings.TrimSpace(key) == "" || len(key) > 200 {
		return Run{}, domain.ErrInvalid
	}
	canonical, err := domain.CanonicalJSON(body)
	if err != nil {
		return Run{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Run, error) {
		return enqueueTx(ctx, tx, actor, project, key, canonical, nil, nil)
	})
}

// EnqueuePullRequest is Enqueue for a pull-request run: body is the client
// request (it names the pull request; the idempotency digest is of body)
// and pin the pull request the caller resolved through the provider API
// (domain.PullRequest), stored once in runs.pull_request. The project's
// current source must be the pin's Git repository; anything else is
// ErrInvalid. A replay with the same key and body returns the existing run
// and its original pin.
func (s *Store) EnqueuePullRequest(ctx context.Context, actor, project, key string, body json.RawMessage, pin domain.PullRequest) (Run, error) {
	if !validIDs(actor, project) || strings.TrimSpace(key) == "" || len(key) > 200 || pin.Validate() != nil {
		return Run{}, domain.ErrInvalid
	}
	canonical, err := domain.CanonicalJSON(body)
	if err != nil {
		return Run{}, domain.ErrInvalid
	}
	stored, err := pin.Marshal()
	if err != nil {
		return Run{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Run, error) {
		return enqueueTx(ctx, tx, actor, project, key, canonical, nil, stored)
	})
}

// ReplayRun checks a manual request before the caller contacts a provider.
// An empty run means the request has not been recorded yet. Enqueue checks
// again under the project lock after the provider returns.
func (s *Store) ReplayRun(ctx context.Context, actor, project, key string, body json.RawMessage) (Run, error) {
	if !validIDs(actor, project) || strings.TrimSpace(key) == "" || len(key) > 200 {
		return Run{}, domain.ErrInvalid
	}
	canonical, err := domain.CanonicalJSON(body)
	if err != nil {
		return Run{}, domain.ErrInvalid
	}
	digest := domain.Digest(canonical)
	return transaction(ctx, s, func(tx pgx.Tx) (Run, error) {
		if _, err := lockEnqueueProject(ctx, tx, actor, project); err != nil {
			return Run{}, err
		}
		return replayRun(ctx, tx, actor, project, key, digest)
	})
}

func replayRun(ctx context.Context, tx pgx.Tx, actor, project, key, digest string) (Run, error) {
	var r Run
	var stored string
	// The idempotency key and digest are immutable. The caller holds the
	// project lock and returns the committed run without changing it.
	err := tx.QueryRow(ctx, "SELECT "+runColumns+",request_digest FROM runs WHERE project_id=$1 AND actor_id=$2 AND idempotency_key=$3", project, actor, key).
		Scan(append(r.targets(), &stored)...)
	if err == pgx.ErrNoRows {
		return Run{}, nil
	}
	if err != nil {
		return Run{}, err
	}
	if stored != digest {
		return Run{}, domain.ErrConflict
	}
	return r, nil
}

type enqueueProject struct {
	revision int64
	archived bool
}

// Enqueues may share the project lock. Changes to permissions, archival,
// deletion and revision still take an exclusive lock.
func lockEnqueueProject(ctx context.Context, tx pgx.Tx, actor, project string) (enqueueProject, error) {
	var p enqueueProject
	var owner string
	err := tx.QueryRow(ctx, `SELECT owner_id::text,current_revision,archived_at IS NOT NULL
		FROM projects WHERE id=$1 AND deleted_at IS NULL FOR SHARE`, project).Scan(&owner, &p.revision, &p.archived)
	if err != nil {
		return p, err
	}
	return p, checkProjectRole(ctx, tx, actor, project, owner, false, true)
}

// RunOrigin is the non-manual trigger of a run.
type RunOrigin struct {
	ScheduleID   string
	ScheduledFor time.Time
	Webhook      bool
}

// enqueueTx is the one enqueue path for manual and scheduled runs: the
// actor's run permission is checked under the project lock, the request is
// stored canonically and the source is fixed only at acquire. The same
// (project, actor, key) with the same body returns the existing run; another
// body is ErrConflict. origin binds a scheduled run to its occurrence row,
// which must already exist in tx.
func enqueueTx(ctx context.Context, tx pgx.Tx, actor, project, key string, canonical json.RawMessage, origin *RunOrigin, pin json.RawMessage) (Run, error) {
	// Prepare the immutable parts before taking the project lock.
	digest := domain.Digest(canonical)
	var req struct {
		PullRequest *domain.PullRequestRef `json:"pull_request"`
		Profile     string                 `json:"profile"`
		Scope       struct {
			Kind string `json:"kind"`
		} `json:"scope"`
	}
	if json.Unmarshal(canonical, &req) != nil || (req.PullRequest != nil) != (pin != nil) {
		return Run{}, domain.ErrInvalid
	}
	var pr domain.PullRequest
	var err error
	if pin != nil {
		if pr, err = domain.ParsePullRequest(pin); err != nil || pr.Number != req.PullRequest.Number {
			return Run{}, domain.ErrInvalid
		}
	}
	var scheduleID *string
	var scheduledFor *time.Time
	payload := map[string]any{"status": domain.RunQueued, "trigger": TriggerManual}
	webhook := origin != nil && origin.Webhook
	if webhook {
		payload["trigger"] = TriggerWebhook
	} else if origin != nil {
		at := origin.ScheduledFor.UTC()
		scheduleID, scheduledFor = &origin.ScheduleID, &at
		payload["trigger"], payload["schedule_id"], payload["scheduled_for"] = TriggerSchedule, origin.ScheduleID, at
	}
	event, err := json.Marshal(payload)
	if err != nil {
		return Run{}, domain.ErrInvalid
	}
	detail := map[string]any{"profile": truncateAudit(req.Profile), "scope_kind": truncateAudit(req.Scope.Kind), "trigger": payload["trigger"]}
	if scheduleID != nil {
		detail["schedule_id"] = *scheduleID
	}
	if pin != nil {
		detail["pull_request"] = pr.Number
	}
	audit := userAudit(ctx, actor, AuditRunRequested).with(detail)
	raw, err := auditDetailJSON(ctx, audit)
	if err != nil {
		return Run{}, err
	}
	id := domain.NewID()
	p, err := lockEnqueueProject(ctx, tx, actor, project)
	if err != nil {
		return Run{}, err
	}
	if webhook {
		var enabled bool
		if err := tx.QueryRow(ctx, "SELECT disabled_at IS NULL FROM users WHERE id=$1 FOR SHARE", actor).Scan(&enabled); err != nil {
			return Run{}, err
		}
		if !enabled {
			return Run{}, domain.ErrForbidden
		}
	}
	_, offline := ctx.Value(offlineGitHostsKey{}).([]string)
	if p.archived || offline || pin != nil {
		// A replay keeps its original source even after a project change.
		if existing, err := replayRun(ctx, tx, actor, project, key, digest); err != nil || existing.ID != "" {
			return existing, err
		}
		if p.archived {
			return Run{}, ErrProjectArchived
		}
	}
	var pinText *string
	if offline || pin != nil {
		var sourceJSON, analysis []byte
		if err := tx.QueryRow(ctx, `SELECT config->'source',config->'analysis' FROM project_revisions
			WHERE project_id=$1 AND revision=$2`, project, p.revision).Scan(&sourceJSON, &analysis); err != nil {
			return Run{}, err
		}
		source, err := domain.ParseSource(sourceJSON)
		if err != nil {
			return Run{}, err
		}
		var gitHost string
		if source.Kind == domain.SourceGit {
			gitHost, _ = domain.RepositoryHost(source.RepositoryURL)
			if !freshGitAllowed(ctx, gitHost) {
				return Run{}, domain.ErrUnsupported
			}
		}
		if pin != nil {
			if !strings.EqualFold(gitHost, pr.Host) || !strings.EqualFold(domain.RepositoryPath(source.RepositoryURL), pr.Repository) {
				return Run{}, domain.ErrInvalid
			}
			if webhook {
				pr.Comment = domain.AnalysisChoicesOf(analysis, source.Kind).CommentOnPullRequest
				pin, err = pr.Marshal()
				if err != nil {
					return Run{}, err
				}
			}
			t := string(pin)
			pinText = &t
		}
	}
	pack, err := guide.Default()
	if err != nil {
		return Run{}, err
	}
	revision := domain.NewAnalysisRevision(pack.ReviewSHA256)
	r, err := readRun(tx.QueryRow(ctx, insertQueuedRunSQL, id, project, actor, key, digest, p.revision,
		string(canonical), scheduleID, scheduledFor, pinText, event, audit.kind, audit.action, requestIDFrom(ctx), raw, revision))
	if err != pgx.ErrNoRows {
		return r, err
	}
	// A concurrent enqueue won the unique key. READ COMMITTED needs a new
	// statement to see it. No event or audit row was written for the loser.
	r, err = replayRun(ctx, tx, actor, project, key, digest)
	if err == nil && r.ID == "" {
		return Run{}, domain.ErrConflict
	}
	return r, err
}

// The queued event is always the first, at the run's initial version.
// Both dependent writes consume only the inserted row, never a replay.
const insertQueuedRunSQL = `WITH queued AS (
	INSERT INTO runs(id,project_id,actor_id,idempotency_key,request_digest,project_revision,status,request,schedule_id,scheduled_for,pull_request,event_sequence,analysis_revision)
	VALUES($1,$2,$3,$4,$5,$6,'queued',$7::text::jsonb,$8,$9,$10::text::jsonb,1,
		CASE WHEN ($7::text::jsonb->>'profile')='stages' AND (SELECT review_workflow FROM scheduler_limits WHERE singleton)
		THEN $16::jsonb END)
	ON CONFLICT (project_id,actor_id,idempotency_key) DO NOTHING
	RETURNING id,project_id,actor_id,project_revision,snapshot_id,status,version,event_sequence,lease_epoch,created_at
), logged AS (
	INSERT INTO events(run_id,sequence,entity_version,type,payload)
	SELECT id,event_sequence,version,'run.queued',$11::jsonb FROM queued
), audited AS (
	INSERT INTO audit_events(actor_kind,actor_user_id,action,target_type,target_id,project_id,request_id,detail)
	SELECT $12,actor_id,$13,'run',id::text,project_id,$14,$15::text::jsonb FROM queued
)
SELECT ` + runColumns + ` FROM queued`

// Run triggers (RunView.Origin, run.queued payload).
const (
	TriggerManual   = "manual"
	TriggerSchedule = "schedule"
	TriggerWebhook  = "github_webhook"
)

func (s *Store) GetRun(ctx context.Context, actor, id string) (Run, error) {
	if !validIDs(actor, id) {
		return Run{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Run, error) { return authorizeRunRead(ctx, tx, actor, id) })
}
func (s *Store) Events(ctx context.Context, actor, id string, after int64, limit int) ([]Event, error) {
	if !validIDs(actor, id) || after < 0 || limit < 1 || limit > 1000 {
		return nil, domain.ErrInvalid
	}
	page, err := s.RunEvents(ctx, actor, id, after, limit)
	return page.Events, err
}

// EventPage is a slice of a run's event log and the run's latest sequence
// (Head), read in one transaction after the ACL check.
type EventPage struct {
	Head   int64
	Events []Event
}

// RunEvents returns up to limit events of a run after sequence after, for an
// actor who may read the run (SSE). Every call re-checks the project ACL.
func (s *Store) RunEvents(ctx context.Context, actor, id string, after int64, limit int) (EventPage, error) {
	if !validIDs(actor, id) || after < 0 || limit < 1 || limit > 1000 {
		return EventPage{}, domain.ErrInvalid
	}
	return lockedProjectRead(ctx, s, func(tx pgx.Tx) (EventPage, error) {
		head, err := authorizeRunProjectRead(ctx, tx, actor, id)
		if err != nil {
			return EventPage{}, err
		}
		out := EventPage{Head: head, Events: []Event{}}
		if after >= head {
			return out, nil
		}
		// A writer may append between the two statements. Deliver those
		// rows on the next poll, never beyond this page's advertised head.
		rows, err := tx.Query(ctx, `SELECT sequence,entity_version,type,payload,created_at FROM events
			WHERE run_id=$1 AND sequence>$2 AND sequence<=$3 ORDER BY sequence LIMIT $4`, id, after, head, limit)
		if err != nil {
			return EventPage{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var e Event
			if err := rows.Scan(&e.Sequence, &e.EntityVersion, &e.Type, &e.Payload, &e.CreatedAt); err != nil {
				return EventPage{}, err
			}
			e.CreatedAt = e.CreatedAt.UTC()
			out.Events = append(out.Events, e)
		}
		return out, rows.Err()
	})
}
func (s *Store) Cancel(ctx context.Context, actor, id string) (Run, error) {
	r, _, err := s.CancelRun(ctx, actor, id)
	return r, err
}

// CancelRun is Cancel that also reports whether this call changed the run.
// changed is false when the run was already terminal or already cancelling.
func (s *Store) CancelRun(ctx context.Context, actor, id string) (Run, bool, error) {
	if !validIDs(actor, id) {
		return Run{}, false, domain.ErrInvalid
	}
	type result struct {
		run     Run
		changed bool
	}
	out, err := transaction(ctx, s, func(tx pgx.Tx) (result, error) {
		r, err := authorizeRun(ctx, tx, actor, id, true)
		if err != nil {
			return result{run: r}, err
		}
		if r.Status.Terminal() || r.Status == domain.RunCancelRequested || r.Status == domain.RunCancelling {
			return result{run: r}, nil
		}
		if r.Status == domain.RunRecoveryRequired {
			return result{run: r}, domain.ErrConflict
		}
		next := domain.RunCancelRequested
		if r.Status == domain.RunQueued {
			var active bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM attempts WHERE run_id=$1 AND status!='released')", id).Scan(&active); err != nil {
				return result{run: r}, err
			}
			if active {
				return result{run: r}, domain.ErrConflict
			}
			next = domain.RunCancelled
		}
		if err = transitionRun(ctx, tx, &r, next, "run.cancel_requested", map[string]any{"status": next}); err != nil {
			return result{run: r}, err
		}
		e := userAudit(ctx, actor, AuditRunCancelRequested).target("run", r.ID).in(r.ProjectID).with(map[string]any{"status": string(next)})
		return result{run: r, changed: true}, writeAudit(ctx, tx, e)
	})
	return out.run, out.changed, err
}

// Retry requires a retained snapshot and confirmed cleanup; it never reacquires input.
func (s *Store) Retry(ctx context.Context, actor, id string, expected int64) (Run, error) {
	if !validIDs(actor, id) || expected < 1 {
		return Run{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Run, error) {
		r, err := authorizeRun(ctx, tx, actor, id, true)
		if err != nil {
			return r, err
		}
		if r.Version != expected || r.SnapshotID == nil || (r.Status != domain.RunFailed && r.Status != domain.RunCancelled) {
			return r, domain.ErrConflict
		}
		ok, err := pinnedRetryable(ctx, tx, r, false)
		if err != nil {
			return r, err
		}
		if !ok {
			return r, domain.ErrConflict
		}
		return r, requeuePinned(ctx, tx, &r)
	})
}

// pinnedRetryable reports whether the failed or cancelled run r (locked) can
// run again on its own snapshot: every attempt is released with confirmed
// cleanup and, when located is true, a live node (not revoked, heartbeat
// fresh) still holds the snapshot. A snapshot held only by a node that went
// silent would keep the run waiting for that node, so it is not "held". A run
// of a replaced analysis never does: its request cannot be dispatched.
func pinnedRetryable(ctx context.Context, tx pgx.Tx, r Run, located bool) (bool, error) {
	if r.SnapshotID == nil || (r.Status != domain.RunFailed && r.Status != domain.RunCancelled) {
		return false, nil
	}
	var unsafe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM attempts WHERE run_id=$1 AND (status!='released' OR cleanup_state!='confirmed'))
		OR EXISTS(SELECT 1 FROM runs WHERE id=$1 AND `+replacedProfileSQL+`)`, r.ID, domain.ReplacedProfiles).Scan(&unsafe); err != nil {
		return false, err
	}
	// The location rows are read FOR KEY SHARE: a node's snapshot release
	// (ReleaseNodeSnapshots) locks them FOR UPDATE before it checks which runs
	// still need the snapshot, so either the release sees this run queued and
	// keeps the copy, or this read waits for the release and finds the rows
	// gone (the retry is then a new run that acquires the source again).
	rows, err := tx.Query(ctx, `SELECT l.node_id::text FROM snapshot_locations l JOIN nodes n ON n.id=l.node_id WHERE l.snapshot_id=$1 AND n.revoked_at IS NULL
		AND n.last_heartbeat_at>clock_timestamp()-$2*interval '1 millisecond' FOR KEY SHARE OF l`, *r.SnapshotID, NodeStaleAfter.Milliseconds())
	if err != nil {
		return false, err
	}
	holders, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return false, err
	}
	return !unsafe && (len(holders) > 0 || !located), nil
}

// requeuePinned queues the locked run r again on its fixed snapshot.
func requeuePinned(ctx context.Context, tx pgx.Tx, r *Run) error {
	// The logical tasks restart: the previous attempt's reasons and times stay
	// in task_executions and events, not on the queued task (stage is kept).
	if _, err := tx.Exec(ctx, "UPDATE tasks SET status='queued',version=version+1,reason=NULL,started_at=NULL,finished_at=NULL WHERE run_id=$1", r.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE runs SET status='queued' WHERE id=$1", r.ID); err != nil {
		return err
	}
	r.Status = domain.RunQueued
	return appendEvent(ctx, tx, r, "run.retried", map[string]any{"snapshot_id": r.SnapshotID}, true)
}

// stagedRequest is the stored request with the staged analysis in the place of
// a replaced one, and whether it had one; everything else stays as it was.
func stagedRequest(request json.RawMessage) (json.RawMessage, bool, error) {
	var fields map[string]json.RawMessage
	var profile string
	if err := json.Unmarshal(request, &fields); err != nil {
		return nil, false, err
	}
	if json.Unmarshal(fields["profile"], &profile) != nil || !slices.Contains(domain.ReplacedProfiles, profile) {
		return request, false, nil
	}
	fields["profile"] = json.RawMessage(`"` + domain.ProfileStages + `"`)
	out, err := json.Marshal(fields)
	return out, true, err
}

// Ways RetryRun ran a run again.
const (
	// RetrySameRun: the failed or cancelled run itself was queued again on
	// its fixed snapshot (Retry).
	RetrySameRun = "same_run"
	// RetryNewRun: a new run of the project with the same request was queued;
	// it acquires the current source.
	RetryNewRun = "new_run"
)

// RetryRun runs a finished run again for an actor who may run the project
// (POST /runs/{id}/retry). A failed or cancelled run whose snapshot a node
// still holds, with every attempt cleaned up, is queued again on that
// snapshot (Retry). Any other failed, cancelled, partial, completed or
// skipped run gets a new run with the same request that acquires the source
// anew. The new run is a manual one, so a skipped run's retry analyses even if
// nothing changed (A97). A run of a replaced analysis (domain.ReplacedProfiles)
// always gets a new run: the staged analysis of the same scope. Repeating the call for the same run version returns
// the same new run. A run that has not finished, or that needs recovery, is
// ErrConflict. Both ways record run.requested.
func (s *Store) RetryRun(ctx context.Context, actor, id string) (Run, string, error) {
	if !validIDs(actor, id) {
		return Run{}, "", domain.ErrInvalid
	}
	type result struct {
		run Run
		how string
	}
	out, err := transaction(ctx, s, func(tx pgx.Tx) (result, error) {
		r, err := authorizeRun(ctx, tx, actor, id, true)
		if err != nil {
			return result{run: r}, err
		}
		switch r.Status {
		// A skipped run has no snapshot: its retry is a new run that always
		// analyses (the user's way to force one, A97).
		case domain.RunFailed, domain.RunCancelled, domain.RunPartial, domain.RunCompleted, domain.RunSkipped:
		default:
			return result{run: r}, domain.ErrConflict
		}
		if err := requireUnarchived(ctx, tx, r.ProjectID); err != nil {
			return result{run: r}, err
		}
		// The same run again keeps its project revision; after the project's
		// configuration changed (its analysis choices), a new run follows it.
		var current int64
		if err := tx.QueryRow(ctx, "SELECT current_revision FROM projects WHERE id=$1", r.ProjectID).Scan(&current); err != nil {
			return result{run: r}, err
		}
		if ok, err := pinnedRetryable(ctx, tx, r, true); err != nil {
			return result{run: r}, err
		} else if ok && current == r.ProjectRevision {
			if err := requeuePinned(ctx, tx, &r); err != nil {
				return result{run: r}, err
			}
			e := userAudit(ctx, actor, AuditRunRequested).target("run", r.ID).in(r.ProjectID).with(map[string]any{"trigger": "retry", "status": string(r.Status)})
			return result{r, RetrySameRun}, writeAudit(ctx, tx, e)
		}
		var request, pin []byte
		if err := tx.QueryRow(ctx, "SELECT request,pull_request FROM runs WHERE id=$1", r.ID).Scan(&request, &pin); err != nil {
			return result{run: r}, err
		}
		if request == nil {
			// A run from before requests were stored cannot be repeated.
			return result{run: r}, domain.ErrConflict
		}
		staged, replaced, err := stagedRequest(request)
		if err != nil {
			return result{run: r}, domain.ErrConflict
		}
		canonical, err := domain.CanonicalJSON(staged)
		if err != nil {
			return result{run: r}, domain.ErrConflict
		}
		key := "retry:" + r.ID + ":" + strconv.FormatInt(r.Version, 10)
		if replaced {
			// A retry of this version from before the replacement has its own
			// key and its own request.
			key += ":" + domain.ProfileStages
		}
		// A pull-request run runs again on the same pinned head; a new head
		// is a new request of the pull request.
		next, err := enqueueTx(ctx, tx, actor, r.ProjectID, key, canonical, nil, pin)
		return result{next, RetryNewRun}, err
	})
	return out.run, out.how, err
}
