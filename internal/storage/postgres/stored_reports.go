package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// StoredReportsSince is the migration that created the reports table. The
// reads below use only its columns, so they work on a database this binary's
// later migrations have not reached yet (codeye report verify before an
// upgrade, docs/OPERATIONS.md#배포판-업그레이드).
const StoredReportsSince = 5

// MaxStoredReportBatch bounds one page of OperatorStoredReports.
const MaxStoredReportBatch = 1000

// StoredReport is one stored report revision without its body.
type StoredReport struct {
	ID, ProjectID, RunID string
	Revision             int
	// BuilderVersion and SchemaVersion are the row's columns, recorded at
	// publication: they name the builder even when the body does not decode.
	BuilderVersion, SchemaVersion string
	BodySHA256                    string
	SizeBytes                     int64
}

// OperatorStoredReports lists stored report revisions of every project (or of
// project when it is not empty) in ID order, those after the ID after (""
// from the start), at most limit. It reads in a read-only transaction and
// takes no lock beyond a plain read, so it is safe while the service runs.
// Projects being deleted are included: the rows are stored until purged.
func (s *Store) OperatorStoredReports(ctx context.Context, project, after string, limit int) ([]StoredReport, error) {
	if limit < 1 || limit > MaxStoredReportBatch || (project != "" && !validIDs(project)) || (after != "" && !validIDs(after)) {
		return nil, domain.ErrInvalid
	}
	return readOnly(ctx, s, func(tx pgx.Tx) ([]StoredReport, error) {
		rows, err := tx.Query(ctx, `SELECT id::text,project_id::text,run_id::text,revision,builder_version,schema_version,body_sha256,octet_length(body)
			FROM reports
			WHERE ($1::text='' OR project_id=$1::uuid) AND ($2::text='' OR id>$2::uuid)
			ORDER BY id LIMIT $3`, project, after, limit)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (StoredReport, error) {
			var r StoredReport
			err := row.Scan(&r.ID, &r.ProjectID, &r.RunID, &r.Revision, &r.BuilderVersion, &r.SchemaVersion, &r.BodySHA256, &r.SizeBytes)
			return r, err
		})
	})
}

// OperatorStoredReport reads one stored revision with its body, read-only and
// without an audit row (nothing is exported). A revision purged since it was
// listed is ErrNotFound.
func (s *Store) OperatorStoredReport(ctx context.Context, id string) (ReportRecord, error) {
	if !validIDs(id) {
		return ReportRecord{}, domain.ErrInvalid
	}
	return readOnly(ctx, s, func(tx pgx.Tx) (ReportRecord, error) {
		rec, err := readReport(tx.QueryRow(ctx, "SELECT "+reportColumns+" FROM reports WHERE id=$1", id))
		return rec, notFound(err)
	})
}

// readOnly runs fn in a read-only transaction that is always rolled back.
func readOnly[T any](ctx context.Context, s *Store, fn func(pgx.Tx) (T, error)) (out T, err error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, classify(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	out, err = fn(tx)
	if err != nil {
		var zero T
		return zero, classify(err)
	}
	return out, nil
}
