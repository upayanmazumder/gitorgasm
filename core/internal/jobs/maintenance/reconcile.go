package maintenance

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// ReconcileWorker enqueues a refresh sync for every active installation whose store.SyncGap is over,
// a drain for claimable dirty sources without a job, and a status check for every suspended one.
// Each installation is judged on its own sync and collection history, inside its own transactions.
type ReconcileWorker struct {
	river.WorkerDefaults[queue.Reconcile]
	Pool        *pgxpool.Pool
	Maintenance *maintenance.System
}

func (w *ReconcileWorker) Work(ctx context.Context, _ *river.Job[queue.Reconcile]) error {
	installations, err := w.Maintenance.LiveInstallations(ctx)
	if err != nil {
		return err
	}
	client := river.ClientFromContext[pgx.Tx](ctx)
	for _, inst := range installations {
		id := inst.ID
		if inst.Suspended {
			if err := store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
				return recheckSuspension(ctx, tx, client, id)
			}); err != nil {
				return err
			}
			continue
		}
		if err := store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
			if err := recoverCollection(ctx, tx, client, id); err != nil {
				return err
			}
			return recoverDrain(ctx, tx, client, id)
		}); err != nil {
			return err
		}
		if err := store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
			// A pass that is queued or running covers this one. River's own uniqueness lasts one minute.
			if _, live, err := tenancy.LiveSyncJobID(ctx, tx, id); err != nil || live {
				return err
			}
			until, err := tenancy.RefreshGapUntil(ctx, tx, id, false)
			if err != nil || until != nil {
				return err
			}
			_, _, err = tenancy.EnqueueSync(ctx, tx, client, queue.SyncInstallation{InstallationID: id, Refresh: true})
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// recheckSuspension queues a sync that re-reads a suspended installation from GitHub. ADR 0009 lets
// only that live read lift a stored suspension, and the unsuspend webhook's own follow-up can fail
// for good, so this is the background path that does not depend on a member signing in. It is an
// event sync, not a refresh, so store.SyncGap cannot hold it back; a queued or running sync covers it,
// and the reconcile interval bounds it to one GitHub read per installation per pass. The sync stops
// after that read while GitHub still reports the suspension, and collection is never queued from here,
// so nothing is collected until GitHub lifts it.
func recheckSuspension(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], id int64) error {
	if _, live, err := tenancy.LiveSyncJobID(ctx, tx, id); err != nil || live {
		return err
	}
	_, _, err := tenancy.EnqueueSync(ctx, tx, client, queue.SyncInstallation{InstallationID: id})
	return err
}

// recoverCollection queues a full pass for an installation that has none of the current input version.
// Only a new pass rebuilds it, and the sync gap must not delay that, so this runs apart from the sync
// decision. The pass has its own gate. It coalesces only with a queued pass that is already due, so a
// coordinator queued hours ahead to resume a blocked run does not delay the rebuild.
func recoverCollection(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], id int64) error {
	synced, err := tenancy.HasSynced(ctx, tx, id)
	if err != nil || !synced {
		return err
	}
	last, err := contributions.LastFullCollection(ctx, tx, id)
	if err != nil || !contributions.NeedsRebuild(last) {
		return err
	}
	full := queue.IngestContributions{InstallationID: id}
	// A zero bound counts jobs due by the statement's own time.
	queued, err := contributions.LockQueuedIngestionJobBy(ctx, tx, id, full.Kind(), queue.GitHub, time.Time{})
	if err != nil || queued {
		return err
	}
	_, err = client.InsertTx(ctx, tx, full, nil)
	return err
}

// recoverDrain queues an incremental drain for claimable sources that have no live job: River can discard
// a job on its last attempt before the continuation that the attempt would book commits. It must be the
// transaction's last step, since the wake it books stays locked until commit.
func recoverDrain(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], id int64) error {
	claimable, err := contributions.HasClaimableDirtySource(ctx, tx, id)
	if err != nil || !claimable {
		return err
	}
	job := queue.IngestIncremental{InstallationID: id}
	if live, err := contributions.LiveIngestionJob(ctx, tx, id, job.Kind(), queue.GitHub); err != nil || live {
		return err
	}
	return execution.EnsureIncrementalWake(ctx, tx, client, id, time.Time{})
}
