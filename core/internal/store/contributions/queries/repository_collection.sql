-- name: LoadRepositoryCollection :one
SELECT r.name, r.full_name, cr.window_end, rr.commits_since, rr.activity_since,
rr.phase, rr.next_url, rr.item_id, rr.nested_step, rr.nested_url, rr.nested_state,
GREATEST(sqlc.arg(history_start)::timestamptz, CASE WHEN r.fork THEN r.github_created_at END)::timestamptz AS history_floor,
(r.fork AND COALESCE(r.parent_full_name, '') <> '' AND r.parent_default_branch IS NOT NULL AND r.default_branch IS NOT NULL)::boolean AS fork_compare,
COALESCE(r.parent_full_name, '')::text AS parent_full_name, COALESCE(r.parent_default_branch, '')::text AS parent_default_branch,
COALESCE(r.default_branch, '')::text AS default_branch,
split_part(r.full_name, '/', 1)::text AS owner_key
FROM contribution_run_repositories rr
JOIN contribution_runs cr ON cr.id = rr.run_id
JOIN installations i ON i.github_id = cr.installation_id
JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
WHERE rr.run_id = sqlc.arg(run_id) AND rr.repository_id = sqlc.arg(repository_id) AND rr.river_job_id = sqlc.arg(job_id)::bigint AND cr.installation_id = sqlc.arg(installation_id)
AND cr.input_version = sqlc.arg(input_version)::smallint AND cr.source_scope IS NULL AND cr.completed_at IS NULL
AND cr.started_at >= statement_timestamp() - (sqlc.arg(resume_secs)::double precision * interval '1 second')
AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
AND rr.dispatch_failed_at IS NULL AND (rr.dispatch_not_before IS NULL OR rr.dispatch_not_before <= statement_timestamp())
FOR SHARE OF i, r;

-- name: LockRepositoryCollection :one
SELECT true::boolean AS valid
FROM contribution_run_repositories rr
JOIN contribution_runs cr ON cr.id = rr.run_id
JOIN installations i ON i.github_id = cr.installation_id
JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
WHERE rr.run_id = sqlc.arg(run_id) AND rr.repository_id = sqlc.arg(repository_id) AND rr.river_job_id = sqlc.arg(job_id)::bigint AND cr.installation_id = sqlc.arg(installation_id)
AND cr.input_version = sqlc.arg(input_version)::smallint AND cr.source_scope IS NULL AND cr.completed_at IS NULL
AND cr.started_at >= statement_timestamp() - (sqlc.arg(resume_secs)::double precision * interval '1 second')
AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
AND rr.dispatch_failed_at IS NULL AND (rr.dispatch_not_before IS NULL OR rr.dispatch_not_before <= statement_timestamp())
FOR SHARE OF i, r;

-- name: DeferRepositoryCollection :exec
UPDATE contribution_run_repositories rr
SET dispatch_not_before = statement_timestamp() + (sqlc.arg(delay_secs)::double precision * interval '1 second'),
	dispatch_failed_at = CASE WHEN sqlc.arg(failure_code)::text <> '' THEN statement_timestamp() END
FROM contribution_runs cr WHERE rr.run_id = sqlc.arg(run_id) AND rr.repository_id = sqlc.arg(repository_id) AND rr.river_job_id = sqlc.arg(job_id)::bigint
AND cr.id = rr.run_id AND cr.installation_id = sqlc.arg(installation_id);

-- name: MarkRepositoryStatusFailure :one
-- Starts the repository's failure clock unless it is already running, and returns seconds since it started.
-- Cursor progress and a skip clear the clock in stamp_repository_checkpoint.
UPDATE contribution_run_repositories rr SET failure_started_at = COALESCE(rr.failure_started_at, statement_timestamp())
FROM contribution_runs cr
WHERE rr.run_id = sqlc.arg(run_id) AND rr.repository_id = sqlc.arg(repository_id) AND rr.river_job_id = sqlc.arg(job_id)::bigint
AND cr.id = rr.run_id AND cr.installation_id = sqlc.arg(installation_id)
RETURNING EXTRACT(EPOCH FROM statement_timestamp() - rr.failure_started_at)::double precision AS failing_secs;

-- name: RunProgressedSince :one
-- Reports whether any repository of the run moved its checkpoint after the given time.
SELECT EXISTS (SELECT 1 FROM contribution_run_repositories
	WHERE run_id = sqlc.arg(run_id) AND checkpoint_at > sqlc.arg(since)::timestamptz)::boolean AS progressed;
