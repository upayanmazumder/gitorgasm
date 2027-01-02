package execution

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// EnsureIncrementalWake queues the installation's incremental drain to start by at, unless a queued job
// already does. A zero at means now. Call it last in the transaction that records the dirty work, then commit:
// a locked due job also holds up River's scheduler. A running job, one queued to start after at, or one on its
// last attempt is not counted, because it may already have made its last claim or may be discarded.
func EnsureIncrementalWake(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64, at time.Time) error {
	return ensureIncrementalWake(ctx, tx, client, installationID, time.Time{}, at)
}

// deadlineSlack lets retry times written within one second share a wake.
const deadlineSlack = time.Second

// EnsureIncrementalWakeAt is EnsureIncrementalWake for a future deadline: a job that starts earlier than the slack
// does not count, since it may snooze past the deadline and leave it without a wake.
func EnsureIncrementalWakeAt(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64, at time.Time) error {
	return ensureIncrementalWake(ctx, tx, client, installationID, at.Add(-deadlineSlack), at)
}

func ensureIncrementalWake(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64, from, at time.Time) error {
	job := queue.IngestIncremental{InstallationID: installationID}
	if err := contributions.LockIngestionWakes(ctx, tx, installationID, job.Kind()); err != nil {
		return err
	}
	// The queued job stays locked until commit, so River cannot start it before this transaction's work is visible.
	queued, err := contributions.LockQueuedIngestionJobBetween(ctx, tx, installationID, job.Kind(), queue.GitHub, from, at)
	if err != nil || queued {
		return err
	}
	opts := job.InsertOpts()
	opts.ScheduledAt = at
	_, err = client.InsertTx(ctx, tx, job, &opts)
	return err
}

// IncrementalRetry queues, under the same lock as EnsureIncrementalWake, one drain of the installation that starts
// by the given time, or reuses a queued one that does, so a job that cannot take the installation lock can end.
func IncrementalRetry(ctx context.Context, conn *pgxpool.Conn, client *river.Client[pgx.Tx], installationID int64, by time.Time) error {
	return WithWorkerConn(ctx, conn, installationID, func(tx pgx.Tx) error {
		return EnsureIncrementalWake(ctx, tx, client, installationID, by)
	})
}
