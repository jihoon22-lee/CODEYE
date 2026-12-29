package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/progress"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

type runAck struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Version int64  `json:"version"`
	URL     string `json:"url"`
}

func ackOf(r postgres.Run) runAck {
	return runAck{r.ID, string(r.Status), r.Version, apiPrefix + "/runs/" + r.ID}
}

func validIdempotencyKey(k string) bool {
	if k == "" || len(k) > maxIdempotency {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < 0x21 || k[i] > 0x7e {
			return false
		}
	}
	return true
}

func (s *Server) createRun(q *request) {
	key := q.r.Header.Get("Idempotency-Key")
	if !validIdempotencyKey(key) {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "Idempotency-Key header must be 1..200 visible ASCII characters", false)
		return
	}
	body, ok := q.readBody()
	if !ok {
		return
	}
	req, body, err := domain.DecodeRunRequest(body)
	if err != nil {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "body must be a run request object", false)
		return
	}
	if err := req.Validate(); err != nil {
		s.storeError(q, err)
		return
	}
	var run postgres.Run
	if req.PullRequest != nil {
		ctx, cancel := q.ctx()
		run, err = s.store.ReplayRun(ctx, q.session.UserID, q.params[0], key, body)
		cancel()
		if err == nil && run.ID == "" {
			pin, ok := s.pinPullRequest(q, q.params[0], *req.PullRequest)
			if !ok {
				return
			}
			ctx, cancel := q.ctx()
			defer cancel()
			run, err = s.store.EnqueuePullRequest(ctx, q.session.UserID, q.params[0], key, body, pin)
		}
	} else {
		ctx, cancel := q.ctx()
		defer cancel()
		run, err = s.store.Enqueue(ctx, q.session.UserID, q.params[0], key, body)
	}
	if err != nil {
		if errors.Is(err, postgres.ErrProjectArchived) {
			s.storeError(q, err)
		} else if errors.Is(err, domain.ErrConflict) {
			writeError(q.w, q.r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key was already used with a different body", false)
		} else {
			s.storeError(q, err)
		}
		return
	}
	ack := ackOf(run)
	q.w.Header().Set("Location", ack.URL)
	writeJSON(q.w, http.StatusAccepted, ack)
}

// progressView keeps the run-status fields (stage is the run status), adds the
// stage view computed exactly like the project activity and the plan
// revision and weighted estimate (progress.Plan, same computation).
type progressView struct {
	Agents           *postgres.AgentCounts `json:"agents,omitempty"`
	Stage            string                `json:"stage"`
	PlanRevision     *int                  `json:"plan_revision"`
	CompletedTasks   int64                 `json:"completed_tasks"`
	TotalTasks       *int64                `json:"total_tasks"`
	EstimatedPercent *float64              `json:"estimated_percent"`
	PlannedWeight    *int                  `json:"planned_weight"`
	FinishedWeight   *int                  `json:"finished_weight"`
	WeightBasis      *string               `json:"weight_basis"`
	PlanChanges      []planChangeView      `json:"plan_changes"`
	WaitingReason    *string               `json:"waiting_reason"`
	Detail           string                `json:"detail"`
	Stages           []stageView           `json:"stages"`
	Phases           []progress.Phase      `json:"phases,omitempty"`
	LastEventAt      *time.Time            `json:"last_event_at"`
	CheckedAt        time.Time             `json:"checked_at"`
}

// planChangeView explains one plan revision after the first: which task
// (stage, weight) was added after the plan was fixed and the denominator
// after it.
type planChangeView struct {
	Revision      int        `json:"revision"`
	Reason        string     `json:"reason"`
	Stage         *string    `json:"stage"`
	Weight        int        `json:"weight"`
	PlannedWeight int        `json:"planned_weight"`
	RecordedAt    *time.Time `json:"recorded_at"`
}

// triggerView says why a run exists.
type triggerView struct {
	Kind         string     `json:"kind"`
	ScheduleID   *string    `json:"schedule_id,omitempty"`
	ScheduledFor *time.Time `json:"scheduled_for,omitempty"`
}

