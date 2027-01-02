-- name: MarkDirtySource :execrows
INSERT INTO contribution_dirty_sources
(installation_id, repository_id, source_scope, event_time, is_deleted, full_history)
SELECT i.github_id, r.github_id, sqlc.arg(source_scope)::text, sqlc.arg(event_time)::timestamptz, sqlc.arg(is_deleted)::boolean, sqlc.arg(full_history)::boolean
FROM installations i JOIN repositories r ON r.installation_id = i.github_id
WHERE i.github_id = sqlc.arg(installation_id) AND r.github_id = sqlc.arg(repository_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
ON CONFLICT (installation_id, repository_id, source_scope) DO UPDATE SET revision = contribution_dirty_sources.revision + 1,
requested_at = now(), event_time = GREATEST(contribution_dirty_sources.event_time, EXCLUDED.event_time),
is_deleted = CASE WHEN EXCLUDED.event_time >= contribution_dirty_sources.event_time THEN EXCLUDED.is_deleted ELSE contribution_dirty_sources.is_deleted END,
full_history = contribution_dirty_sources.full_history OR EXCLUDED.full_history;

-- name: GetDirtyRepository :one
SELECT r.github_id, r.name, r.full_name, r.description, r.private, r.fork, r.archived,
r.visibility, r.default_branch, r.language, r.stargazers, r.pushed_at, r.synced_at
FROM repositories r JOIN installations i ON i.github_id = r.installation_id
WHERE r.installation_id = sqlc.arg(installation_id) AND r.github_id = sqlc.arg(repository_id)::bigint AND r.deleted_at IS NULL AND i.deleted_at IS NULL AND i.suspended_at IS NULL;

-- name: DeleteStaleDirtyRuns :exec
DELETE FROM contribution_runs cr WHERE cr.installation_id = sqlc.arg(installation_id) AND cr.source_scope IS NOT NULL
AND cr.completed_at IS NULL AND (cr.input_version <> sqlc.arg(input_version)::smallint OR cr.started_at < sqlc.arg(resume_cutoff)::timestamptz
OR EXISTS (SELECT 1 FROM repositories r WHERE r.github_id = cr.source_repository_id AND r.installation_id = sqlc.arg(installation_id) AND r.deleted_at IS NOT NULL));

-- name: DeleteDirtySourcesOfDeletedRepositories :exec
DELETE FROM contribution_dirty_sources d USING repositories r
WHERE d.installation_id = sqlc.arg(installation_id) AND r.installation_id = sqlc.arg(installation_id) AND d.repository_id = r.github_id AND r.deleted_at IS NOT NULL;

-- name: ClaimOpenDirtyRun :one
SELECT cr.id, cr.source_repository_id, cr.source_scope, cr.dirty_revision, cr.source_deleted, cr.full_history, cr.window_end
FROM contribution_runs cr JOIN installations i ON i.github_id = cr.installation_id
WHERE cr.installation_id = sqlc.arg(installation_id) AND cr.source_scope IS NOT NULL AND cr.completed_at IS NULL
AND i.deleted_at IS NULL AND i.suspended_at IS NULL ORDER BY cr.id LIMIT 1 FOR UPDATE OF cr;

-- name: ClaimNextDirtySource :one
SELECT d.repository_id, d.source_scope, d.revision, d.is_deleted, d.full_history
FROM contribution_dirty_sources d JOIN installations i ON i.github_id = d.installation_id
JOIN repositories r ON r.github_id = d.repository_id AND r.installation_id = d.installation_id
WHERE d.installation_id = sqlc.arg(installation_id) AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
ORDER BY d.requested_at, d.repository_id, d.source_scope LIMIT 1 FOR UPDATE OF d;

-- name: InsertDirtyRun :one
INSERT INTO contribution_runs
(installation_id, window_end, input_version, full_history, source_repository_id, source_scope, dirty_revision, source_deleted)
VALUES (sqlc.arg(installation_id), sqlc.arg(window_end)::timestamptz, sqlc.arg(input_version)::smallint, sqlc.arg(full_history),
sqlc.arg(source_repository_id)::bigint, sqlc.arg(source_scope)::text, sqlc.arg(dirty_revision)::bigint, sqlc.arg(source_deleted)) RETURNING id;

-- name: LockDirtyRunForPublish :one
SELECT cr.window_end, rr.commits_since, cr.full_history FROM contribution_runs cr
JOIN contribution_run_repositories rr ON rr.run_id = cr.id AND rr.repository_id = cr.source_repository_id
JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
JOIN installations i ON i.github_id = cr.installation_id
WHERE cr.id = sqlc.arg(run_id) AND cr.installation_id = sqlc.arg(installation_id) AND cr.source_repository_id = sqlc.arg(repository_id)::bigint AND cr.source_scope = sqlc.arg(source_scope)::text
AND cr.dirty_revision = sqlc.arg(revision)::bigint AND cr.completed_at IS NULL AND cr.input_version = sqlc.arg(input_version)::smallint AND rr.phase = 'done'
AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL FOR UPDATE OF cr;

-- name: DeleteSourceEvents :many
-- Deletes covered events the run did not stage and returns their rollup buckets; InsertStagedEvents updates the rest in place.
DELETE FROM contribution_events WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id)::bigint
AND ((source_scope = sqlc.arg(source_scope)::text AND sqlc.arg(source_scope)::text <> 'commits') OR (sqlc.arg(source_scope)::text = 'commits' AND kind = 'commit'
AND (sqlc.arg(full_history)::boolean OR (occurred_at >= sqlc.arg(since)::timestamptz AND occurred_at < sqlc.arg(until)::timestamptz))))
-- The staged row is kept for InsertStagedEvents, whose staged CTE filters must pass it.
AND NOT EXISTS (SELECT 1 FROM staged_contributions s WHERE s.run_id = sqlc.arg(run_id)
	AND s.repository_id = contribution_events.repository_id AND s.event_id = contribution_events.event_id)
