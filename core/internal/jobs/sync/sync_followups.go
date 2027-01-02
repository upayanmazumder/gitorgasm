package sync

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	notifyjobs "github.com/upayanmazumder/gitorgasm/core/internal/jobs/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// enqueueFollowups ends a pass that listed every repository. With deferredParents some forks still have no stored
// parent, and a collection would count them as if they were no fork, so the next sync looks them up and queues it.
func (w *Worker) enqueueFollowups(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], started time.Time, delta tenancy.RepositorySyncDelta, seen int, keep []int64, deferredParents bool) error {
	return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		tombstoneDelta, err := tenancy.TombstoneUnseenRepositoriesWithDelta(ctx, tx, id, started, keep)
		if err != nil {
			return err
		}
		delta.ScoreAffected = delta.ScoreAffected || tombstoneDelta.ScoreAffected
		delta.PublicExposed = delta.PublicExposed || tombstoneDelta.PublicExposed
		delta.Removed += tombstoneDelta.Removed
		metaUpdate, changed, err := tenancy.InvalidateMetadataSnapshots(ctx, tx, id, delta)
		if err != nil {
			return err
		}
		if changed && metaUpdate.InputProvisional {
			if err := scoring.ScheduleProvisional(ctx, tx, client, id, w.Now()); err != nil {
				return err
			}
		}
		if err := tenancy.SyncFinished(ctx, tx, id, seen, ""); err != nil {
			return err
		}
		// A pass where every repository is new is the first sync of the installation: nothing changed
		// from the members' point of view.
		if (delta.Added > 0 || delta.Removed > 0) && (delta.Added != int64(seen) || delta.Removed > 0) {
			if err := notifyjobs.Enqueue(ctx, tx, client, id, func(login string) (queue.NotifyInstallation, bool) {
				return notifyjobs.RepositoriesChanged(id, login, delta.Added, delta.Removed, started), true
			}); err != nil {
				return err
			}
		}
		if deferredParents {
			err = tenancy.EnqueueFollowUpSync(ctx, tx, client, id, w.clock().Add(parentLookupDelay))
		} else {
			err = enqueueCollection(ctx, tx, client, id, started)
		}
		if err != nil {
			return err
		}
		if err := people.EnqueueSync(ctx, tx, client, id); err != nil {
			return err
		}
		// A successful sync can recover a score job that exhausted its attempts.
		generation, err := scores.WorkerUnpublishedGeneration(ctx, tx, id)
		if err != nil {
			return err
		}
		if generation > 0 {
			if _, err := client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: generation}, nil); err != nil {
				return err
			}
		}
		dirty, err := contributions.HasDirtySources(ctx, tx, id)
		if err != nil || !dirty {
			return err
		}
		// Webhooks record dirtiness and wake the drain independently in their own transaction.
		return execution.EnsureIncrementalWake(ctx, tx, client, id, time.Time{})
	})
}

// enqueueCollection queues the installation's full collection unless one is already queued.
func enqueueCollection(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], id int64, started time.Time) error {
	full := queue.IngestContributions{InstallationID: id}
	queued, err := contributions.LockQueuedIngestionJob(ctx, tx, id, full.Kind(), queue.GitHub)
	if err != nil || queued {
		return err
	}
	// A full pass starts no sooner than store.SyncGap after the last one. Hold it until that time,
	// whatever the wait: a prior collection that ran late leaves a valid refresh far from it, and
	// a pass dropped here would not come back. The ingest worker applies the same gate, so an
	// early pass would only do nothing. Queued passes coalesce, so repeated syncs add no more.
	last, err := contributions.LastFullCollection(ctx, tx, id)
	if err != nil {
		return err
	}
	var opts *river.InsertOpts
	if contributions.CollectionWait(last, started) > 0 {
		opts = &river.InsertOpts{ScheduledAt: last.WindowEnd.Add(store.SyncGap)}
	}
	_, err = client.InsertTx(ctx, tx, full, opts)
	return err
}
