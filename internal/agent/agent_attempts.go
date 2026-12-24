package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// leaseLost: stop new tasks and cancel; the worker's complete will be
// rejected as stale and its real cleanup is reported via the heartbeat.
func (ag *Agent) leaseLost(att *activeAttempt, why string) {
	att.mu.Lock()
	if att.stale {
		att.mu.Unlock()
		return
	}
	att.stale = true
	att.mu.Unlock()
	ag.log("warn", "lease_lost", "attempt_id", att.lease.AttemptID, "why", why)
	ag.mu.Lock()
	defer ag.mu.Unlock()
	for _, w := range ag.workers {
		if w.att == att {
			go func() { _ = w.conn.Send(&workerproto.StopNewTasks{Reason: "lease_margin"}) }()
			ag.sendCancelLocked(w, att, workerproto.CancelLeaseLost)
		}
	}
}

// watch renews the lease; a monotonic deadline of lease−margin since the
// last successful renewal triggers lease loss even if the network hangs.
func (ag *Agent) watch(ctx context.Context, w *workerProc, att *activeAttempt) {
	interval := ag.heartbeatInterval()
	limit := ag.leaseDuration(att.lease) - ag.leaseMargin()
	t := time.NewTicker(interval / 2)
	defer t.Stop()
	nextRenew := time.Now().Add(interval)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		att.mu.Lock()
		elapsed := time.Since(att.lastRenew)
		att.mu.Unlock()
		if elapsed >= limit {
			ag.leaseLost(att, "lease_margin")
			return
		}
		if time.Now().Before(nextRenew) {
			continue
		}
		nextRenew = time.Now().Add(interval)
		sent := time.Now()
		timeout := interval
		if left := limit - elapsed; left < timeout {
			timeout = left // never let a hung renewal overshoot lease − margin
		}
		rctx, cancel := context.WithTimeout(ctx, timeout)
		resp, err := ag.client.AttemptHeartbeat(rctx, att.lease.AttemptID, nodeproto.AttemptHeartbeatRequest{WorkerID: w.id, LeaseEpoch: att.lease.LeaseEpoch})
		cancel()
		if ctx.Err() != nil {
			return
		}
		switch {
		case err == nil:
			att.mu.Lock()
			att.lastRenew = sent
			att.mu.Unlock()
			if resp.CancelRequested {
				ag.mu.Lock()
				ag.sendCancelLocked(w, att, workerproto.CancelRunRequested)
				ag.mu.Unlock()
			}
		case IsStale(err):
			ag.leaseLost(att, "stale_attempt")
			return
		}
	}
}

// untilAnswered repeats an idempotent request of the attempt while the
// controller does not answer. The attempt keeps its lease through such a
// stall, so giving up earlier would lose it to a stall it survives. Once the
// lease is lost only the first tries are made.
func (ag *Agent) untilAnswered(att *activeAttempt, fn func() error) error {
	end := time.Now().Add(ag.leaseDuration(att.lease))
	for {
		err := retry(ag.ctx, 6, fn)
		if err == nil || permanent(err) || ag.ctx.Err() != nil || att.isStale() || !time.Now().Before(end) {
			return err
		}
	}
}

// claimIdle starts a claim for each idle, controller-registered worker that
// advertised at least one handler. A worker without handlers never claims.
func (ag *Agent) claimIdle() {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	if ag.shutting || ag.sweeping {
		return
	}
	for _, w := range ag.workers {
		if w.state != nodeproto.WorkerIdle || w.att != nil || w.claimInFlight || w.draining || !w.registered || len(w.handlers) == 0 {
			continue
		}
		w.registered = false // one claim per idle report; re-armed by the next heartbeat
		w.claimInFlight = true
		ag.claiming++
		if w.claimKey == "" {
			// A key without a definitive answer is reused, so a claim that
			// committed but whose response was lost is replayed, not leaked.
			w.claimSeq++
			w.claimKey = fmt.Sprintf("%s:%s-%d", w.id, ag.boot, w.claimSeq)
		}
		go ag.claimFor(w, w.claimKey)
	}
}

// claimAnswered, set only by tests, runs after a claim answer carrying a
// lease and before that lease is journaled and installed: the window in which
// a heartbeat still reports the worker idle.
var claimAnswered func(workerID string)

