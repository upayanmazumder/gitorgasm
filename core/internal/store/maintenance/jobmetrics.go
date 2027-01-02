package maintenance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// IngestionCheckpointStall is longer than a transient request or normal retry jitter.
const IngestionCheckpointStall = 15 * time.Minute

// IngestionRunStall bounds an open run without progress whatever its job state: retries, backoff or no job at all.
const IngestionRunStall = 6 * time.Hour

// QuarantineReasons are the failure codes a quarantine records; any other code is reported as other.
var QuarantineReasons = []string{"invalid_object"}

// Sample parts are queried independently, so one failing query leaves the others current.
const (
	SampleQueue     = "queue"
	SampleIngestion = "ingestion"
	SampleIdleRuns  = "idle_runs"
	SampleDirty     = "dirty_sources"
	SampleSync      = "installation_sync"
)

// SampleParts lists every part of a job metrics sample.
var SampleParts = []string{SampleQueue, SampleIngestion, SampleIdleRuns, SampleDirty, SampleSync}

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
	IdleRuns               int64
	DirtySources           DirtySourceBacklog
	// Failed names the parts whose query failed; their fields are empty, not measured.
	Failed []string
}

// DirtySourceBacklog counts dirty sources of active installations by bounded state, never by source.
type DirtySourceBacklog struct {
	Pending     int64
	Backoff     int64
	Quarantined map[string]int64
	// OldestPending and OldestBackoff are the earliest first requests of sources due now and of sources waiting for a retry.
	OldestPending *time.Time
	OldestBackoff *time.Time
}

// jobMetrics is global worker maintenance, not a tenant-facing read. Each part runs on its own, so a failing
// query marks only its part failed; the joined error reports every failure.
func jobMetrics(ctx context.Context, q store.DBTX, kinds, queues []string) (JobMetricsSnapshot, error) {
	var result JobMetricsSnapshot
	var errs []error
	run := func(part string, read func() error) {
		if err := read(); err != nil {
			result.Failed = append(result.Failed, part)
			errs = append(errs, fmt.Errorf("%s: %w", part, err))
		}
	}
	run(SampleQueue, func() error {
		var err error
		result.Available, result.Due, err = queuePressure(ctx, q, kinds, queues)
		if err != nil {
			result.Available, result.Due = nil, nil
		}
		return err
	})
	run(SampleIngestion, func() error {
		err := checkpointStall(ctx, q, &result)
		if err != nil {
			result.OldestIngestCheckpoint, result.StalledIngestions = nil, 0
		}
		return err
	})
	run(SampleIdleRuns, func() error {
		var err error
		result.IdleRuns, err = idleRuns(ctx, q)
		return err
	})
	run(SampleDirty, func() error {
		var err error
		result.DirtySources, err = dirtySourceBacklog(ctx, q)
		return err
	})
	run(SampleSync, func() error {
		freshness, err := queries.InstallationSyncFreshness(ctx, q)
		if err != nil {
			return err
		}
		// sqlc types aggregate timestamps as interface{}; pgx yields time.Time or nil.
		result.OldestSyncSuccess = nullableTime(freshness.OldestSuccess)
		result.OldestSyncAnchor = nullableTime(freshness.OldestAnchor)
		result.NeverSynced = freshness.NeverSynced
		return nil
	})
	return result, errors.Join(errs...)
}

func queuePressure(ctx context.Context, q store.DBTX, kinds, queues []string) ([]AvailableJobs, []DueQueue, error) {
	var available []AvailableJobs
	var due []DueQueue
	// sqlc cannot express: river_job tables are not in the migrations schema
	rows, err := q.Query(ctx, `
		SELECT CASE WHEN kind = ANY($1::text[]) THEN kind ELSE 'other' END AS metric_kind,
		       CASE WHEN queue = ANY($2::text[]) THEN queue ELSE 'other' END AS metric_queue,
		       count(*)
		  FROM river_job
		 WHERE state = 'available'
		 GROUP BY 1, 2`, kinds, queues)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AvailableJobs
		if err := rows.Scan(&item.Kind, &item.Queue, &item.Count); err != nil {
			return nil, nil, err
		}
		available = append(available, item)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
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
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item DueQueue
		if err := rows.Scan(&item.Queue, &item.ScheduledAt); err != nil {
			return nil, nil, err
		}
		due = append(due, item)
	}
	return available, due, rows.Err()
}

// checkpointStall judges running attempts by checkpoint progress; it is what gitorgasm_ingestions_stalled reports.
func checkpointStall(ctx context.Context, q store.DBTX, result *JobMetricsSnapshot) error {
	// sqlc cannot express: river_job tables are not in the migrations schema
	return q.QueryRow(ctx, `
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
}

// idleRuns counts each open current-version run of an active installation that made no progress for
// IngestionRunStall while no ingestion job of its installation runs: retrying, backed off, discarded or never queued.
func idleRuns(ctx context.Context, q store.DBTX) (int64, error) {
	var count int64
	// sqlc cannot express: river_job tables are not in the migrations schema
	err := q.QueryRow(ctx, `
		SELECT count(*) FROM contribution_runs r
		JOIN installations i ON i.github_id = r.installation_id
		WHERE r.completed_at IS NULL AND r.input_version = $2::smallint AND i.deleted_at IS NULL AND i.suspended_at IS NULL
		AND GREATEST(r.started_at, (SELECT max(GREATEST(rr.collection_started_at, rr.checkpoint_at))
			FROM contribution_run_repositories rr WHERE rr.run_id = r.id)) <= statement_timestamp() - make_interval(secs => $1::float8)
		AND NOT EXISTS (SELECT FROM river_job j WHERE j.state = 'running'
			AND j.kind IN ('ingest_contributions', 'ingest_incremental', 'ingest_repository')
			AND j.args->>'installation_id' = r.installation_id::text)`,
		IngestionRunStall.Seconds(), contributions.InputVersion).Scan(&count)
	return count, err
}

func dirtySourceBacklog(ctx context.Context, q store.DBTX) (DirtySourceBacklog, error) {
	out := DirtySourceBacklog{Quarantined: make(map[string]int64)}
	rows, err := queries.DirtySourceBacklog(ctx, q, QuarantineReasons)
	if err != nil {
		return DirtySourceBacklog{}, err
	}
	for _, row := range rows {
		at := nullableTime(row.OldestRequested)
		switch row.State {
		case "quarantined":
			out.Quarantined[row.Reason] += row.Sources
		case "backoff":
			out.Backoff += row.Sources
			out.OldestBackoff = earliest(out.OldestBackoff, at)
		default:
			out.Pending += row.Sources
			out.OldestPending = earliest(out.OldestPending, at)
		}
	}
	return out, nil
}

func earliest(a, b *time.Time) *time.Time {
	if a == nil || (b != nil && b.Before(*a)) {
		return b
	}
	return a
}

func nullableTime(v any) *time.Time {
	if t, ok := v.(time.Time); ok {
		return &t
	}
	return nil
}
