package scores

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

type ProcessingStatus struct {
	Ingestion          ProcessingStage        `json:"ingestion"`
	Scoring            ProcessingStage        `json:"scoring"`
	Repositories       *RepositoryProgress    `json:"repositories"`
	ActiveRepositories []repositoryCheckpoint `json:"active_repositories,omitempty"`
}

type ProcessingStage struct {
	State   string     `json:"state"`
	RetryAt *time.Time `json:"retry_at"`
}

type RepositoryProgress struct {
	Completed int64 `json:"completed"`
	Total     int64 `json:"total"`
}

type repositoryCheckpoint struct {
	Repository      string     `json:"repository"`
	Phase           string     `json:"phase"`
	EventsCollected int64      `json:"events_collected"`
	CheckpointAt    *time.Time `json:"checkpoint_at"`
}

// GetProcessingStatus projects live attempts and durable publication state without exposing queue rows.
func GetProcessingStatus(ctx context.Context, q store.DBTX, installationID, userID int64) (ProcessingStatus, error) {
	var out ProcessingStatus
	var progress RepositoryProgress
	var hasFullRun bool
	// sqlc cannot express: joins river_job, which is not in the migrations schema.
	err := q.QueryRow(ctx, processingStatusSQL, installationID, userID,
		queue.IngestionTimeout.Seconds(), queue.ScoringTimeout.Seconds(),
		queue.IngestContributions{}.Kind(), queue.IngestIncremental{}.Kind(), queue.ScoreOrganization{}.Kind(),
		contributions.InputVersion, queue.IngestRepository{}.Kind(), queue.ScoreProvisional{}.Kind(),
		contributions.ResumeCutoff(time.Now())).
		Scan(&out.Ingestion.State, &out.Ingestion.RetryAt, &out.Scoring.State, &out.Scoring.RetryAt,
			&hasFullRun, &progress.Completed, &progress.Total, &out.ActiveRepositories)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, store.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if out.Ingestion.RetryAt != nil {
		*out.Ingestion.RetryAt = out.Ingestion.RetryAt.UTC()
	}
	if out.Scoring.RetryAt != nil {
		*out.Scoring.RetryAt = out.Scoring.RetryAt.UTC()
	}
	if hasFullRun {
		out.Repositories = &progress
	}
	for i := range out.ActiveRepositories {
		if at := out.ActiveRepositories[i].CheckpointAt; at != nil {
			*at = at.UTC()
		}
	}
	return out, nil
}

