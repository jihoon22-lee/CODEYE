package agent

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/retention"
)

// Periodic retention of this node's data (docs/OPERATIONS.md#보존-정리,
// decision A98): the snapshot copies (data/acquire-*), attempt workspaces
// (data/ws-*) and retired agent directories (<state>.retired-*) older than
// the configured age. Mode report counts them and removes nothing (the
// default); apply removes them. Every sweep is reported to the controller,
// which keeps the result (retention_sweeps).
//
// What a sweep never removes (counted in the report's detail as
// <kind>_kept_<reason>): a working copy whose attempt the journal does not
// show finished with a confirmed cleanup (unfinished, awaiting the
// operator, or unknown to the journal); a snapshot copy without a digest
// while an attempt awaits the operator; a retired agent directory whose
// journal does not show every attempt confirmed; a directory that cannot be
// read. An attempt an operator confirmed and the node closed in its journal
// (operator_confirmed, operator_recovery.go) no longer keeps anything: its
// working copy, and the undigested snapshot copies while no other attempt
// awaits, go by the same rules and are counted as released
// (<kind>_operator_confirmed). Also never removed: a snapshot copy while
// any attempt runs on this agent (its copy is not named anywhere a sweep
// could check, so all are kept: detail snapshots_kept_busy); a snapshot copy
// the controller says an unfinished run still needs (snapshots_kept_needed).
// Claims pause for an apply sweep: at most the scan bound
// (retentionScanBudget) plus the removal bound (retentionBudget).

// Retention modes of the agent (--retention-mode).
const (
	RetentionOff    = "off"
	RetentionReport = nodeproto.RetentionReport
	RetentionApply  = nodeproto.RetentionApply
)

// Agent retention defaults: count once a day what is older than 30 days.
const (
	DefaultRetentionEvery     = 24 * time.Hour
	DefaultRetentionOlderThan = 30 * 24 * time.Hour
	retentionFirst            = time.Minute
	retentionFollowUp         = time.Minute
	retentionBudget           = 30 * time.Second
	retentionMaxRemove        = 64
)

// The scan of one sweep looks at no more than this many directory entries
// and for no longer than this (variables so a test can make them small).
var (
	retentionScanBudget = time.Minute
	retentionScanFiles  = 200000
)

// retentionLoop sweeps once a minute after start, then every period (a
// minute after an apply sweep that removed something and stopped at a
// bound), until ctx ends. A sweep whose scan was cut short and that removed
// nothing waits the full period: following it up every minute would pause
// claims again and again without progress.
func (ag *Agent) retentionLoop(ctx context.Context) {
	wait := retentionFirst
	if ag.cfg.RetentionFirst > 0 {
		wait = ag.cfg.RetentionFirst
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		rep := ag.sweepNodeData(ctx)
		ag.reportSweep(ctx, rep)
		wait = nextSweep(rep, ag.cfg.RetentionEvery)
	}
}

// nextSweep is the wait after a sweep: a minute when an apply sweep made
// progress and stopped at a bound, else the period.
func nextSweep(rep nodeproto.RetentionSweepReport, every time.Duration) time.Duration {
	if rep.More && rep.Mode == RetentionApply && rep.Removed > 0 {
		return retentionFollowUp
	}
	return every
}

