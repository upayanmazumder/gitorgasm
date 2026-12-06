package maintenance

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// ReconcileWorker enqueues a sync for every active installation that has not synced within tenancy.SyncCooldown.
type ReconcileWorker struct {
	river.WorkerDefaults[queue.Reconcile]
	Pool        *pgxpool.Pool
	Maintenance *maintenance.System
}

func (w *ReconcileWorker) Work(ctx context.Context, _ *river.Job[queue.Reconcile]) error {
	ids, err := w.Maintenance.InstallationIDsDueForSync(ctx, tenancy.SyncCooldown)
	if err != nil {
		return err
	}
	client := river.ClientFromContext[pgx.Tx](ctx)
	for _, id := range ids {
		if err := store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
			if err := tenancy.SyncRequested(ctx, tx, id); err != nil {
				return err
			}
			_, err := client.InsertTx(ctx, tx, queue.SyncInstallation{InstallationID: id}, nil)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
