package contributions

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// LockQueuedIngestionJob holds runnable work until the requesting transaction commits.
func LockQueuedIngestionJob(ctx context.Context, tx pgx.Tx, installationID int64, kind, queueName string) (bool, error) {
	var queued bool
	// Skip rows River may already be claiming. Pending jobs require external activation.
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM river_job WHERE kind = $2 AND queue = $3
		AND args @> jsonb_build_object('installation_id', $1::bigint)
		AND state IN ('available', 'scheduled', 'retryable')
		LIMIT 1 FOR UPDATE SKIP LOCKED
	)`, installationID, kind, queueName).Scan(&queued)
	return queued, err
}

// HasDirtySources reports durable incremental work, including rows the drain must prune.
func HasDirtySources(ctx context.Context, q store.DBTX, installationID int64) (bool, error) {
	var dirty bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM contribution_dirty_sources WHERE installation_id = $1)`, installationID).Scan(&dirty)
	return dirty, err
}
