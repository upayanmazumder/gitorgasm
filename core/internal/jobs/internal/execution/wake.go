package execution

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// EnsureIncrementalWake queues the installation's incremental drain to start by at, unless a queued job
// already does. A zero at means now. Call it last in the transaction that records the dirty work, then commit:
// a locked due job also holds up River's scheduler. A running job, one queued to start after at, or one on its
// last attempt is not counted, because it may already have made its last claim or may be discarded.
func EnsureIncrementalWake(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64, at time.Time) error {
	job := queue.IngestIncremental{InstallationID: installationID}
	if err := contributions.LockIngestionWakes(ctx, tx, installationID, job.Kind()); err != nil {
		return err
	}
	// The queued job stays locked until commit, so River cannot start it before this transaction's work is visible.
	queued, err := contributions.LockQueuedIngestionJobBy(ctx, tx, installationID, job.Kind(), queue.GitHub, at)
	if err != nil || queued {
		return err
	}
	opts := job.InsertOpts()
	opts.ScheduledAt = at
	_, err = client.InsertTx(ctx, tx, job, &opts)
	return err
}

// IncrementalWaiting reports, under the same lock as EnsureIncrementalWake, a queued drain of the installation that
// starts by the given time, so a job that cannot take the installation lock can leave the work to it.
func IncrementalWaiting(ctx context.Context, pool *pgxpool.Pool, installationID int64, by time.Time) (bool, error) {
	job := queue.IngestIncremental{InstallationID: installationID}
	var waiting bool
	err := store.WithWorker(ctx, pool, installationID, func(tx pgx.Tx) error {
		if err := contributions.LockIngestionWakes(ctx, tx, installationID, job.Kind()); err != nil {
			return err
		}
		var err error
		waiting, err = contributions.LockQueuedIngestionJobBy(ctx, tx, installationID, job.Kind(), queue.GitHub, by)
		return err
	})
	return waiting, err
}
