package maintenance

import (
	"context"
	"time"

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

// InstallationIDsDueForSync lists active installations that did not sync successfully within cooldown.
func (s *System) InstallationIDsDueForSync(ctx context.Context, cooldown time.Duration) ([]int64, error) {
	return queries.InstallationIDsDueForSync(ctx, s.pool, cooldown.Seconds())
}
