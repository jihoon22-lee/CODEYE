package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// The operator CLI reads runs and reports of every project without being a
// member of it: it holds the database URL, so the operator is the
// installation's owner (as for ConfirmRecovery). Exports are audited with
// the actor operator_cli.

// OperatorRun is one row of OperatorRuns.
type OperatorRun struct {
	Run
	ProjectName string
	// ReportRevision and QualityVerdict describe the newest published report;
	// nil without one.
	ReportRevision *int
	QualityVerdict *string
	// BasisRunID is set for a skipped run: the run whose report still
	// stands for the same inputs (A97).
	BasisRunID *string
}

// OperatorRuns lists runs of live projects, newest first: those of project
// when it is not empty (ErrNotFound for an unknown project), at most limit.
func (s *Store) OperatorRuns(ctx context.Context, project string, limit int) ([]OperatorRun, error) {
	if limit < 1 || limit > 1000 || (project != "" && !validIDs(project)) {
		return nil, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) ([]OperatorRun, error) {
		if project != "" {
			var exists bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1 AND deleted_at IS NULL)", project).Scan(&exists); err != nil {
				return nil, err
			}
			if !exists {
				return nil, domain.ErrNotFound
			}
		}
		rows, err := tx.Query(ctx, `SELECT r.id::text,r.project_id::text,r.actor_id::text,r.project_revision,r.snapshot_id::text,r.status,r.version,r.event_sequence,r.lease_epoch,r.created_at,
				p.name,lr.revision,lr.quality_verdict,
				CASE WHEN r.status='skipped' THEN (SELECT a.inputs_basis_run_id::text FROM attempts a WHERE a.run_id=r.id AND a.inputs_decision='skip' ORDER BY a.number DESC LIMIT 1) END
			FROM runs r
			JOIN projects p ON p.id=r.project_id AND p.deleted_at IS NULL
			LEFT JOIN LATERAL (SELECT revision,quality_verdict FROM reports WHERE run_id=r.id ORDER BY revision DESC LIMIT 1) lr ON true
			WHERE ($1::text='' OR r.project_id::text=$1)
			ORDER BY r.created_at DESC,r.id DESC LIMIT $2`, project, limit)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (OperatorRun, error) {
			var o OperatorRun
			err := row.Scan(&o.ID, &o.ProjectID, &o.ActorID, &o.ProjectRevision, &o.SnapshotID, &o.Status, &o.Version, &o.EventSequence, &o.LeaseEpoch, &o.CreatedAt,
				&o.ProjectName, &o.ReportRevision, &o.QualityVerdict, &o.BasisRunID)
			o.CreatedAt = o.CreatedAt.UTC()
			return o, err
		})
	})
}

// OperatorRunView is GetRunView for the operator CLI, together with the
// project's name. A run of a deleted project is ErrNotFound.
func (s *Store) OperatorRunView(ctx context.Context, id string) (RunView, string, error) {
	if !validIDs(id) {
		return RunView{}, "", domain.ErrInvalid
	}
	type result struct {
		view RunView
		name string
	}
	out, err := transaction(ctx, s, func(tx pgx.Tx) (result, error) {
		var name string
		if err := tx.QueryRow(ctx, "SELECT p.name FROM runs r JOIN projects p ON p.id=r.project_id AND p.deleted_at IS NULL WHERE r.id=$1", id).Scan(&name); err != nil {
			return result{}, notFound(err)
		}
		r, err := readRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM runs WHERE id=$1", id))
		if err != nil {
			return result{}, err
		}
		v, err := buildRunView(ctx, tx, r)
		return result{v, name}, err
	})
	return out.view, out.name, err
}

// OperatorReport reads a published report revision of a live project for the
// operator CLI (revision 0: the newest). Reading is not audited: the export
// is recorded by OperatorAuditExport once it has been delivered.
func (s *Store) OperatorReport(ctx context.Context, runID string, revision int) (ReportRecord, error) {
	if !validIDs(runID) || revision < 0 {
		return ReportRecord{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (ReportRecord, error) {
		project, err := runProject(ctx, tx, runID)
		if err != nil {
			return ReportRecord{}, notFound(err)
		}
		var live bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1 AND deleted_at IS NULL)", project).Scan(&live); err != nil {
			return ReportRecord{}, err
		}
		if !live {
			return ReportRecord{}, domain.ErrNotFound
		}
		var rec ReportRecord
		if revision == 0 {
			rec, err = readReport(tx.QueryRow(ctx, "SELECT "+reportColumns+" FROM reports WHERE run_id=$1 ORDER BY revision DESC LIMIT 1", runID))
		} else {
			rec, err = readReport(tx.QueryRow(ctx, "SELECT "+reportColumns+" FROM reports WHERE run_id=$1 AND revision=$2", runID, revision))
		}
		return rec, notFound(err)
	})
}

// OperatorAuditExport records that the operator CLI delivered the export ex
// of rec (report.exported, actor operator_cli). The CLI calls it after the
// report was validated, rendered and written, so a refused or failed export
// leaves no row.
func (s *Store) OperatorAuditExport(ctx context.Context, rec ReportRecord, ex ReportExport) error {
	if !validIDs(rec.ID, rec.ProjectID, rec.RunID) || ex.Format == "" || len(ex.Format) > 20 {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (struct{}, error) {
		e := principalAudit(OperatorPrincipal(), AuditReportExported).target("report", rec.ID).in(rec.ProjectID).
			with(map[string]any{"run_id": rec.RunID, "revision": rec.Revision, "format": ex.Format, "include_code": ex.IncludeCode})
		return struct{}{}, writeAudit(ctx, tx, e)
	})
	return err
}

// notFound maps a missing row to domain.ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}
