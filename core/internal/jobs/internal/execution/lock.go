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

type sessionLock struct {
	key    string
	id     int64
	shared bool
}

const dispatchLockRetry = 2 * time.Second

const sessionLockRetry = 30 * time.Second

// WithSessionLock closes connections whose advisory lock cannot be released.
func WithSessionLock(ctx context.Context, pool *pgxpool.Pool, key string, id int64, fn func(*pgxpool.Conn) error) error {
	return withSessionLocks(ctx, pool, fn, sessionLockRetry, nil, sessionLock{key: key, id: id})
}

// WithSessionLockOrYield is WithSessionLock, but a job that finds the lock held ends without error when yield
// reports another queued job that starts within the retry interval, so contention does not pile up snoozed jobs.
// yield runs on the connection that tried the lock, so a contender never waits for a second one.
func WithSessionLockOrYield(ctx context.Context, pool *pgxpool.Pool, key string, id int64, yield func(conn *pgxpool.Conn, by time.Time) (bool, error), fn func(*pgxpool.Conn) error) error {
	busy := func(conn *pgxpool.Conn) error {
		covered, err := yield(conn, time.Now().Add(sessionLockRetry))
		if err != nil || covered {
			return err
		}
		return river.JobSnooze(sessionLockRetry)
	}
	return withSessionLocks(ctx, pool, fn, sessionLockRetry, busy, sessionLock{key: key, id: id})
}

// WithDispatchSessionLock takes the legacy exclusive lock without delaying a released dispatch slot.
func WithDispatchSessionLock(ctx context.Context, pool *pgxpool.Pool, key string, id int64, fn func(*pgxpool.Conn) error) error {
	return withSessionLocks(ctx, pool, fn, dispatchLockRetry, nil, sessionLock{key: key, id: id})
}

// WithRepositorySessionLock excludes installation-wide work and duplicate repository jobs.
func WithRepositorySessionLock(ctx context.Context, pool *pgxpool.Pool, installationKey string, installationID, repositoryID int64, fn func(*pgxpool.Conn) error) error {
	const repositoryKey = `hashtextextended('gitorgasm:ingest_repository:' || $1::bigint::text, 0)`
	return withSessionLocks(ctx, pool, fn, dispatchLockRetry, nil,
		sessionLock{key: installationKey, id: installationID, shared: true},
		sessionLock{key: repositoryKey, id: repositoryID})
}

// busy, if set, decides the result when the first lock is held elsewhere; otherwise the job snoozes for retry.
func withSessionLocks(ctx context.Context, pool *pgxpool.Pool, fn func(*pgxpool.Conn) error, retry time.Duration, busy func(*pgxpool.Conn) error, locks ...sessionLock) (result error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	acquired := 0
	discard := false
	defer func() {
		if acquired == 0 && !discard {
			conn.Release()
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		for i := acquired - 1; i >= 0 && !discard; i-- {
			lock := locks[i]
			suffix := ""
			if lock.shared {
				suffix = "_shared"
			}
			var unlocked bool
			unlockErr := conn.QueryRow(cleanup, `SELECT pg_advisory_unlock`+suffix+`(`+lock.key+`)`, lock.id).Scan(&unlocked)
			if unlockErr == nil && !unlocked {
				unlockErr = errors.New("session advisory lock was not held at release")
			}
			if unlockErr != nil {
				discard = true
				result = errors.Join(result, unlockErr)
			}
		}
		if discard {
			result = errors.Join(result, conn.Hijack().Close(cleanup))
		} else {
			conn.Release()
		}
	}()
	for _, lock := range locks {
		suffix := ""
		if lock.shared {
			suffix = "_shared"
		}
		var locked bool
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock`+suffix+`(`+lock.key+`)`, lock.id).Scan(&locked); err != nil {
			discard = true // The server may have acquired the lock before the client lost its response.
			return err
		}
		if !locked {
			if busy != nil && acquired == 0 {
				return busy(conn)
			}
			return river.JobSnooze(retry)
		}
		acquired++
	}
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