func (ag *Agent) claimFor(w *workerProc, key string) {
	defer func() {
		ag.mu.Lock()
		ag.claiming--
		w.claimInFlight = false
		ag.mu.Unlock()
		ag.kick()
	}()
	sent := time.Now()
	var resp *nodeproto.ClaimResponse
	err := retry(ag.ctx, 5, func() error {
		var e error
		resp, e = ag.client.Claim(ag.ctx, w.id, key)
		return e
	})
	var ae *APIError
	if err == nil || errors.As(err, &ae) {
		// Definitive HTTP answer (200/204/4xx/5xx): the key is consumed.
		ag.mu.Lock()
		w.claimKey = ""
		ag.mu.Unlock()
	}
	if err != nil || resp == nil {
		if err != nil {
			ag.log("warn", "claim_failed", "worker_id", w.id, "reply_code", replyCode(err))
		}
		// Re-armed by the next heartbeat that reports the worker idle.
		return
	}
	l := resp.Lease
	if l.WorkerID != w.id || !domain.ValidID(l.AttemptID) {
		ag.log("error", "claim_mismatch", "worker_id", w.id)
		return
	}
	if claimAnswered != nil {
		claimAnswered(w.id)
	}
	ag.mu.Lock()
	held := w.att
	ag.mu.Unlock()
	if held != nil {
		if held.lease.AttemptID == l.AttemptID && held.lease.LeaseEpoch == l.LeaseEpoch {
			// A replay of the lease the worker already runs: nothing to do.
			ag.log("warn", "claim_replayed_held_lease", "attempt_id", l.AttemptID, "worker_id", w.id)
			return
		}
		// A worker runs one attempt at a time. The controller believes this
		// worker owns the second lease, so it is ended at once as failed with
		// cleanup confirmed (nothing ran) rather than left to expire into
		// recovery_required.
		ag.log("error", "claim_for_busy_worker", "attempt_id", l.AttemptID, "worker_id", w.id, "held_attempt_id", held.lease.AttemptID)
		reason := "worker_busy"
		req := nodeproto.CompleteRequest{WorkerID: w.id, LeaseEpoch: l.LeaseEpoch, Outcome: nodeproto.OutcomeFailed, CleanupState: nodeproto.CleanupConfirmed, Reason: &reason}
		if err := retry(ag.ctx, 4, func() error {
			_, e := ag.client.Complete(ag.ctx, l.AttemptID, req)
			return e
		}); err != nil {
			ag.log("warn", "complete_rejected", "attempt_id", l.AttemptID, "reply_code", replyCode(err))
		}
		return
	}
	att := &activeAttempt{lease: l, job: resp.Job, artifactIDs: map[string]string{}, lastRenew: sent}
	if err := ag.journal.Append(Record{Kind: RecAttemptAssigned, AttemptID: l.AttemptID, WorkerID: w.id, RunID: l.RunID, Epoch: l.LeaseEpoch}); err != nil {
		// Cannot journal: do not dispatch. Nothing ran, cleanup is confirmed.
		reason := "journal_unavailable"
		_, _ = ag.client.Complete(ag.ctx, l.AttemptID, nodeproto.CompleteRequest{WorkerID: w.id, LeaseEpoch: l.LeaseEpoch, Outcome: nodeproto.OutcomeFailed, CleanupState: nodeproto.CleanupConfirmed, Reason: &reason})
		return
	}
	wctx, stop := context.WithCancel(ag.ctx)
	att.stopWatch = stop
	ag.mu.Lock()
	w.att = att
	w.state = nodeproto.WorkerBusy
	ag.mu.Unlock()
	ag.log("info", "attempt_claimed", "attempt_id", l.AttemptID, "worker_id", w.id, "run_id", l.RunID)
	go ag.watch(wctx, w, att)
	if err := w.conn.Send(ag.buildJob(att)); err != nil {
		ag.log("warn", "job_dispatch_failed", "attempt_id", l.AttemptID)
		_ = w.stdin.Close() // worker exit handling reconciles and completes
	}
}

