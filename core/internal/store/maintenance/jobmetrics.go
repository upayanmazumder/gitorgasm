package maintenance

import (
	"context"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// AvailableJobs is a bounded kind/queue aggregate, never an individual job.
type AvailableJobs struct {
	Kind  string
	Queue string
	Count int64
}

type DueQueue struct {
	Queue       string
	ScheduledAt time.Time
}

// JobMetricsSnapshot describes queue pressure and active installation metadata sync freshness.
type JobMetricsSnapshot struct {
	Available         []AvailableJobs
	Due               []DueQueue
	OldestSyncSuccess *time.Time
	OldestSyncAnchor  *time.Time
	NeverSynced       int64
}

// jobMetrics is global worker maintenance, not a tenant-facing read.
func jobMetrics(ctx context.Context, q store.DBTX, kinds, queues []string) (JobMetricsSnapshot, error) {
	var result JobMetricsSnapshot
	rows, err := q.Query(ctx, `
		SELECT CASE WHEN kind = ANY($1::text[]) THEN kind ELSE 'other' END AS metric_kind,
		       CASE WHEN queue = ANY($2::text[]) THEN queue ELSE 'other' END AS metric_queue,
		       count(*)
		  FROM river_job
		 WHERE state = 'available'
		 GROUP BY 1, 2`, kinds, queues)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AvailableJobs
		if err := rows.Scan(&item.Kind, &item.Queue, &item.Count); err != nil {
			return result, err
		}
		result.Available = append(result.Available, item)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	rows.Close()
	rows, err = q.Query(ctx, `
		SELECT CASE WHEN queue = ANY($1::text[]) THEN queue ELSE 'other' END AS metric_queue,
		       min(scheduled_at)
		  FROM river_job
		 WHERE state IN ('available', 'retryable', 'scheduled') AND scheduled_at <= statement_timestamp()
		 GROUP BY 1`, queues)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var item DueQueue
		if err := rows.Scan(&item.Queue, &item.ScheduledAt); err != nil {
			return result, err
		}
		result.Due = append(result.Due, item)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	rows.Close()
	err = q.QueryRow(ctx, `
		SELECT min(s.last_succeeded_at), min(coalesce(s.last_succeeded_at, i.created_at)),
		       count(*) FILTER (WHERE s.last_succeeded_at IS NULL)
		  FROM installations i
		  LEFT JOIN sync_state s ON s.installation_id = i.github_id
		 WHERE i.deleted_at IS NULL AND i.suspended_at IS NULL`).Scan(
		&result.OldestSyncSuccess, &result.OldestSyncAnchor, &result.NeverSynced)
	return result, err
}
