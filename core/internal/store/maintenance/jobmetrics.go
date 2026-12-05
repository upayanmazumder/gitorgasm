package maintenance

import (
	"context"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// IngestionCheckpointStall is longer than a transient request or normal retry jitter.
const IngestionCheckpointStall = 15 * time.Minute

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
	Available              []AvailableJobs
	Due                    []DueQueue
	OldestSyncSuccess      *time.Time
	OldestSyncAnchor       *time.Time
	NeverSynced            int64
	OldestIngestCheckpoint *time.Time
	StalledIngestions      int64
}

// jobMetrics is global worker maintenance, not a tenant-facing read.
func jobMetrics(ctx context.Context, q store.DBTX, kinds, queues []string) (JobMetricsSnapshot, error) {
	var result JobMetricsSnapshot
	// sqlc cannot express: river_job tables are not in the migrations schema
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
	// sqlc cannot express: river_job tables are not in the migrations schema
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
	// sqlc cannot express: river_job tables are not in the migrations schema
	err = q.QueryRow(ctx, `
		WITH running AS (
			SELECT j.args->>'installation_id' AS installation_id, j.kind, min(j.attempted_at) AS started
			FROM river_job j
			WHERE j.state = 'running' AND j.kind IN ('ingest_contributions', 'ingest_incremental')
			GROUP BY 1, 2
		), anchors AS (
			SELECT GREATEST(j.started, progress.checkpoint) AS anchor
			FROM running j JOIN installations i ON j.installation_id = i.github_id::text
			JOIN LATERAL (
				SELECT r.id, r.source_scope FROM contribution_runs r
				WHERE r.installation_id = i.github_id AND r.completed_at IS NULL
				ORDER BY r.id LIMIT 1
			) active ON (active.source_scope IS NULL) = (j.kind = 'ingest_contributions')
			CROSS JOIN LATERAL (
				SELECT max(r.checkpoint_at) AS checkpoint FROM contribution_run_repositories r
				WHERE r.run_id = active.id
			) progress
			WHERE i.deleted_at IS NULL AND i.suspended_at IS NULL
			AND NOT EXISTS (SELECT FROM contribution_run_repositories rr
				WHERE rr.run_id = active.id AND rr.collection_started_at IS NOT NULL)
			UNION ALL
			SELECT GREATEST(rr.collection_started_at, rr.checkpoint_at) AS anchor
			FROM contribution_run_repositories rr
			JOIN contribution_runs r ON r.id = rr.run_id AND r.completed_at IS NULL
			JOIN installations i ON i.github_id = r.installation_id
			JOIN river_job j ON j.id = rr.river_job_id AND j.kind = 'ingest_repository'
			WHERE rr.phase NOT IN ('done','skipped')
			  AND (j.state = 'running' OR j.state = 'available')
			  AND i.deleted_at IS NULL AND i.suspended_at IS NULL
		)
		SELECT min(anchor), count(*) FILTER (WHERE anchor <= statement_timestamp() - make_interval(secs => $1::float8))
		FROM anchors`, IngestionCheckpointStall.Seconds()).Scan(&result.OldestIngestCheckpoint, &result.StalledIngestions)
	if err != nil {
		return result, err
	}
	freshness, err := queries.InstallationSyncFreshness(ctx, q)
	if err != nil {
		return result, err
	}
	// sqlc types aggregate timestamps as interface{}; pgx yields time.Time or nil.
	result.OldestSyncSuccess = nullableTime(freshness.OldestSuccess)
	result.OldestSyncAnchor = nullableTime(freshness.OldestAnchor)
	result.NeverSynced = freshness.NeverSynced
	return result, nil
}

func nullableTime(v any) *time.Time {
	if t, ok := v.(time.Time); ok {
		return &t
	}
	return nil
}
