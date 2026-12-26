package postgres

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/migrations"
)

// Both manual migration and managed startup share one deadline. A shorter
// caller deadline still takes precedence.
const migrationTimeout = 5 * time.Minute

// Index creation scans existing rows and may outlast the service's
// per-statement limit. Use a dedicated connection, keeping the same lock
// timeout and the caller's overall deadline.
func connectForMigration(ctx context.Context, dsn string) (*pgx.Conn, error) {
	cfg, err := connectionConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(migrationTimeout.Milliseconds(), 10)
	conn, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	if err != nil {
		return nil, classify(err)
	}
	return conn, nil
}

// Migrate is an explicit operator action; Open and doctor never invoke it.
func Migrate(ctx context.Context, dsn string) error {
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	conn, err := connectForMigration(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = conn.Close(cleanup)
	}()
	if err = migrations.Apply(ctx, conn); err != nil {
		return domain.ErrMigration
	}
	return nil
}
