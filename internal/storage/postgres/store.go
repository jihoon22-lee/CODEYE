// Package postgres implements control-plane persistence. Workers never receive a Store.
package postgres

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// MaxPoolConnections limits concurrent database sessions per store. The
// pool opens them on demand and leaves room for short status reads while
// several clients submit runs.
const MaxPoolConnections = 12

// Store is the PostgreSQL persistence. iterations is the password
// derivation cost and kdf bounds concurrent derivations on this process's
// CPUs (process configuration, not shared state: each controller limits its
// own CPU).
type Store struct {
	pool       *pgxpool.Pool
	iterations int

	kdfMu   sync.Mutex
	kdf     chan struct{}
	kdfWait time.Duration

	pollOnce sync.Once
	pollSlot chan struct{}

	// languages remembers the languages decoded from immutable reports (ProjectLanguages).
	languages languageCache
}

// Open requires an explicit URL and never applies migrations.
func Open(ctx context.Context, dsn string) (*Store, error) {
	config, err := connectionConfig(dsn)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, classify(err)
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, classify(err)
	}
	return &Store{pool: pool}, nil
}
func (s *Store) Close() { s.pool.Close() }

func connectionConfig(dsn string) (*pgxpool.Config, error) {
	// Fail closed rather than silently inheriting a service, credentials, or options.
	connectionVariables := map[string]bool{}
	for _, key := range strings.Fields("PGHOST PGPORT PGDATABASE PGUSER PGPASSWORD PGPASSFILE PGAPPNAME PGCONNECT_TIMEOUT PGSSLMODE PGSSLKEY PGSSLCERT PGSSLCERTMODE PGSSLSNI PGSSLROOTCERT PGSSLPASSWORD PGSSLNEGOTIATION PGTARGETSESSIONATTRS PGSERVICE PGSERVICEFILE PGTZ PGOPTIONS PGMINPROTOCOLVERSION PGMAXPROTOCOLVERSION PGCHANNELBINDING PGREQUIREAUTH") {
		connectionVariables[key] = true
	}
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if connectionVariables[strings.ToUpper(key)] {
			return nil, domain.ErrInvalid
		}
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" || strings.ContainsAny(u.Hostname(), ",/\\") || u.User == nil || u.User.Username() == "" || len(u.Path) < 2 || u.Fragment != "" {
		return nil, domain.ErrInvalid
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, domain.ErrInvalid
	}
	for k, v := range q {
		if len(v) != 1 || (k != "sslmode" && k != "sslrootcert") {
			return nil, domain.ErrInvalid
		}
	}
	mode := q.Get("sslmode")
	if mode == "" {
		mode = "verify-full"
	}
	if mode != "verify-full" && !(mode == "disable" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		return nil, domain.ErrInvalid
	}
	q.Set("sslmode", mode)
	q.Set("passfile", os.DevNull)
	q.Set("sslcert", "")
	q.Set("sslkey", "")
	if !q.Has("sslrootcert") {
		q.Set("sslrootcert", "")
	}
	password, _ := u.User.Password()
	q.Set("password", password)
	q.Set("connect_timeout", "5")
	if u.Port() == "" {
		u.Host = u.Host + ":5432"
	}
	u.RawQuery = q.Encode()
	config, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		return nil, domain.ErrInvalid
	}
	config.MaxConns = MaxPoolConnections
	config.ConnConfig.RuntimeParams = map[string]string{"application_name": "codeye", "timezone": "UTC", "search_path": "public", "lock_timeout": "5000", "statement_timeout": "15000"}
	return config, nil
}

// PostgreSQL 18 distinguishes RESTRICT from other foreign key violations.
// Both signal a referencing row when a parent is being deleted.
func isReferenceViolation(code string) bool {
	return code == "23503" || code == "23001"
}

// Public errors deliberately omit SQL text, detail, paths, and credentials.
func classify(err error) error {
	if err == nil {
		return nil
	}
	// Store sentinels that carry a reason the API states; each wraps a
	// domain class, so callers that only test the class still match.
	for _, e := range []error{ErrIdempotencyConflict, ErrSelfReset, ErrResetNeedsUsername, ErrEmailTaken, ErrHasLoginIdentifier, ErrProjectArchived, ErrProjectBusy, ErrArtifactContentGone, ErrIssueInProgress, ErrTrendSideUnreadable, ErrSourceOwnerOnly, domain.ErrProfileReplaced} {
		if errors.Is(err, e) {
			return e
		}
	}
	for _, e := range []error{domain.ErrUnauthenticated, domain.ErrUnsupported, domain.ErrInvalid, domain.ErrForbidden, domain.ErrNotFound, domain.ErrConflict, domain.ErrStaleAttempt, domain.ErrUnavailable, domain.ErrMigration, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, e) {
			return e
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) {
		switch pgerr.Code {
		case "23505", "40001", "40P01", "CY001", "CY002", "CY003", "CY004":
			return domain.ErrConflict
		}
		if isReferenceViolation(pgerr.Code) || pgerr.Code == "23514" || pgerr.Code == "23502" {
			return domain.ErrInvalid
		}
		// Class 22 is a data exception (bad text, NUL escape, numeric overflow, ...):
		// the caller's value is at fault, not the service.
		if strings.HasPrefix(pgerr.Code, "22") {
			return domain.ErrInvalid
		}
	}
	return domain.ErrUnavailable
}

func transaction[T any](ctx context.Context, s *Store, fn func(pgx.Tx) (T, error)) (T, error) {
	return inTransaction(ctx, s, pgx.TxOptions{}, pgx.Tx.Commit, fn)
}

// lockedProjectRead is only for SELECTs holding the project FOR SHARE.
// Keep the lock through the last read and get a fresh role after waiting.
// End with ROLLBACK to release row locks without waiting for a durable
// commit of the lock record. Never use this for writes, including audit.
func lockedProjectRead[T any](ctx context.Context, s *Store, fn func(pgx.Tx) (T, error)) (T, error) {
	return inTransaction(ctx, s, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, finishProjectRead, fn)
}

func finishProjectRead(tx pgx.Tx, ctx context.Context) error {
	// Unlike COMMIT, ROLLBACK also succeeds on an aborted transaction.
	if tx.Conn().PgConn().TxStatus() == 'E' {
		return domain.ErrUnavailable
	}
	return tx.Rollback(ctx)
}

func inTransaction[T any](ctx context.Context, s *Store, options pgx.TxOptions, finish func(pgx.Tx, context.Context) error, fn func(pgx.Tx) (T, error)) (out T, err error) {
	tx, err := s.pool.BeginTx(ctx, options)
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
		return out, classify(err)
	}
	if err = finish(tx, ctx); err != nil {
		var zero T
		return zero, classify(err)
	}
	return out, nil
}
func validIDs(ids ...string) bool {
	for _, id := range ids {
		if !domain.ValidID(id) {
			return false
		}
	}
	return true
}