// pauseClaims stops new claims and waits for claims in flight; it answers
// whether an attempt is active (a worker holds one). resume undoes it.
func (ag *Agent) pauseClaims(ctx context.Context) (busy bool, resume func()) {
	ag.mu.Lock()
	ag.sweeping = true
	ag.mu.Unlock()
	resume = func() {
		ag.mu.Lock()
		ag.sweeping = false
		ag.mu.Unlock()
		ag.kick()
	}
	for {
		ag.mu.Lock()
		claiming := ag.claiming
		busy = false
		for _, w := range ag.workers {
			if w.att != nil {
				busy = true
			}
		}
		ag.mu.Unlock()
		if claiming == 0 || ctx.Err() != nil {
			return busy, resume
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// workspaceRule says why a working copy stays (WorkspaceRule over the
// journal and the attempts a worker holds) and whether an attempt awaits
// the operator (AwaitingOperator).
func (ag *Agent) workspaceRule() (rule func(string) string, awaiting bool) {
	inUse := map[string]bool{}
	ag.mu.Lock()
	for _, w := range ag.workers {
		if w.att != nil {
			inUse[w.att.lease.AttemptID] = true
		}
	}
	ag.mu.Unlock()
	if ag.journal == nil {
		return WorkspaceRule(nil, inUse), false
	}
	ag.journal.With(func(j *Journal) {
		rule, awaiting = WorkspaceRule(j, inUse), AwaitingOperator(j)
	})
	return rule, awaiting
}

// sweepNodeData runs one sweep and answers its report.
func (ag *Agent) sweepNodeData(ctx context.Context) nodeproto.RetentionSweepReport {
	mode, age := ag.cfg.RetentionMode, ag.cfg.RetentionOlderThan
	rep := nodeproto.RetentionSweepReport{Mode: mode, OlderThanSeconds: int64(age / time.Second), StartedAt: time.Now().UTC(),
		Outcome: nodeproto.SweepSucceeded, Detail: map[string]int64{}}
	finish := func() nodeproto.RetentionSweepReport {
		rep.FinishedAt = time.Now().UTC()
		return rep
	}
	busy := false
	if mode == RetentionApply {
		var resume func()
		busy, resume = ag.pauseClaims(ctx)
		defer resume()
	}
	cutoff := time.Now().Add(-age)
	// The scan is bounded too (a node with millions of old files must not
	// pause its claims or walk for long): what it did not reach waits.
	budget := &retention.Budget{Until: time.Now().Add(retentionScanBudget), Files: retentionScanFiles}
	rule, awaiting := ag.workspaceRule()
	var confirmedAttempts, waitingAttempts int
	if ag.journal != nil {
		ag.journal.With(func(j *Journal) { confirmedAttempts, waitingAttempts = OperatorConfirmedAttempts(j) })
	}
	if waitingAttempts > 0 {
		rep.Detail["attempts_awaiting_operator"] = int64(waitingAttempts)
	}
	if confirmedAttempts > 0 {
		rep.Detail["attempts_operator_confirmed"] = int64(confirmedAttempts)
	}
	entries, err := retention.ScanAgent(ag.cfg.StateDir, cutoff, rule, budget)
	if err == nil {
		var retired []retention.Entry
		retired, err = retention.ScanRetired(ag.cfg.StateDir, cutoff, RetiredRule, budget)
		entries = append(entries, retired...)
	}
	if err != nil {
		rep.Outcome, rep.Reason = nodeproto.SweepFailed, "node_data_unreadable"
		return finish()
	}
	// Snapshot copies: the digest the agent knows each by (none for a copy
	// whose acquisition never finished; nothing can be pinned to it).
	digestOf := ag.cache.byRoot()
	// A copy without a digest may be the one an attempt awaiting the
	// operator worked in (a first attempt works in acquire-*/workspace and
	// the journal does not name it): kept while any attempt awaits.
	if awaiting {
		for i, e := range entries {
			if e.Kind == retention.KindSnapshot && e.Kept == "" && digestOf[e.Path] == "" {
				entries[i].Kept = retention.KeptAwaitingOperator
			}
		}
	}
	// What an operator's confirmation released is counted with its reason.
	if ag.journal != nil {
		ag.journal.With(func(j *Journal) { MarkOperatorReleased(j, entries, digestOf, cutoff) })
	}
	for _, e := range entries {
		if e.Kept == "" && e.Released != "" {
			rep.Detail[retention.ReleasedKey(e.Kind, e.Released)]++
		}
	}
	entries, kept := retention.Split(entries)
	for _, e := range kept {
		rep.Detail[retention.KeptKey(e.Kind, e.Kept)]++
	}
	retention.Sort(entries)
	var keep []retention.Entry
	var snapshots []retention.Entry
	for _, e := range entries {
		if e.Kind == retention.KindSnapshot {
			if mode == RetentionApply && busy {
				rep.Detail["snapshots_kept_busy"]++
				continue
			}
			snapshots = append(snapshots, e)
			continue
		}
		keep = append(keep, e)
	}
	if mode == RetentionApply && len(snapshots) > 0 {
		released, ok := ag.releaseSnapshots(ctx, snapshots, digestOf)
		if !ok {
			rep.Detail["snapshots_kept_unconfirmed"] += int64(len(snapshots))
			rep.Outcome, rep.Reason = nodeproto.SweepPartial, "controller_unreachable"
			snapshots = nil
		}
		var allowed []retention.Entry
		for _, e := range snapshots {
			if d := digestOf[e.Path]; d != "" && !released[d] {
				rep.Detail["snapshots_kept_needed"]++
				continue
			}
			allowed = append(allowed, e)
		}
		snapshots = allowed
	}
	candidates := append(keep, snapshots...)
	// Sizes are measured only for what may go, with what is left of the
	// scan's budget.
	retention.Measure(candidates, budget)
	if budget.Cut {
		// Recorded so the report says the counts cover only part of the data.
		rep.More = true
		rep.Detail["scan_cut_short"] = 1
	}
	for _, e := range candidates {
		rep.Candidates++
		rep.CandidateBytes += e.Bytes
		rep.Detail[e.Kind]++
	}
	// Project Go build caches unused for the age (claims are paused in
	// apply mode, so the projects in use stay the same meanwhile).
	ag.sweepGoBuildCaches(&rep, cutoff, mode == RetentionApply)
	if mode != RetentionApply {
		return finish()
	}
	end := time.Now().Add(retentionBudget)
	for i, e := range candidates {
		if i == retentionMaxRemove || time.Now().After(end) || ctx.Err() != nil {
			rep.More = true
			break
		}
		if err := retention.Remove(e); err != nil {
			rep.Failed++
			continue
		}
		rep.Removed++
		rep.RemovedBytes += e.Bytes
		if d := digestOf[e.Path]; d != "" {
			if err := ag.cache.forget(d); err != nil {
				ag.log("warn", "snapshot_cache_write_failed")
			}
		}
	}
	if rep.Failed > 0 {
		rep.Outcome, rep.Reason = nodeproto.SweepPartial, "node_data_not_removed"
	}
	return finish()
}

// releaseSnapshots asks the controller which digests may go.
func (ag *Agent) releaseSnapshots(ctx context.Context, entries []retention.Entry, digestOf map[string]string) (map[string]bool, bool) {
	var digests []string
	for _, e := range entries {
		if d := digestOf[e.Path]; d != "" {
			digests = append(digests, d)
		}
	}
	released := map[string]bool{}
	for len(digests) > 0 {
		n := min(len(digests), nodeproto.MaxSnapshotRelease)
		var out nodeproto.SnapshotReleaseResponse
		err := retry(ctx, 3, func() error {
			var e error
			out, e = ag.client.ReleaseSnapshots(ctx, nodeproto.SnapshotReleaseRequest{ManifestDigests: digests[:n]})
			return e
		})
		if err != nil {
			return nil, false
		}
		for _, d := range out.Released {
			released[d] = true
		}
		digests = digests[n:]
	}
	return released, true
}

// reportSweep sends the sweep to the controller (best effort: the next
// sweep reports again).
func (ag *Agent) reportSweep(ctx context.Context, rep nodeproto.RetentionSweepReport) {
	err := retry(ctx, 3, func() error { return ag.client.RetentionSweep(ctx, rep) })
	if err != nil {
		ag.log("warn", "retention_sweep_not_reported", "outcome", rep.Outcome)
		return
	}
	ag.log("info", "retention_sweep", "mode", rep.Mode, "outcome", rep.Outcome, "candidates", strconv.FormatInt(rep.Candidates, 10), "removed", strconv.FormatInt(rep.Removed, 10), "removed_bytes", strconv.FormatInt(rep.RemovedBytes, 10))
}

// byRoot maps each cached snapshot root to its manifest digest.
func (c *snapshotCache) byRoot() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]string, len(c.entries))
	for d, root := range c.entries {
		out[root] = d
	}
	return out
}

// forget records that the copy of digest is gone (a removed entry in the
// cache file), so no job is handed its root again.
func (c *snapshotCache) forget(digest string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[digest]; !ok {
		return nil
	}
	b, _ := json.Marshal(snapshotEntry{ManifestDigest: digest, Removed: true, CreatedAt: time.Now().UTC()})
	f, err := os.OpenFile(c.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	delete(c.entries, digest)
	return nil
}