// A queued drain that only wakes backed-off sources is a retry after failure, and none when they are all parked; with no live job any unparked dirty source fails ingestion.
// River's 1h rescue window is not a retry schedule. Running rows stay recovering after the worker timeout
// until River reschedules or finalizes them. A scheduled checkpoint is not a failed attempt.
// The oldest run the worker would resume owns ingestion (GetPendingRunKind). The other job kind snoozes until it finishes.
const processingStatusSQL = `WITH tenant AS (
	SELECT i.github_id, s.generation, s.scored_generation, s.last_ingested_at, s.last_failed_at,
		s.input_provisional, s.provisional_bucket,
		owner.id AS active_run_id, owner.source_repository_id, owner.kind AS ingestion_kind
	FROM installations i JOIN session_installations ui ON ui.installation_id = i.github_id AND ui.user_id = $2
	LEFT JOIN scoring_state s ON s.installation_id = i.github_id
	LEFT JOIN LATERAL (
		SELECT cr.id, cr.source_repository_id, CASE WHEN cr.source_scope IS NULL THEN $5::text ELSE $6::text END AS kind
		FROM contribution_runs cr
		WHERE cr.installation_id = i.github_id AND cr.input_version = $8 AND cr.completed_at IS NULL
			AND cr.started_at >= $11 AND (cr.source_repository_id IS NULL OR EXISTS (
				SELECT FROM repositories r WHERE r.github_id = cr.source_repository_id
					AND r.installation_id = cr.installation_id AND r.deleted_at IS NULL))
		ORDER BY cr.id LIMIT 1
	) owner ON true
	WHERE i.github_id = $1 AND i.deleted_at IS NULL
), live_jobs AS (
	SELECT j.kind IN ($7, $10) AS scoring, j.kind,
		CASE WHEN j.state = 'running' THEN CASE
			WHEN j.attempted_at > now() - make_interval(secs => CASE WHEN j.kind IN ($7, $10) THEN $4::float8 ELSE $3::float8 END)
				THEN 'running'
			ELSE 'recovering' END
			WHEN j.state = 'retryable' THEN 'retrying'
			ELSE 'queued' END AS state,
		CASE WHEN j.state IN ('available', 'scheduled', 'retryable') AND j.scheduled_at > now()
			THEN j.scheduled_at END AS retry_at
	FROM tenant t JOIN river_job j ON j.args @> jsonb_build_object('installation_id', t.github_id)
	WHERE j.state IN ('available', 'scheduled', 'retryable', 'running')
	AND ((j.kind IN ($5, $6) AND (t.ingestion_kind IS NULL OR j.kind = t.ingestion_kind)
		AND (j.kind <> $5 OR NOT EXISTS (
			SELECT FROM contribution_run_repositories rr JOIN river_job child ON child.id = rr.river_job_id
			WHERE rr.run_id = t.active_run_id AND child.kind = $9
			  AND child.state IN ('available', 'scheduled', 'retryable', 'running')
		)))
		OR (j.kind = $9 AND t.ingestion_kind = $5 AND j.args->>'run_id' = t.active_run_id::text
			AND EXISTS (SELECT FROM contribution_run_repositories rr
				WHERE rr.run_id = t.active_run_id AND rr.river_job_id = j.id
				  AND rr.repository_id::text = j.args->>'repository_id' AND rr.phase NOT IN ('done','skipped')))
		OR (t.generation > t.scored_generation AND (
			(j.kind = $7 AND NOT t.input_provisional AND j.args->>'generation' = t.generation::text)
			OR (j.kind = $10 AND t.input_provisional
				AND j.args->>'bucket' = to_char(t.provisional_bucket AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))
		)))
), current_jobs AS (
	SELECT DISTINCT ON (scoring) scoring, kind, state, retry_at FROM live_jobs
	ORDER BY scoring,
		CASE WHEN state = 'running' THEN 0 WHEN state = 'recovering' THEN 1 ELSE 2 END,
		retry_at NULLS FIRST, (state = 'queued') DESC
)
SELECT COALESCE(CASE WHEN ingestion.state = 'queued' AND ingestion.kind = $6 AND t.active_run_id IS NULL
		AND NOT dirty.due AND dirty.next_retry_at IS NULL AND dirty.parked THEN NULL
		WHEN ingestion.state = 'queued' AND ingestion.kind = $6 AND t.active_run_id IS NULL
		AND NOT dirty.due AND dirty.next_retry_at IS NOT NULL THEN 'retrying' ELSE ingestion.state END, CASE
		WHEN t.last_failed_at IS NOT NULL OR EXISTS (
			SELECT FROM contribution_runs cr
			WHERE cr.installation_id = t.github_id AND cr.completed_at IS NULL AND (cr.source_scope IS NULL OR EXISTS (
				SELECT FROM repositories r WHERE r.github_id = cr.source_repository_id
					AND r.installation_id = cr.installation_id AND r.deleted_at IS NULL))
		) OR dirty.unresolved THEN 'failed'
		WHEN t.last_ingested_at IS NOT NULL THEN 'complete' ELSE 'idle' END),
	CASE WHEN ingestion.state = 'queued' AND ingestion.kind = $6 AND t.active_run_id IS NULL
		AND NOT dirty.due AND dirty.next_retry_at IS NULL AND dirty.parked THEN NULL ELSE ingestion.retry_at END,
	COALESCE(scoring.state, CASE WHEN t.generation > t.scored_generation THEN 'failed'
		WHEN t.scored_generation > 0 THEN 'complete' ELSE 'idle' END), scoring.retry_at,
	full_run.id IS NOT NULL, progress.completed, progress.total, checkpoints.active_repositories
FROM tenant t
LEFT JOIN current_jobs ingestion ON NOT ingestion.scoring
LEFT JOIN current_jobs scoring ON scoring.scoring
LEFT JOIN LATERAL (
	SELECT cr.id FROM contribution_runs cr
	WHERE cr.installation_id = t.github_id AND cr.completed_at IS NULL AND cr.source_scope IS NULL
		AND cr.input_version = $8 AND cr.started_at >= $11
	ORDER BY cr.id DESC LIMIT 1
) full_run ON true
CROSS JOIN LATERAL (
	SELECT count(*) FILTER (WHERE NOT d.parked) > 0 AS unresolved, COALESCE(bool_or(d.parked), false) AS parked,
		COALESCE(bool_or(d.quarantined_at IS NULL AND (d.retry_at IS NULL OR d.retry_at <= now())), false) AS due,
		min(d.retry_at) FILTER (WHERE d.quarantined_at IS NULL AND d.retry_at > now() AND NOT d.parked) AS next_retry_at
	FROM (
		-- A parked source keeps its events and waits for a retry: GitHub did not show it or its new place, confirm its repository or confirm its deletion.
		SELECT ds.quarantined_at, ds.retry_at, ds.quarantined_at IS NULL AND ds.attempts > 0 AND ds.retry_at > now()
			AND ds.last_error_code IN ('github_not_found', 'comment_parent_unverified', 'issue_repository_unverified', 'issues_disabled', 'gone_unconfirmed', 'gone_pending', 'unverified_redirect', 'redirect_target_unavailable', 'moved_outside_installation') AS parked
		FROM contribution_dirty_sources ds JOIN repositories r ON r.github_id = ds.repository_id
			AND r.installation_id = ds.installation_id AND r.deleted_at IS NULL
		WHERE ds.installation_id = t.github_id
	) d
) dirty
CROSS JOIN LATERAL (
	SELECT count(*) FILTER (WHERE rr.phase IN ('done', 'skipped')) AS completed, count(*) AS total
	FROM repositories r LEFT JOIN contribution_run_repositories rr
		ON rr.run_id = full_run.id AND rr.repository_id = r.github_id
	WHERE full_run.id IS NOT NULL AND r.installation_id = t.github_id AND r.deleted_at IS NULL
) progress
CROSS JOIN LATERAL (
	SELECT jsonb_agg(jsonb_build_object(
		'repository', c.full_name, 'phase', c.phase, 'events_collected', c.events_collected, 'checkpoint_at', c.checkpoint_at
	) ORDER BY c.checkpoint_at DESC NULLS LAST, c.repository_id) AS active_repositories
	FROM (
		SELECT r.full_name, rr.repository_id, rr.phase, rr.events_collected, rr.checkpoint_at
		FROM contribution_run_repositories rr
		JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = t.github_id
		WHERE rr.run_id = t.active_run_id AND r.deleted_at IS NULL
			AND (t.source_repository_id IS NULL OR t.source_repository_id = rr.repository_id)
			AND rr.phase NOT IN ('done', 'skipped') AND rr.events_collected IS NOT NULL
		ORDER BY rr.checkpoint_at DESC NULLS LAST, rr.repository_id LIMIT 8
	) c
) checkpoints`