// buildJob resolves the job source from the agent's private configuration.
func (ag *Agent) buildJob(att *activeAttempt) *workerproto.Job {
	l, j := att.lease, att.job
	scope, _ := json.Marshal(j.Scope)
	res, _ := json.Marshal(j.Resources)
	job := &workerproto.Job{Attempt: workerproto.AttemptRef{ID: l.AttemptID, RunID: l.RunID, Epoch: l.LeaseEpoch}, Profile: j.Profile, Scope: scope, Resources: res, RunVersion: l.RunVersion, Source: workerproto.JobSource{Kind: j.Source.Kind}}
	job.SourceExcerptEditions = j.SourceExcerptEditions
	if domain.ValidID(j.ProjectID) {
		job.ProjectID = j.ProjectID
		job.GoBuildCacheRefused = ag.goBuildCacheRefusal()
	}
	// The node's own upper bound: the operator's per-root grants, or
	// everything under the project policy.
	nodeModel, nodeCode := ag.cfg.ProjectAnalysisPolicy, ag.cfg.ProjectAnalysisPolicy
	switch j.Source.Kind {
	case "local":
		nodeModel = nodeModel || ag.cfg.ModelSourceRoots[j.Source.SourceRootID]
		nodeCode = nodeCode || ag.cfg.RepositoryCodeSourceRoots[j.Source.SourceRootID]
		job.Source.ApprovedRoot = ag.cfg.SourceRoots[j.Source.SourceRootID]
		if job.Source.ApprovedRoot == "" && ag.cfg.ControllerSources && filepath.IsAbs(j.Source.RootPath) {
			// A root the administrator added in the web after this agent
			// started: the controller on this machine names its path.
			job.Source.ApprovedRoot = filepath.Clean(j.Source.RootPath)
		}
		job.Source.RelativePath = j.Source.RelativePath
		job.Source.ProtectedDirs = ag.cfg.ProtectedDirs
	case "git":
		job.Source.RepositoryURL, job.Source.Branch = j.Source.RepositoryURL, j.Source.Branch
		if github.HostAllowed(j.Source.Host, ag.cfg.Offline, ag.cfg.GitHosts) {
			if ag.cfg.ControllerSources || slices.Contains(ag.cfg.GitHosts, j.Source.Host) {
				job.Source.AllowedHost = j.Source.Host
			}
		}
		job.Source.RepositoryURL, job.Source.AllowedLocalRoot = testGitMirror(job.Source.RepositoryURL, job.Source.AllowedHost)
		job.PullRequest = j.PullRequest
		if c := j.Source.Credential; c != nil {
			// The owner's personal token (A128): the worker gets the path of
			// that one account's file, and only on the service's own agent.
			// Any other node, or a credential it does not know, gets no file
			// and the fetch fails instead of using another credential.
			job.Source.CredentialKind = workerproto.CredentialPersonal
			if c.Kind == nodeproto.CredentialPersonal && ag.cfg.ControllerSources {
				job.Source.CredentialFile = github.UserCredentialFile(ag.cfg.GitUserCredentialDir, c.UserID)
			}
		}
	}
	// The project's own choices; a job from a controller that sends none
	// gets the defaults.
	choices := domain.DefaultAnalysisChoices(domain.SourceKind(j.Source.Kind))
	if j.Analysis != nil {
		choices = *j.Analysis
	}
	offer := nodeproto.AnalysisOffer{ModelReview: true, BuildScripts: true}
	if j.Offered != nil {
		offer = *j.Offered
	}
	// Fetching dependencies needs the operator's switch and the project's
	// choice, on every node.
	job.AllowDependencyFetch = ag.cfg.DependencyFetch && choices.FetchDependencies
	// The repository's settings file narrows the analysis unless the
	// project ignores it (docs/DECISIONS.md A114, 7); no node bound applies.
	job.IgnoreRepositorySettings = choices.IgnoreRepositorySettings
	// Only a controller that reads the record gets one.
	job.RepositorySettings = j.RepositorySettings
	job.ToolSettings = j.ToolSettings
	job.ToolOptions = j.ToolSettings && j.ToolOptions
	job.LimitStops = j.LimitStops
	job.StageProgress = j.StageProgress
	job.ExcludedModules = j.ExcludedModules
	// The model and build scripts need the node's bound, the project's
	// choice and the service's offer. Without a model the stages record
	// model_not_configured.
	job.AllowModelReview = nodeModel && choices.SendSourceToModel && offer.ModelReview
	// A pull request whose head is in a fork never runs its repository code
	// (A157): nobody on the project wrote it. The controller also leaves
	// build scripts out of such a run's offer, for agents that predate the
	// flag.
	fork := j.PullRequest != nil && j.PullRequest.HeadFork
	job.AllowRepositoryCode = nodeCode && choices.RunBuildScripts && offer.BuildScripts && !fork
	// What only the service's offer took away is recorded with its own reason.
	job.ModelReviewWithheld = nodeModel && choices.SendSourceToModel && !offer.ModelReview
	job.RepositoryCodeWithheld = nodeCode && choices.RunBuildScripts && !offer.BuildScripts && !fork
	job.RepositoryCodeFromFork = nodeCode && choices.RunBuildScripts && fork
	if j.Snapshot != nil {
		job.Snapshot = &workerproto.JobSnapshot{ID: j.Snapshot.ID, ManifestDigest: j.Snapshot.ManifestDigest, Root: ag.cache.get(j.Snapshot.ManifestDigest)}
	}
	return job
}
