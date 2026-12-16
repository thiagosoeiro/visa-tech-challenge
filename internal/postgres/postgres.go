// Package postgres persists the ledger in PostgreSQL through bun: the
// connection, the embedded schema migrations and the repositories.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/driver/pgdriver"
	"github.com/uptrace/bun/migrate"
)

// Open connects to the PostgreSQL database at dsn
// (postgres://user:password@host:port/db?sslmode=disable) and pings it, so a
// wrong address or credential fails at startup rather than on the first request.
func Open(ctx context.Context, dsn string) (*bun.DB, error) {
	connector, err := pgdriver.NewDriver().OpenConnector(dsn)
	if err != nil {
		// A *url.Error quotes the whole DSN, password included; keep only its cause.
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}

	sqldb := sql.OpenDB(connector)
	// Trade-off: bun's recommended pool size (4 per CPU), all kept idle so bursts
	// reuse connections; idle ones are closed after 5 minutes to free server slots.
	maxConns := 4 * runtime.GOMAXPROCS(0)
	sqldb.SetMaxOpenConns(maxConns)
	sqldb.SetMaxIdleConns(maxConns)
	sqldb.SetConnMaxIdleTime(5 * time.Minute)

	if err := sqldb.PingContext(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("ping postgres: %w", err), sqldb.Close())
	}
	return bun.NewDB(sqldb, pgdialect.New()), nil
}

//go:embed migrations/*.sql
var migrationFiles embed.FS

// migrationLockID is the PostgreSQL advisory lock key that serializes Migrate
// across processes (any constant unique to this service).
const migrationLockID = 7_302_814_001

// Migrate applies the embedded schema migrations that the database has not
// applied yet. Running it again, or from several processes at once, is safe.
func Migrate(ctx context.Context, db *bun.DB) (err error) {
	migrations := migrate.NewMigrations()
	if err := migrations.Discover(migrationFiles); err != nil {
		return fmt.Errorf("discover migrations: %w", err)
	}

	// Trade-off: a session advisory lock instead of bun's table lock. A second
	// process waits for it instead of failing, and a crashed process releases
	// it with its connection instead of leaving a stale lock row behind.
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock(?)", migrationLockID); err != nil {
		return fmt.Errorf("take migration lock: %w", err)
	}
	defer func() {
		// The caller's ctx may be done by now; the unlock must still run.
		_, unlockErr := conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock(?)", migrationLockID)
		if unlockErr != nil {
			err = errors.Join(err, fmt.Errorf("release migration lock: %w", unlockErr))
		}
	}()

	// Recorded only after it succeeds, so a failed migration runs again on the
	// next start instead of being skipped as applied (bun's default).
	migrator := migrate.NewMigrator(db, migrations, migrate.WithMarkAppliedOnSuccess(true))
	if err := migrator.Init(ctx); err != nil {
		return fmt.Errorf("create migration tables: %w", err)
	}
	if _, err := migrator.Migrate(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
