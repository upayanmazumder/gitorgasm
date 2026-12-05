-- name: LockOpenFullRun :one
SELECT true::boolean AS valid FROM contribution_runs cr
JOIN installations i ON i.github_id = cr.installation_id
WHERE cr.id = sqlc.arg(run_id) AND cr.installation_id = sqlc.arg(installation_id) AND cr.input_version = sqlc.arg(input_version)::smallint
AND cr.source_scope IS NULL AND cr.completed_at IS NULL
AND cr.started_at >= statement_timestamp() - (sqlc.arg(resume_secs)::double precision * interval '1 second')
AND i.deleted_at IS NULL AND i.suspended_at IS NULL FOR SHARE OF i;

-- name: SkipDeletedRepositories :exec
WITH gone AS (
	UPDATE contribution_run_repositories rr SET phase = 'skipped', next_url = '', item_id = '',
		nested_step = '', nested_url = '', nested_state = '{}', completed_scopes = '{}', completed_kinds = '{}',
		dispatch_not_before = NULL, dispatch_failed_at = NULL
	FROM repositories r WHERE rr.run_id = sqlc.arg(run_id) AND r.github_id = rr.repository_id
		AND r.installation_id = sqlc.arg(installation_id) AND r.deleted_at IS NOT NULL AND rr.phase NOT IN ('done', 'skipped')
	RETURNING rr.repository_id
) DELETE FROM staged_contributions s USING gone WHERE s.run_id = sqlc.arg(run_id) AND s.repository_id = gone.repository_id;

-- name: AssignRepositoryDispatch :execrows
UPDATE contribution_run_repositories rr
SET river_job_id = sqlc.arg(job_id)::bigint, dispatch_coordinator_id = sqlc.arg(coordinator_id)::bigint, dispatch_not_before = NULL, dispatch_failed_at = NULL,
	collection_started_at = COALESCE(rr.collection_started_at, rr.checkpoint_at, statement_timestamp())
FROM contribution_runs cr, repositories r
WHERE rr.run_id = sqlc.arg(run_id) AND rr.repository_id = sqlc.arg(repository_id) AND cr.id = rr.run_id AND cr.installation_id = sqlc.arg(installation_id)
AND rr.phase NOT IN ('done', 'skipped') AND r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
AND cr.source_scope IS NULL AND cr.completed_at IS NULL
AND r.deleted_at IS NULL;
