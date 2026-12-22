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
	"github.com/jihoon22-lee/CODEYE/internal/skipbasis"
)

// Skipping a scheduled run whose inputs did not change (A97,
// docs/EXECUTION.md#입력이-같은-예약-실행의-생략).
//
// The worker reports the two facts only it knows (the source content digest
// and the environment digest) before fixing a snapshot. The controller adds
// the facts it holds (the run request, the project settings revision, a
// person's last change of the saved checklist, the report builder and schema
// versions), stores the key on the attempt and
// decides once, under the run lock and the lease check of RecordAttemptEvent.
// The answer is stored with the client event, so a replay gives the same
// decision.

// Why a run analysed instead of skipping. The reason is stored on the attempt
// (inputs_reason) next to the decision so an operator can tell why a schedule
// keeps analysing. Codes, never contents: a changed key names the parts whose
// digests differ, a basis gap names the task status and reason or the
// report's limitation code.
const (
	inputsNotScheduled    = "not_scheduled"
	inputsNotFirstAcquire = "not_first_acquisition"
	inputsSwitchedOff     = "switched_off"
	inputsBasisMissing    = "basis_missing"
	// inputsBasisNotFinished + ":" + the basis run's status.
	inputsBasisNotFinished = "basis_not_finished"
	inputsBasisNoReport    = "basis_no_report"
	inputsBasisOldBuilder  = "basis_builder_differs"
	inputsBasisTooOld      = "basis_too_old"
	inputsBasisKeyMissing  = "basis_key_missing"
	// inputsChanged + ":" + the differing parts joined by "+" (source,
	// environment, request, settings, checklist; other when none of the stored parts
	// differs, as after a report schema change).
	inputsChanged = "inputs_changed"
	// inputsBasisTaskGap + ":" + task status + ":" + reason.
	inputsBasisTaskGap = "basis_task_not_repeatable"
	// inputsBasisReportGap + ":" + skipbasis.Report's reason (for example
	// limitation:<code>, ai_review:<result>, tests_<status>).
	inputsBasisReportGap = "basis_report_not_repeatable"
)

// inputsUnknown is shown for a run that fixed a snapshot without any
// recorded decision: the worker did not report its inputs (a fact it could
// not read) or the run started before inputs were recorded.
const inputsUnknown = "inputs_unknown"

// inputsReasonSQL is why the run aliased run analysed instead of skipping:
// the reason recorded with its first decision, inputs_unknown when it fixed
// a snapshot without one, and NULL when it skipped or has not decided yet.
func inputsReasonSQL(run string) string {
	return `COALESCE((SELECT ia.inputs_reason FROM attempts ia WHERE ia.run_id=` + run + `.id AND ia.inputs_decision IS NOT NULL ORDER BY ia.number LIMIT 1),
		CASE WHEN ` + run + `.snapshot_id IS NOT NULL THEN '` + inputsUnknown + `' END)`
}

// maxInputsReason bounds the stored reason (migration 0020 checks it).
const maxInputsReason = 200

func boundedReason(why string) string {
	if len(why) > maxInputsReason {
		return why[:maxInputsReason]
	}
	return why
}

