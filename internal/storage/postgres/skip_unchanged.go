package postgres

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// Skipping a scheduled run whose inputs did not change (A97,
// docs/EXECUTION.md#입력이-같은-예약-실행의-생략).
//
// The worker reports the two facts only it knows (the source content digest
// and the environment digest) after acquiring the source and before fixing a
// snapshot. The controller adds the facts it holds (the run request, the
// project settings revision, the report builder and schema versions), stores
// the key on the attempt and decides here, once, under the run lock and the
// lease check of RecordAttemptEvent. The answer is stored with the client
// event, so a replay after a lost reply or a restart gives the same decision.

// Skip decision reasons for an analysed run are not stored: only "skip" has a
// basis. These are the reasons the decision did not skip, for tests and logs.
const (
	inputsNotScheduled    = "not_scheduled"
	inputsNotFirstAcquire = "not_first_acquisition"
	inputsSkipOff         = "skip_off"
	inputsNoBasis         = "no_basis"
	inputsBasisNotUsable  = "basis_not_usable"
	inputsBasisNoReport   = "basis_no_report"
	inputsBasisOldBuilder = "basis_builder_differs"
	inputsBasisTooOld     = "basis_too_old"
	inputsChanged         = "inputs_changed"
	inputsBasisIncomplete = "basis_incomplete"
)

// inputsKey is the run's analysis input key: the worker's two digests and
// the controller's facts. The version prefix changes when the key's parts
// change, so an older key never equals a newer one.
func inputsKey(p nodeproto.InputsIdentifiedPayload, requestDigest string, projectRevision int64) string {
	return domain.Digest([]byte(strings.Join([]string{"codeye-inputs/1", p.SourceDigest, p.EnvironmentDigest, requestDigest,
		strconv.FormatInt(projectRevision, 10), report.BuilderVersion, report.SchemaVersion}, "\x00")))
}

// recordInputs stores the attempt's input key and decides whether the run
// analyses or ends skipped. It is called with the run and attempt locked and
// the lease checked.
func recordInputs(ctx context.Context, tx pgx.Tx, r *Run, a attempt, p nodeproto.InputsIdentifiedPayload) (string, *string, error) {
	if !hashPattern.MatchString(p.SourceDigest) || !hashPattern.MatchString(p.EnvironmentDigest) {
		return "", nil, domain.ErrInvalid
	}
	if r.Status != domain.RunPreparing {
		return "", nil, domain.ErrInvalid
	}
	var recorded *string
	var requestDigest string
	if err := tx.QueryRow(ctx, "SELECT a.inputs_digest,r.request_digest FROM attempts a JOIN runs r ON r.id=a.run_id WHERE a.id=$1", a.ID).Scan(&recorded, &requestDigest); err != nil {
		return "", nil, err
	}
	if recorded != nil {
		// One report per attempt; a second, different event is a conflict
		// (the same event replays the stored answer before reaching here).
		return "", nil, domain.ErrConflict
	}
	key := inputsKey(p, requestDigest, r.ProjectRevision)
	basis, why, err := skipBasis(ctx, tx, r, a, key)
	if err != nil {
		return "", nil, err
	}
	decision := nodeproto.InputsAnalyse
	if basis != nil {
		decision = nodeproto.InputsSkip
	}
	if _, err := tx.Exec(ctx, `UPDATE attempts SET inputs_source_digest=$2,inputs_environment_digest=$3,inputs_digest=$4,inputs_decision=$5,
		inputs_basis_run_id=$6,inputs_recorded_at=clock_timestamp() WHERE id=$1`, a.ID, p.SourceDigest, p.EnvironmentDigest, key, decision, basis); err != nil {
		return "", nil, err
	}
	payload := map[string]any{"attempt_id": a.ID, "decision": decision}
	if basis != nil {
		payload["basis_run_id"] = *basis
	} else {
		payload["reason"] = why
	}
	return decision, basis, appendEvent(ctx, tx, r, "inputs.identified", payload, false)
}