type runView struct {
	AnalysisRevision *domain.AnalysisRevision `json:"analysis_revision,omitempty"`
	ID               string                   `json:"id"`
	ProjectID        string                   `json:"project_id"`
	Status           string                   `json:"status"`
	Version          int64                    `json:"version"`
	EventSequence    int64                    `json:"event_sequence"`
	Trigger          triggerView              `json:"trigger"`
	// CreatedAt, StartedAt, FinishedAt and DurationSeconds mean what they
	// mean in the run list (RunListItem), so the run screen and the history
	// show the same times for one run.
	CreatedAt       time.Time      `json:"created_at"`
	StartedAt       *time.Time     `json:"started_at"`
	FinishedAt      *time.Time     `json:"finished_at"`
	DurationSeconds *int64         `json:"duration_seconds"`
	SnapshotID      *string        `json:"snapshot_id"`
	QualityVerdict  *string        `json:"quality_verdict"`
	Report          *runReportView `json:"report"`
	Progress        progressView   `json:"progress"`
	// RawEvidenceRemovedAt: retention removed raw tool output of this run
	// (the report is unchanged; docs/OPERATIONS.md#보존-정리).
	RawEvidenceRemovedAt *time.Time `json:"raw_evidence_removed_at"`
	// PullRequest is set for a pull-request run only.
	PullRequest *pullRequestView `json:"pull_request,omitempty"`
	// Skip is set for a skipped run only: the reason and the run whose
	// report still stands (A97).
	Skip *runSkipView `json:"skip,omitempty"`
	// InputsReason is why the run analysed instead of skipping as unchanged
	// (A97): a code, null when it skipped or has not decided yet.
	InputsReason *string `json:"inputs_reason"`
	// OperatorRecoveries lists the operator's confirmations of this run's
	// attempts and what the node that ran each answered (A110). Absent when
	// no operator confirmed a recovery of the run.
	OperatorRecoveries []operatorRecoveryView `json:"operator_recoveries,omitempty"`
	// SourceCredential is which credential the run's Git fetch used or was
	// to use (A128); null for a folder source and before any claim.
	SourceCredential *sourceCredentialView `json:"source_credential"`
	// Recovery says why a recovery_required run waits for a person
	// (A139); absent for every other status.
	Recovery *recoveryView `json:"recovery,omitempty"`
}

// recoveryView is the attempt a recovery_required run waits on and why.
// cause is lease_expired (the node stopped answering) or
// cleanup_unconfirmed (the node reported the end but could not confirm that
// every program it started had ended); cleanup_notes are the node's closed
// codes for the latter, each with the task whose process it concerns when
// there is one, and empty when no reason was recorded. on_confirm is what
// confirming the cleanup does (A140): finish (the attempt finished with
// results; the run ends with them and its report, nothing runs again) or
// retry (the run is failed and queued again).
type recoveryView struct {
	AttemptID    string                  `json:"attempt_id"`
	Cause        string                  `json:"cause"`
	CleanupNotes []nodeproto.CleanupNote `json:"cleanup_notes"`
	OnConfirm    string                  `json:"on_confirm"`
}

// sourceCredentialView names the kind (personal: the project owner's
// personal token, platform, none; unknown: a node other than the service's
// agent fetched with its own machine's credentials) and the Git host; never
// a token or an account.
type sourceCredentialView struct {
	Kind string `json:"kind"`
	Host string `json:"host"`
}

// operatorRecoveryView is one confirmation: node_state is pending (the node
// has not answered), acknowledged (its journal no longer protects the
// attempt's working copy), recovery_processes_alive, unverifiable or rejected
// (node_code says why). verification says how the node checked its recorded
// processes. node_id, node_name and lease_epoch name infrastructure, which
// the run view shows a project member nowhere else, so only an
// administrator (and the operator CLI) receives them.
type operatorRecoveryView struct {
	AttemptID      string     `json:"attempt_id"`
	RunID          string     `json:"run_id"`
	NodeID         string     `json:"node_id,omitempty"`
	NodeName       *string    `json:"node_name,omitempty"`
	LeaseEpoch     int64      `json:"lease_epoch,omitempty"`
	ConfirmedAt    time.Time  `json:"confirmed_at"`
	NodeState      string     `json:"node_state"`
	NodeCode       *string    `json:"node_code"`
	Verification   *string    `json:"verification"`
	ProcessesAlive int        `json:"processes_alive"`
	AnsweredAt     *time.Time `json:"answered_at"`
}