RETURNING repository_id, user_id, (occurred_at AT TIME ZONE 'UTC')::date AS day, kind, is_bot;

-- name: AdvanceScoringGeneration :one
INSERT INTO scoring_state (installation_id, generation, data_as_of) VALUES (sqlc.arg(installation_id), 1, sqlc.arg(data_as_of)::timestamptz)
ON CONFLICT (installation_id) DO UPDATE SET generation = scoring_state.generation + 1,
data_as_of = GREATEST(scoring_state.data_as_of, EXCLUDED.data_as_of) RETURNING generation;

-- name: AcknowledgeDirtySource :exec
DELETE FROM contribution_dirty_sources WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id)::bigint
AND source_scope = sqlc.arg(source_scope)::text AND revision = sqlc.arg(revision)::bigint;

-- name: DeleteUnpublishedDirtyRun :exec
DELETE FROM contribution_runs WHERE id = sqlc.arg(run_id) AND installation_id = sqlc.arg(installation_id)
AND source_repository_id = sqlc.arg(repository_id)::bigint AND source_scope = sqlc.arg(source_scope)::text AND dirty_revision = sqlc.arg(revision)::bigint AND completed_at IS NULL;

-- name: LockDirtySourceRevision :one
SELECT event_time, requested_at FROM contribution_dirty_sources
WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id)::bigint
AND source_scope = sqlc.arg(source_scope)::text AND revision = sqlc.arg(revision)::bigint FOR UPDATE;

-- name: EnsureDirtySourceCovers :exec
INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, requested_at, event_time)
SELECT i.github_id, r.github_id, sqlc.arg(source_scope)::text, sqlc.arg(requested_at)::timestamptz, sqlc.arg(event_time)::timestamptz
FROM installations i JOIN repositories r ON r.installation_id = i.github_id
WHERE i.github_id = sqlc.arg(installation_id) AND r.github_id = sqlc.arg(repository_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
ON CONFLICT (installation_id, repository_id, source_scope) DO UPDATE SET revision = contribution_dirty_sources.revision + 1,
event_time = EXCLUDED.event_time
WHERE contribution_dirty_sources.event_time < EXCLUDED.event_time;

-- name: DirtySourceCovers :one
SELECT EXISTS (SELECT 1 FROM contribution_dirty_sources WHERE installation_id = sqlc.arg(installation_id)
AND repository_id = sqlc.arg(repository_id)::bigint AND source_scope = sqlc.arg(source_scope)::text
AND event_time >= sqlc.arg(event_time)::timestamptz)::boolean;
