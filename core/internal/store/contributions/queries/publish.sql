-- name: HasUnfinishedRepositories :one
SELECT EXISTS(SELECT 1 FROM contribution_run_repositories
WHERE run_id = sqlc.arg(run_id) AND phase NOT IN ('done', 'skipped'))::boolean;

-- name: IsRunCoverageComplete :one
SELECT (NOT EXISTS (
	SELECT 1 FROM repositories r LEFT JOIN contribution_run_repositories rr ON rr.repository_id = r.github_id AND rr.run_id = sqlc.arg(run_id)
	WHERE r.installation_id = sqlc.arg(installation_id) AND r.deleted_at IS NULL AND (rr.phase IS NULL OR rr.phase <> 'done'))
AND NOT EXISTS (SELECT 1 FROM contribution_run_repositories WHERE run_id = sqlc.arg(run_id) AND phase = 'skipped'))::boolean;

-- name: UpsertFinalScoringState :one
INSERT INTO scoring_state (installation_id, generation, last_ingested_at, data_as_of, input_version, last_failed_at, last_error)
VALUES (sqlc.arg(installation_id), 1, CASE WHEN sqlc.arg(complete)::boolean THEN sqlc.arg(data_as_of)::timestamptz END, sqlc.arg(data_as_of)::timestamptz,
CASE WHEN sqlc.arg(complete)::boolean THEN sqlc.arg(input_version)::smallint ELSE 0 END,
CASE WHEN sqlc.arg(complete)::boolean THEN NULL ELSE now() END, CASE WHEN sqlc.arg(complete)::boolean THEN NULL ELSE 'incomplete_repository_coverage' END)
ON CONFLICT (installation_id) DO UPDATE SET generation = scoring_state.generation + 1,
last_ingested_at = CASE WHEN sqlc.arg(complete)::boolean THEN GREATEST(scoring_state.last_ingested_at, EXCLUDED.last_ingested_at) ELSE scoring_state.last_ingested_at END,
data_as_of = GREATEST(scoring_state.data_as_of, EXCLUDED.data_as_of),
input_version = CASE WHEN sqlc.arg(complete)::boolean THEN EXCLUDED.input_version ELSE scoring_state.input_version END,
input_provisional = false, last_failed_at = CASE WHEN sqlc.arg(complete)::boolean THEN NULL ELSE now() END,
last_error = CASE WHEN sqlc.arg(complete)::boolean THEN NULL ELSE 'incomplete_repository_coverage' END
RETURNING generation;

-- name: FinalizeRun :exec
UPDATE contribution_runs SET completed_at = now(), repository_publication_finalized = true
WHERE id = sqlc.arg(run_id) AND installation_id = sqlc.arg(installation_id);

-- name: InsertStagedEvents :exec
INSERT INTO contribution_events
(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
SELECT sqlc.arg(installation_id), s.repository_id, s.event_id, s.user_id, s.user_login, s.kind, s.occurred_at, s.is_bot, s.metadata, s.source_scope
FROM staged_contributions s JOIN contribution_run_repositories rr
ON rr.run_id = s.run_id AND rr.repository_id = s.repository_id AND rr.phase = 'done'
JOIN contribution_runs cr ON cr.id = s.run_id AND cr.installation_id = sqlc.arg(installation_id)
JOIN repositories r ON r.github_id = s.repository_id AND r.installation_id = sqlc.arg(installation_id)
WHERE s.run_id = sqlc.arg(run_id) AND (sqlc.narg(repository_ids)::bigint[] IS NULL OR s.repository_id = ANY(sqlc.narg(repository_ids)::bigint[]))
ON CONFLICT (installation_id, repository_id, event_id) DO UPDATE SET user_id = EXCLUDED.user_id,
user_login = EXCLUDED.user_login, kind = EXCLUDED.kind, occurred_at = EXCLUDED.occurred_at,
is_bot = EXCLUDED.is_bot, metadata = EXCLUDED.metadata, source_scope = EXCLUDED.source_scope;

-- name: CompleteRun :exec
UPDATE contribution_runs SET completed_at = now() WHERE id = sqlc.arg(run_id) AND installation_id = sqlc.arg(installation_id);

-- name: DeleteStagedRun :exec
DELETE FROM staged_contributions WHERE run_id = sqlc.arg(run_id);

-- name: RecordIngestionFailure :exec
INSERT INTO scoring_state (installation_id, last_failed_at, last_error)
VALUES (sqlc.arg(installation_id), now(), left(sqlc.arg(code)::text, sqlc.arg(max_length)::integer))
ON CONFLICT (installation_id) DO UPDATE SET last_failed_at = EXCLUDED.last_failed_at, last_error = EXCLUDED.last_error;

-- name: LastIngestion :one
SELECT last_ingested_at FROM scoring_state WHERE installation_id = sqlc.arg(installation_id);