func operatorRecoveryViews(in []postgres.OperatorRecovery, admin bool) []operatorRecoveryView {
	var out []operatorRecoveryView
	for _, o := range in {
		v := operatorRecoveryView{AttemptID: o.AttemptID, RunID: o.RunID, ConfirmedAt: o.ConfirmedAt,
			NodeState: o.NodeState, NodeCode: o.NodeCode, Verification: o.Verification, ProcessesAlive: o.ProcessesAlive, AnsweredAt: o.AnsweredAt}
		if admin {
			v.NodeID, v.NodeName, v.LeaseEpoch = o.NodeID, o.NodeName, o.LeaseEpoch
		}
		out = append(out, v)
	}
	return out
}

// runSkipView explains a skipped run. BasisReport is the basis run's newest
// report revision now, null once that run or report is gone.
type runSkipView struct {
	Reason      string         `json:"reason"`
	BasisRunID  string         `json:"basis_run_id"`
	BasisReport *basisRevision `json:"basis_report"`
}

type basisRevision struct {
	Revision int    `json:"revision"`
	URL      string `json:"url"`
}

// runReportView points at the newest published report revision. Its quality
// verdict comes from that stored report, never from the run status alone.
type runReportView struct {
	Revision int    `json:"revision"`
	Status   string `json:"status"`
	SHA256   string `json:"sha256"`
	URL      string `json:"url"`
}

func (s *Server) getRun(q *request) {
	ctx, cancel := q.ctx()
	defer cancel()
	v, err := s.store.GetRunView(ctx, q.session.UserID, q.params[0])
	if err != nil {
		s.storeError(q, err)
		return
	}
	writeJSON(q.w, http.StatusOK, runViewOf(v, q.session.IsAdmin))
}

// RunDocument is the GET /runs/{id} body of v, for the operator CLI.
func RunDocument(v postgres.RunView) any { return runViewOf(v, true) }

