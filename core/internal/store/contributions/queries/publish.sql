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

-- name: InsertStagedEvents :many
-- Writes only new or changed staged events and returns the rollup bucket of each written event before and after the change.
WITH staged AS (
	-- The deletes keep each event staged in the run, so every such row must pass these filters; both delete only in done repositories listed here.
	SELECT s.repository_id, s.event_id, s.user_id, s.user_login, s.kind, s.occurred_at, s.is_bot, s.metadata, s.source_scope
	FROM staged_contributions s JOIN contribution_run_repositories rr
	ON rr.run_id = s.run_id AND rr.repository_id = s.repository_id AND rr.phase = 'done'
	JOIN contribution_runs cr ON cr.id = s.run_id AND cr.installation_id = sqlc.arg(installation_id)
	JOIN repositories r ON r.github_id = s.repository_id AND r.installation_id = sqlc.arg(installation_id)
	WHERE s.run_id = sqlc.arg(run_id) AND (sqlc.narg(repository_ids)::bigint[] IS NULL OR s.repository_id = ANY(sqlc.narg(repository_ids)::bigint[]))
	AND NOT EXISTS (SELECT 1 FROM contribution_events e
		WHERE e.installation_id = sqlc.arg(installation_id) AND e.repository_id = s.repository_id AND e.event_id = s.event_id
		AND (e.user_id, e.user_login, e.kind, e.occurred_at, e.is_bot, e.metadata, e.source_scope)
			IS NOT DISTINCT FROM (s.user_id, s.user_login, s.kind, s.occurred_at, s.is_bot, s.metadata, s.source_scope))
), previous AS (
	-- Every part of this statement reads the events as they were before the upsert below.
	SELECT e.repository_id, e.user_id, (e.occurred_at AT TIME ZONE 'UTC')::date AS day, e.kind, e.is_bot
	FROM contribution_events e JOIN staged s
	ON e.installation_id = sqlc.arg(installation_id) AND e.repository_id = s.repository_id AND e.event_id = s.event_id
), written AS (
	INSERT INTO contribution_events
	(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
	SELECT sqlc.arg(installation_id), s.repository_id, s.event_id, s.user_id, s.user_login, s.kind, s.occurred_at, s.is_bot, s.metadata, s.source_scope
	FROM staged s
	ON CONFLICT (installation_id, repository_id, event_id) DO UPDATE SET user_id = EXCLUDED.user_id,
	user_login = EXCLUDED.user_login, kind = EXCLUDED.kind, occurred_at = EXCLUDED.occurred_at,
	is_bot = EXCLUDED.is_bot, metadata = EXCLUDED.metadata, source_scope = EXCLUDED.source_scope
	WHERE (contribution_events.user_id, contribution_events.user_login, contribution_events.kind, contribution_events.occurred_at,
		contribution_events.is_bot, contribution_events.metadata, contribution_events.source_scope)
		IS DISTINCT FROM (EXCLUDED.user_id, EXCLUDED.user_login, EXCLUDED.kind, EXCLUDED.occurred_at,
		EXCLUDED.is_bot, EXCLUDED.metadata, EXCLUDED.source_scope)
	RETURNING repository_id, user_id, (occurred_at AT TIME ZONE 'UTC')::date AS day, kind, is_bot
)
SELECT p.repository_id, p.user_id, p.day, p.kind, p.is_bot FROM previous p
UNION
SELECT w.repository_id, w.user_id, w.day, w.kind, w.is_bot FROM written w;

-- name: CompleteRun :exec
UPDATE contribution_runs SET completed_at = now() WHERE id = sqlc.arg(run_id) AND installation_id = sqlc.arg(installation_id);

-- name: DeleteStagedRun :exec
DELETE FROM staged_contributions WHERE run_id = sqlc.arg(run_id);

-- name: RecordIngestionFailure :exec
INSERT INTO scoring_state (installation_id, last_failed_at, last_error)
VALUES (sqlc.arg(installation_id), now(), left(sqlc.arg(code)::text, sqlc.arg(max_length)::integer))
ON CONFLICT (installation_id) DO UPDATE SET last_failed_at = EXCLUDED.last_failed_at, last_error = EXCLUDED.last_error;

-- name: RecordIncrementalFailure :exec
-- A full pass failure stays, with its time, until a full pass completes; a drain replaces only its own.
INSERT INTO scoring_state (installation_id, last_failed_at, last_error)
VALUES (sqlc.arg(installation_id), now(), left(sqlc.arg(code)::text, sqlc.arg(max_length)::integer))
ON CONFLICT (installation_id) DO UPDATE SET last_failed_at = EXCLUDED.last_failed_at, last_error = EXCLUDED.last_error
WHERE scoring_state.last_error IS NULL OR starts_with(scoring_state.last_error, sqlc.arg(prefix)::text);

-- name: ClearIncrementalFailure :exec
-- Only a failure that an incremental drain recorded; a full pass clears its own when it completes.
UPDATE scoring_state SET last_failed_at = NULL, last_error = NULL
WHERE installation_id = sqlc.arg(installation_id) AND starts_with(last_error, sqlc.arg(prefix)::text);