// inputsKey is the run's analysis input key: the worker's two digests and
// the controller's facts. The version prefix changes when the key's parts
// change, so an older key never equals a newer one. checklist is the last
// revision of the saved checklist a person made before the run started; it
// is a part only of the key of a run that has one (A223).
func inputsKey(p nodeproto.InputsIdentifiedPayload, requestDigest string, projectRevision, checklist int64) string {
	parts := []string{"codeye-inputs/1", p.SourceDigest, p.EnvironmentDigest, requestDigest, strconv.FormatInt(projectRevision, 10), report.BuilderVersion, report.SchemaVersion}
	if checklist > 0 {
		parts[0] = "codeye-inputs/2"
		parts = append(parts, strconv.FormatInt(checklist, 10))
	}
	return domain.Digest([]byte(strings.Join(parts, "\x00")))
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
	var checklist int64
	if err := tx.QueryRow(ctx, "SELECT a.inputs_digest,r.request_digest,COALESCE(r.checklist_user_revision,0) FROM attempts a JOIN runs r ON r.id=a.run_id WHERE a.id=$1", a.ID).Scan(&recorded, &requestDigest, &checklist); err != nil {
		return "", nil, err
	}
	if recorded != nil {
		// One report per attempt; a second, different event is a conflict
		// (the same event replays the stored answer before reaching here).
		return "", nil, domain.ErrConflict
	}
	key := inputsKey(p, requestDigest, r.ProjectRevision, checklist)
	basis, why, err := skipBasis(ctx, tx, r, a, key, p, requestDigest, checklist)
	if err != nil {
		return "", nil, err
	}
	decision := nodeproto.InputsAnalyse
	var reason *string
	if basis != nil {
		decision = nodeproto.InputsSkip
	} else {
		why = boundedReason(why)
		reason = &why
	}
	if _, err := tx.Exec(ctx, `UPDATE attempts SET inputs_source_digest=$2,inputs_environment_digest=$3,inputs_digest=$4,inputs_decision=$5,
		inputs_basis_run_id=$6,inputs_reason=$7,inputs_recorded_at=clock_timestamp() WHERE id=$1`, a.ID, p.SourceDigest, p.EnvironmentDigest, key, decision, basis, reason); err != nil {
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
func skipBasis(ctx context.Context, tx pgx.Tx, r *Run, a attempt, key string, p nodeproto.InputsIdentifiedPayload, requestDigest string, checklist int64) (*string, string, error) {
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
		return nil, inputsSwitchedOff, nil
	}
	var basis string
	var status domain.RunStatus
	err = tx.QueryRow(ctx, `SELECT id::text,status FROM runs WHERE schedule_id=$1 AND id<>$2 AND status<>'skipped' AND created_at<=$3
		ORDER BY created_at DESC,id DESC LIMIT 1`, *schedule, r.ID, r.CreatedAt).Scan(&basis, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, inputsBasisMissing, nil
	}
	if err != nil {
		return nil, "", err
	}
	if status != domain.RunCompleted && status != domain.RunPartial {
		// Still running, failed, cancelled or awaiting recovery.
		return nil, inputsBasisNotFinished + ":" + string(status), nil
	}
	var attemptID, builder string
	var published time.Time
	var body []byte
	var reportStatus, bodySHA256 string
	err = tx.QueryRow(ctx, "SELECT attempt_id::text,builder_version,created_at,status,body,body_sha256 FROM reports WHERE run_id=$1 ORDER BY revision DESC LIMIT 1", basis).Scan(&attemptID, &builder, &published, &reportStatus, &body, &bodySHA256)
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
	var basisKey, basisSource, basisEnvironment *string
	var basisRequest string
	var basisRevision, basisChecklist int64
	if err := tx.QueryRow(ctx, `SELECT a.inputs_digest,a.inputs_source_digest,a.inputs_environment_digest,r.request_digest,r.project_revision,COALESCE(r.checklist_user_revision,0)
		FROM attempts a JOIN runs r ON r.id=a.run_id WHERE a.id=$1`, attemptID).Scan(&basisKey, &basisSource, &basisEnvironment, &basisRequest, &basisRevision, &basisChecklist); err != nil {
		return nil, "", err
	}
	if basisKey == nil {
		// A basis analysed before inputs were recorded is never equal.
		return nil, inputsBasisKeyMissing, nil
	}
	if *basisKey != key {
		var parts []string
		if *basisSource != p.SourceDigest {
			parts = append(parts, "source")
		}
		if *basisEnvironment != p.EnvironmentDigest {
			parts = append(parts, "environment")
		}
		if basisRequest != requestDigest {
			parts = append(parts, "request")
		}
		if basisRevision != r.ProjectRevision {
			parts = append(parts, "settings")
		}
		if basisChecklist != checklist {
			parts = append(parts, "checklist")
		}
		if len(parts) == 0 {
			parts = append(parts, "other")
		}
		return nil, inputsChanged + ":" + strings.Join(parts, "+"), nil
	}
	if gap, err := basisGap(ctx, tx, basis); err != nil || gap != "" {
		return nil, inputsBasisTaskGap + ":" + gap, err
	}
	// A partial report can be partial with every task succeeded: a review
	// record refused, a required record missing, an AI review task without
	// an accepted result, a test result not read. Its own limitations and
	// AI review items decide. A body that no longer matches its digest is
	// not read at all, as one that does not decode.
	if report.CheckStoredDigest(body, bodySHA256) != nil {
		return nil, inputsBasisReportGap + ":report_unreadable", nil
	}
	if ok, why := skipbasis.Report(reportStatus, body); !ok {
		return nil, inputsBasisReportGap + ":" + why, nil
	}
	return &basis, "", nil
}

// basisGap returns "status:reason" of the first task of the basis run that
// did not succeed for a reason the same inputs give again (skipbasis, an
// allow-list), or "" when there is none: a failed, timed-out, cancelled or
// budget-exhausted task, and any reason not on the list, can turn out
// differently, so the run analyses again.
func basisGap(ctx context.Context, tx pgx.Tx, run string) (string, error) {
	rows, err := tx.Query(ctx, "SELECT status,COALESCE(reason,'') FROM tasks WHERE run_id=$1 AND status<>'succeeded' ORDER BY key", run)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var status, reason string
		if err := rows.Scan(&status, &reason); err != nil {
			return "", err
		}
		if !skipbasis.TaskGap(status, reason) {
			return status + ":" + reason, nil
		}
	}
	return "", rows.Err()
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
