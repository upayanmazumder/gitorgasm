package people

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
)

// EnqueueSync queues a people pass unless a job that is not running covers it. A running pass may
// already have read what changed, so it never absorbs a request, and the waiting pass does not resume
// pages staged before it. Callers bind the transaction to the installation.
func EnqueueSync(ctx context.Context, tx pgx.Tx, jobs *river.Client[pgx.Tx], installationID int64) error {
	// Concurrent producers join one waiting job instead of each queuing a pass.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:enqueue_sync_people:' || $1::bigint::text, 0))`, installationID); err != nil {
		return err
	}
	latest, err := queries.LatestRunID(ctx, tx, installationID)
	if err != nil {
		return err
	}
	args := queue.SyncPeople{InstallationID: installationID, AfterRun: latest}
	// sqlc cannot express: river_job is not in the migrations schema.
	// Any job that is not running covers the request once it starts after every run staged now, so the
	// locked row's after_run moves up and its next attempt restarts from the first page. A job with at
	// least two attempts left is joined, so one more failure cannot drop the request. A job with a staged
	// run newer than its after_run, such as a snoozed pass, would delete that run's pages, so it is not
	// joined and a new job reads after it. SKIP LOCKED passes over a job River is claiming; River's
	// scheduler waits for this short transaction on a due row.
	tag, err := tx.Exec(ctx, `UPDATE river_job j SET args = jsonb_set(j.args, '{after_run}', to_jsonb($3::bigint))
		FROM (SELECT id FROM river_job WHERE kind = $1
			AND args @> jsonb_build_object('installation_id', $2::bigint)
			AND state IN ('available', 'scheduled', 'retryable') AND attempt < max_attempts - 1
			AND $3::bigint <= COALESCE((args->>'after_run')::bigint, 0)
			ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED) w
		WHERE j.id = w.id`, args.Kind(), installationID, latest)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	_, err = jobs.InsertTx(ctx, tx, args, nil)
	return err
}
