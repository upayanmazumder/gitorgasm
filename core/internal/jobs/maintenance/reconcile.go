package maintenance

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// ReconcileWorker enqueues a refresh sync for every active installation whose store.SyncGap is over.
// Each installation is judged on its own sync and collection history, inside its own transaction.
type ReconcileWorker struct {
	river.WorkerDefaults[queue.Reconcile]
	Pool        *pgxpool.Pool
	Maintenance *maintenance.System
}

func (w *ReconcileWorker) Work(ctx context.Context, _ *river.Job[queue.Reconcile]) error {
	ids, err := w.Maintenance.ActiveInstallationIDs(ctx)
	if err != nil {
		return err
	}
	client := river.ClientFromContext[pgx.Tx](ctx)
	for _, id := range ids {
		if err := store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
			// A pass that is queued or running covers this one. River's own uniqueness lasts one minute.
			if _, live, err := tenancy.LiveSyncJobID(ctx, tx, id); err != nil || live {
				return err
			}
			until, err := tenancy.RefreshGapUntil(ctx, tx, id, contributions.InputVersion, false)
			if err != nil || until != nil {
				return err
			}
			if err := tenancy.SyncRequested(ctx, tx, id); err != nil {
				return err
			}
			_, err = client.InsertTx(ctx, tx, queue.SyncInstallation{InstallationID: id, Refresh: true}, nil)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