// runViewOf is the GET /runs/{id} body; the SSE run.view event carries the
// same document.
func runViewOf(v postgres.RunView, admin bool) runView {
	out := runView{ID: v.ID, ProjectID: v.ProjectID, Status: string(v.Status), Version: v.Version, EventSequence: v.EventSequence, SnapshotID: v.SnapshotID,
		CreatedAt: v.CreatedAt.UTC(), StartedAt: v.StartedAt,
		Trigger:              triggerView{Kind: postgres.TriggerManual},
		Progress:             progressView{Stage: string(v.Status), CompletedTasks: v.CompletedTasks, LastEventAt: v.Stages.LastEventAt, CheckedAt: v.Stages.CheckedAt},
		RawEvidenceRemovedAt: v.RawEvidenceRemovedAt,
		PullRequest:          pullRequestViewOf(v.PullRequest),
		InputsReason:         v.InputsReason, OperatorRecoveries: operatorRecoveryViews(v.OperatorRecoveries, admin)}
	if c := v.SourceCredential; c != nil {
		out.SourceCredential = &sourceCredentialView{Kind: c.Kind, Host: c.Host}
	}
	if rec := v.Recovery; rec != nil {
		out.Recovery = &recoveryView{AttemptID: rec.AttemptID, Cause: rec.Cause, CleanupNotes: append([]nodeproto.CleanupNote{}, rec.CleanupNotes...), OnConfirm: rec.OnConfirm}
	}
	if k := v.Skip; k != nil {
		out.Skip = &runSkipView{Reason: k.Reason, BasisRunID: k.BasisRunID}
		if k.BasisReportRevision != nil {
			out.Skip.BasisReport = &basisRevision{Revision: *k.BasisReportRevision,
				URL: apiPrefix + "/runs/" + k.BasisRunID + "/report?revision=" + strconv.Itoa(*k.BasisReportRevision)}
		}
	}
	if o := v.Origin; o != nil {
		if o.Webhook {
			out.Trigger = triggerView{Kind: postgres.TriggerWebhook}
		} else {
			id, at := o.ScheduleID, o.ScheduledFor
			out.Trigger = triggerView{Kind: postgres.TriggerSchedule, ScheduleID: &id, ScheduledFor: &at}
		}
	}
	// The run's last event is its end once the status is final.
	if v.Status.Terminal() && v.Stages.LastEventAt != nil {
		out.FinishedAt = v.Stages.LastEventAt
		if v.StartedAt != nil && !v.Stages.LastEventAt.Before(*v.StartedAt) {
			secs := int64(v.Stages.LastEventAt.Sub(*v.StartedAt) / time.Second)
			out.DurationSeconds = &secs
		}
	}
	detail, stages := stagesOf(&v.Stages.View)
	out.Progress.Detail, out.Progress.Stages = *detail, stages
	out.Progress.Phases = v.Stages.Phases
	out.AnalysisRevision, out.Progress.Agents = v.AnalysisRevision, v.Agents
	plan := v.Stages.View.Plan
	out.Progress.PlanRevision, out.Progress.EstimatedPercent, out.Progress.PlannedWeight = plan.Revision, plan.EstimatedPercent, plan.PlannedWeight
	out.Progress.PlanChanges = []planChangeView{}
	if plan.Revision != nil {
		finished, basis := plan.FinishedWeight, plan.WeightBasis
		out.Progress.FinishedWeight, out.Progress.WeightBasis = &finished, &basis
	}
	for _, c := range plan.Changes {
		var stage *string
		if c.Stage != "" {
			st := string(c.Stage)
			stage = &st
		}
		out.Progress.PlanChanges = append(out.Progress.PlanChanges, planChangeView{Revision: c.Revision, Reason: c.Reason, Stage: stage, Weight: c.Weight, PlannedWeight: c.PlannedWeight, RecordedAt: c.At})
	}
	if v.TotalTasks > 0 {
		total := v.TotalTasks
		out.Progress.TotalTasks = &total
	}
	if r := v.LatestReport; r != nil {
		verdict := r.QualityVerdict
		out.QualityVerdict = &verdict
		out.Report = &runReportView{Revision: r.Revision, Status: r.Status, SHA256: r.BodySHA256, URL: apiPrefix + "/runs/" + v.ID + "/report?revision=" + strconv.Itoa(r.Revision)}
	}
	// A queued run's reason is derived by the store from enrolled nodes,
	// capabilities, grants, snapshot locations and limits (never predicted).
	if v.Status == domain.RunQueued {
		out.Progress.WaitingReason = v.WaitingReason
	}
	return out
}

// retryAck is the runs.retry answer: the run that runs again (the same run
// on its snapshot, or a new run of the project) and which of the two.
type retryAck struct {
	runAck
	Retry string `json:"retry"`
}

// retryRun runs a finished run again (Store.RetryRun). The client follows
// the returned run, which may be a new one.
func (s *Server) retryRun(q *request) {
	ctx, cancel := q.ctx()
	defer cancel()
	run, how, err := s.store.RetryRun(ctx, q.session.UserID, q.params[0])
	if err != nil {
		if errors.Is(err, postgres.ErrProjectArchived) {
			s.storeError(q, err)
		} else if errors.Is(err, domain.ErrConflict) {
			writeError(q.w, q.r, http.StatusConflict, "RUN_NOT_FINISHED", "only a finished run can run again (failed, cancelled, partial, completed or skipped)", false)
		} else {
			s.storeError(q, err)
		}
		return
	}
	ack := ackOf(run)
	q.w.Header().Set("Location", ack.URL)
	writeJSON(q.w, http.StatusAccepted, retryAck{ack, how})
}

func (s *Server) cancelRun(q *request) {
	ctx, cancel := q.ctx()
	defer cancel()
	run, changed, err := s.store.CancelRun(ctx, q.session.UserID, q.params[0])
	if err != nil {
		s.storeError(q, err)
		return
	}
	status := http.StatusOK
	if changed {
		status = http.StatusAccepted
	}
	writeJSON(q.w, status, ackOf(run))
}
