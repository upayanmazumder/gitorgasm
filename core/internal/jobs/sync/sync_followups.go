package sync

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
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func (w *Worker) enqueueFollowups(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], started time.Time, delta tenancy.RepositorySyncDelta, seen int) error {
	return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		tombstoneDelta, err := tenancy.TombstoneUnseenRepositoriesWithDelta(ctx, tx, id, started)
		if err != nil {
			return err
		}
		delta.ScoreAffected = delta.ScoreAffected || tombstoneDelta.ScoreAffected
		delta.PublicExposed = delta.PublicExposed || tombstoneDelta.PublicExposed
		metaUpdate, changed, err := tenancy.InvalidateMetadataSnapshots(ctx, tx, id, delta)
		if err != nil {
			return err
		}
		if changed && metaUpdate.InputProvisional && metaUpdate.ProvisionalBucket != nil {
			if _, err := client.InsertTx(ctx, tx, queue.ScoreProvisional{InstallationID: id, Bucket: *metaUpdate.ProvisionalBucket}, nil); err != nil {
				return err
			}
		}
		if err := tenancy.SyncFinished(ctx, tx, id, seen, ""); err != nil {
			return err
		}
		full := queue.IngestContributions{InstallationID: id}
		queued, err := contributions.LockQueuedIngestionJob(ctx, tx, id, full.Kind(), queue.GitHub)
		if err != nil {
			return err
		}
		if !queued {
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
			if _, err := client.InsertTx(ctx, tx, full, opts); err != nil {
				return err
			}
		}
		if _, err := client.InsertTx(ctx, tx, queue.SyncPeople{InstallationID: id}, nil); err != nil {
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
		// Webhooks record dirtiness and enqueue independently in their own transaction.
		_, err = client.InsertTx(ctx, tx, queue.IngestIncremental{InstallationID: id}, nil)
		return err
	})
}
