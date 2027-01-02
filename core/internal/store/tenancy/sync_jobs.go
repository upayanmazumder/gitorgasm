package tenancy

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
)

// EnqueueSync records a sync request and queues a pass unless a job that has not started yet covers it.
// A running pass may already have read what changed, so it never absorbs a request. A refresh joins
// any waiting sync; an event joins only another event, because a refresh skips itself inside
// store.SyncGap. The sync_state row SyncRequested writes serializes producers of one installation.
func EnqueueSync(ctx context.Context, tx pgx.Tx, jobs *river.Client[pgx.Tx], args queue.SyncInstallation) (jobID int64, joined bool, err error) {
	if err := SyncRequested(ctx, tx, args.InstallationID); err != nil {
		return 0, false, err
	}
	var id int64
	// sqlc cannot express: river_job is not in the migrations schema.
	// A pass restarts its listing on every attempt, so any job that is not running covers the request:
	// one waiting, snoozed until a rate limit resets, or retrying with at least two attempts left, so
	// one more failure cannot drop it. SKIP LOCKED passes over a job River is claiming. River's
	// scheduler locks due scheduled rows without SKIP LOCKED, so it waits for this short transaction.
	err = tx.QueryRow(ctx, `SELECT id FROM river_job WHERE kind = $1
		AND args @> jsonb_build_object('installation_id', $2::bigint)
		AND state IN ('available', 'scheduled', 'retryable') AND attempt < max_attempts - 1
		AND NOT ($3::boolean AND COALESCE((args->>'refresh')::boolean, false))
		ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`, args.Kind(), args.InstallationID, !args.Refresh).Scan(&id)
	switch {
	case err == nil:
		return id, true, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return 0, false, err
	}
	res, err := jobs.InsertTx(ctx, tx, args, nil)
	if err != nil {
		return 0, false, err
	}
	return res.Job.ID, false, nil
}

// EnqueueFollowUpSync queues a pass that runs at at, to finish work that the caller's pass left, unless an event's
// pass that has not started yet runs by then. It records no request: nothing changed at GitHub. The caller's
// transaction must have written the installation's sync_state row, which serializes it with EnqueueSync.
func EnqueueFollowUpSync(ctx context.Context, tx pgx.Tx, jobs *river.Client[pgx.Tx], installationID int64, at time.Time) error {
	args := queue.SyncInstallation{InstallationID: installationID}
	var id int64
	// sqlc cannot express: river_job is not in the migrations schema. A refresh may skip itself, so it is no cover.
	err := tx.QueryRow(ctx, `SELECT id FROM river_job WHERE kind = $1
		AND args @> jsonb_build_object('installation_id', $2::bigint)
		AND state IN ('available', 'scheduled', 'retryable') AND attempt < max_attempts - 1
		AND NOT COALESCE((args->>'refresh')::boolean, false) AND scheduled_at <= $3
		ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`, args.Kind(), installationID, at).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	_, err = jobs.InsertTx(ctx, tx, args, &river.InsertOpts{ScheduledAt: at})
	return err
}