// skipBasis returns the run whose report still stands for these inputs, or
// nil and the reason this run analyses. The basis is the schedule's most
// recent earlier run that was not itself skipped; it is never searched
// further back, so a failed or changed run in between always analyses.
func skipBasis(ctx context.Context, tx pgx.Tx, r *Run, a attempt, key string) (*string, string, error) {
	var schedule *string
	if err := tx.QueryRow(ctx, "SELECT schedule_id::text FROM runs WHERE id=$1", r.ID).Scan(&schedule); err != nil {
		return nil, "", err
	}
	if schedule == nil {
		// Manual, retried, pull-request and webhook runs always analyse.
		return nil, inputsNotScheduled, nil
	}
	if a.Number != 1 || r.SnapshotID != nil {
		return nil, inputsNotFirstAcquire, nil
	}
	var choice *bool
	if err := tx.QueryRow(ctx, "SELECT skip_unchanged FROM schedules WHERE id=$1", *schedule).Scan(&choice); err != nil {
		return nil, "", err
	}
	settings, err := readServiceSettings(ctx, tx)
	if err != nil {
		return nil, "", err
	}
	on := settings.ScheduleSkipUnchanged
	if choice != nil {
		on = *choice
	}
	if !on {
		return nil, inputsSkipOff, nil
	}
	var basis string
	var status domain.RunStatus
	err = tx.QueryRow(ctx, `SELECT id::text,status FROM runs WHERE schedule_id=$1 AND id<>$2 AND status<>'skipped' AND created_at<=$3
		ORDER BY created_at DESC,id DESC LIMIT 1`, *schedule, r.ID, r.CreatedAt).Scan(&basis, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, inputsNoBasis, nil
	}
	if err != nil {
		return nil, "", err
	}
	if status != domain.RunCompleted && status != domain.RunPartial {
		// Still running, failed, cancelled or awaiting recovery.
		return nil, inputsBasisNotUsable, nil
	}
	var attemptID, builder string
	var published time.Time
	err = tx.QueryRow(ctx, "SELECT attempt_id::text,builder_version,created_at FROM reports WHERE run_id=$1 ORDER BY revision DESC LIMIT 1", basis).Scan(&attemptID, &builder, &published)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, inputsBasisNoReport, nil
	}
	if err != nil {
		return nil, "", err
	}
	if builder != report.BuilderVersion {
		return nil, inputsBasisOldBuilder, nil
	}
	var fresh bool
	if err := tx.QueryRow(ctx, "SELECT $1::timestamptz > clock_timestamp() - make_interval(hours => $2)", published, settings.ScheduleSkipMaxAgeHours).Scan(&fresh); err != nil {
		return nil, "", err
	}
	if !fresh {
		return nil, inputsBasisTooOld, nil
	}
	var basisKey *string
	if err := tx.QueryRow(ctx, "SELECT inputs_digest FROM attempts WHERE id=$1", attemptID).Scan(&basisKey); err != nil {
		return nil, "", err
	}
	if basisKey == nil || *basisKey != key {
		// A basis analysed before inputs were recorded is never equal.
		return nil, inputsChanged, nil
	}
	if ok, err := basisComplete(ctx, tx, basis); err != nil || !ok {
		return nil, inputsBasisIncomplete, err
	}
	return &basis, "", nil
}

// basisComplete reports whether every task of the basis run that did not
// succeed ended for a reason the same inputs would give again: unsupported
// or skipped by policy, and not because something was unavailable at the
// time (a credential, a relay, a module download). A failed, timed-out,
// cancelled or budget-exhausted task can turn out differently, so the run
// analyses again.
func basisComplete(ctx context.Context, tx pgx.Tx, run string) (bool, error) {
	rows, err := tx.Query(ctx, "SELECT status,COALESCE(reason,'') FROM tasks WHERE run_id=$1 AND status<>'succeeded'", run)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var status, reason string
		if err := rows.Scan(&status, &reason); err != nil {
			return false, err
		}
		if !repeatableGap(domain.TaskStatus(status), reason) {
			return false, nil
		}
	}
	return true, rows.Err()
}

// repeatableGap: a task outcome other than success that the same inputs
// reproduce. Unsupported and skipped-by-policy outcomes follow from the
// source, the node's tools and the settings, which are all in the key,
// except where something outside them was missing at the time: the codes
// ending in _unavailable or _unreachable name that (a module download, a
// registry, a credential, a scratch directory), and transientGaps lists the
// others. A missing node tool (nodeToolGaps) is in the key through the
// unavailable analyzers and the executables, so it repeats.
func repeatableGap(status domain.TaskStatus, reason string) bool {
	if status != domain.TaskUnsupported && status != domain.TaskSkippedPolicy {
		return false
	}
	if transientGaps[reason] {
		return false
	}
	if strings.HasSuffix(reason, "_unavailable") || strings.HasSuffix(reason, "_unreachable") {
		return nodeToolGaps[reason]
	}
	return true
}

// transientGaps are unsupported or policy outcomes that can differ with the
// same inputs: the model's own reply (a tool call it was not allowed),
// the model executable's version answer, an endpoint the offline check
// refused, and an empty reason (nothing says why).
var transientGaps = map[string]bool{
	"":                              true,
	"policy_blocked":                true,
	"opencode_version_unsupported":  true,
	"model_endpoint_not_configured": true,
}

// nodeToolGaps are the _unavailable codes that say the node lacks a tool
// (or the tool lacks a feature); the tool set and the executables are in
// the environment digest.
var nodeToolGaps = map[string]bool{
	"javac_unavailable":        true,
	"java_release_unavailable": true,
	"toolchain_unavailable":    true,
	"tool_unavailable":         true,
	"gcc_analyzer_unavailable": true,
	"linker_unavailable":       true,
	"test_tool_unavailable":    true,
}

// loadRunSkip reads why the skipped run ended so (the attempt the controller
// told to skip) and its basis run's newest report revision.
func loadRunSkip(ctx context.Context, tx pgx.Tx, run string) (*RunSkip, error) {
	var basis string
	err := tx.QueryRow(ctx, "SELECT inputs_basis_run_id::text FROM attempts WHERE run_id=$1 AND inputs_decision='skip' ORDER BY number DESC LIMIT 1", run).Scan(&basis)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &RunSkip{Reason: nodeproto.ReasonInputsUnchanged, BasisRunID: basis}
	var revision int
	err = tx.QueryRow(ctx, "SELECT revision FROM reports WHERE run_id=$1 ORDER BY revision DESC LIMIT 1", basis).Scan(&revision)
	switch {
	case err == nil:
		out.BasisReportRevision = &revision
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	return out, nil
}
