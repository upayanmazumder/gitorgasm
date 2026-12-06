package maintenance

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// System restricts privileged maintenance to fixed global operations.
type System struct {
	pool *pgxpool.Pool
}

func NewSystem(pool *pgxpool.Pool) *System { return &System{pool: pool} }

func (s *System) PurgeExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	return purgeExpiredSessions(ctx, s.pool, now)
}

func (s *System) PurgeWebhookDeliveries(ctx context.Context, processedBefore, unprocessedBefore time.Time) (int64, error) {
	return purgeWebhookDeliveries(ctx, s.pool, processedBefore, unprocessedBefore)
}

func (s *System) JobMetrics(ctx context.Context, kinds, queues []string) (JobMetricsSnapshot, error) {
	return jobMetrics(ctx, s.pool, kinds, queues)
}

// InstallationIDsDueForSync lists active installations that did not sync successfully within cooldown
// and have no sync job queued or running. A job that is already live covers the request.
func (s *System) InstallationIDsDueForSync(ctx context.Context, cooldown time.Duration) ([]int64, error) {
	due, err := queries.InstallationIDsDueForSync(ctx, s.pool, cooldown.Seconds())
	if err != nil {
		return nil, err
	}
	// sqlc cannot express: river_job is not in the migrations schema.
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT (args->>'installation_id')::bigint FROM river_job
		WHERE kind = 'sync_installation' AND state IN ('available', 'pending', 'retryable', 'scheduled', 'running')`)
	if err != nil {
		return nil, err
	}
	live, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(due, func(id int64) bool { return slices.Contains(live, id) }), nil
}
