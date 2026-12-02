package maintenance

import (
	"context"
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

func (s *System) ActiveInstallationIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT github_id FROM installations WHERE deleted_at IS NULL AND suspended_at IS NULL ORDER BY github_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}
