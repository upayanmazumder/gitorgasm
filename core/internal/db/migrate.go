package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrationLockWait bounds how long a run waits for another pod's migrate run to finish.
const migrationLockWait = 10 * time.Minute

// Migrate applies goose migrations, checks concurrently built indexes, applies River migrations, then grants; one session advisory lock serializes whole runs.
func Migrate(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("migration lock connection: %w", err)
	}
	defer conn.Release()
	if err := acquireMigrationLock(ctx, conn); err != nil {
		return err
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(unlockCtx, `SELECT pg_advisory_unlock(704217803, 10)`); err != nil {
			// A connection that cannot unlock must not return to the pool holding the lock.
			_ = conn.Conn().Close(unlockCtx)
		}
	}()
	return migrate(ctx, pool, log)
}

// acquireMigrationLock polls, so the wait is not cut short by the session lock_timeout.
func acquireMigrationLock(ctx context.Context, conn *pgxpool.Conn) error {
	deadline := time.Now().Add(migrationLockWait)
	for {
		var locked bool
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(704217803, 10)`).Scan(&locked); err != nil {
			return fmt.Errorf("migration lock: %w", err)
		}
		if locked {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("migration lock: another migrate run held it for %s", migrationLockWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func migrate(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sqlDB.Close() }()
	if err := migrateApp(ctx, sqlDB, log); err != nil {
		return err
	}
	if err := ensureIndexes(ctx, pool, log, waitForIndexBuild); err != nil {
		return err
	}
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("river migrator: %w", err)
	}
	res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("river migrate: %w", err)
	}
	for _, v := range res.Versions {
		log.Info("applied river migration", "version", v.Version)
	}
	return GrantRoles(ctx, pool)
}

func migrateApp(ctx context.Context, sqlDB *sql.DB, log *slog.Logger) error {
	fsys, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("goose locker: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fsys, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("goose provider: %w", err)
	}
	for attempt := 1; ; attempt++ {
		results, err := provider.Up(ctx)
		if partial, ok := errors.AsType[*goose.PartialError](err); ok {
			results = partial.Applied
		}
		for _, r := range results {
			log.Info("applied migration", "source", r.Source.Path, "duration", r.Duration)
		}
		if err == nil {
			return nil
		}
		if !lockTimedOut(err) || attempt == lockTimeoutAttempts {
			return fmt.Errorf("apply migrations: %w", err)
		}
		// A migration that gave up waiting for a table lock, or lost a deadlock, rolled back; it is tried again once other queries ran.
		log.Warn("migration lock wait ended; retrying", "attempt", attempt)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(lockTimeoutPause):
		}
	}
}

// lockTimeoutAttempts and lockTimeoutPause bound the retries of a migration that set a short lock_timeout.
const (
	lockTimeoutAttempts = 10
	lockTimeoutPause    = time.Second
)

// lockTimedOut reports PostgreSQL's lock_not_available, raised when lock_timeout ends a lock wait,
// and deadlock_detected. Either way the migration rolled back, so applying it again is safe.
func lockTimedOut(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && (pgErr.Code == "55P03" || pgErr.Code == "40P01")
}
