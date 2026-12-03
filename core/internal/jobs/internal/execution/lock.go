package execution

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// WithSessionLock closes connections whose advisory lock cannot be released.
func WithSessionLock(ctx context.Context, pool *pgxpool.Pool, key string, id int64, fn func(*pgxpool.Conn) error) (result error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(`+key+`)`, id).Scan(&locked); err != nil {
		conn.Release()
		return err
	}
	if !locked {
		conn.Release()
		return river.JobSnooze(30 * time.Second)
	}
	// Defer the unlock so a panicking callback still releases its connection and
	// lock before the panic reaches River. The cleanup must outlive a cancelled
	// job context, but still give up on an unresponsive server.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		var unlocked bool
		unlockErr := conn.QueryRow(cleanup, `SELECT pg_advisory_unlock(`+key+`)`, id).Scan(&unlocked)
		if unlockErr == nil && !unlocked {
			unlockErr = errors.New("session advisory lock was not held at release")
		}
		if unlockErr != nil {
			result = errors.Join(result, unlockErr, conn.Hijack().Close(cleanup))
			return
		}
		conn.Release()
	}()
	return fn(conn)
}

// WithWorkerConn binds a short tenant transaction on the session-lock connection.
func WithWorkerConn(ctx context.Context, conn *pgxpool.Conn, installationID int64, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := store.BindWorker(ctx, tx, installationID); err != nil {
			return err
		}
		return fn(tx)
	})
}
