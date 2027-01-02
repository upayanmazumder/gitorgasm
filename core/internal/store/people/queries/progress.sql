-- name: GetInstallationIdentity :one
SELECT i.github_id, a.login, a.type
FROM installations i JOIN accounts a ON a.github_id = i.account_id
WHERE i.github_id = sqlc.arg(installation_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL;

-- name: StartRun :one
WITH active AS MATERIALIZED (
	SELECT github_id FROM installations
	WHERE github_id = sqlc.arg(installation_id)::bigint AND deleted_at IS NULL AND suspended_at IS NULL FOR UPDATE
), pruned AS (
	DELETE FROM people_sync_runs r
	USING active a
	WHERE r.installation_id = a.github_id
		AND (r.started_at < sqlc.arg(resume_cutoff)::timestamptz OR r.id <= sqlc.arg(after_run)::bigint)
), existing AS MATERIALIZED (
	SELECT r.id, r.installation_id, r.cursor, r.started_at FROM people_sync_runs r
	JOIN active a ON a.github_id = r.installation_id
	WHERE r.started_at >= sqlc.arg(resume_cutoff)::timestamptz AND r.id > sqlc.arg(after_run)::bigint
	ORDER BY r.id DESC LIMIT 1
), created AS (
	INSERT INTO people_sync_runs (installation_id, cursor, started_at)
	SELECT github_id, '{"resource":"teams","page_number":1}'::jsonb, sqlc.arg(at)::timestamptz FROM active
	WHERE NOT EXISTS (SELECT 1 FROM existing)
	RETURNING id, installation_id, cursor, started_at
), started AS (
	INSERT INTO people_sync_state (installation_id, last_started_at, last_error_code)
	SELECT github_id, sqlc.arg(at)::timestamptz, NULL FROM active
	ON CONFLICT (installation_id) DO UPDATE
	SET last_started_at = EXCLUDED.last_started_at, last_error_code = NULL
)
SELECT * FROM existing UNION ALL SELECT * FROM created;

-- name: LockRunCursor :one
SELECT cursor FROM people_sync_runs WHERE id = sqlc.arg(run_id)::bigint FOR UPDATE;

-- name: StagedPageExists :one
SELECT EXISTS (SELECT 1 FROM people_sync_pages
	WHERE run_id = sqlc.arg(run_id)::bigint AND resource = sqlc.arg(resource)::text
	AND parent_id = sqlc.arg(parent_id)::bigint AND page_number = sqlc.arg(page_number)::int);

-- name: InsertStagedPage :exec
INSERT INTO people_sync_pages (run_id, resource, parent_id, page_number, rows)
VALUES (sqlc.arg(run_id)::bigint, sqlc.arg(resource)::text, sqlc.arg(parent_id)::bigint,
	sqlc.arg(page_number)::int, sqlc.arg(payload)::jsonb);

-- name: AdvanceRunCursor :exec
UPDATE people_sync_runs SET cursor = sqlc.arg(cursor)::jsonb WHERE id = sqlc.arg(run_id)::bigint;

-- name: ListRunTeams :many
SELECT DISTINCT ON (t.id) t.id, t.slug, t.name, t.description, t.privacy
FROM people_sync_pages p CROSS JOIN LATERAL (
	SELECT (e.v->>'id')::bigint AS id, (e.v->>'slug')::text AS slug, (e.v->>'name')::text AS name,
		(e.v->'description')::jsonb AS description, (e.v->>'privacy')::text AS privacy
	FROM jsonb_array_elements(p.rows) AS e(v)) t
WHERE p.run_id = sqlc.arg(run_id)::bigint AND p.resource = 'teams' ORDER BY t.id, p.page_number DESC;

-- name: RecordFailure :exec
INSERT INTO people_sync_state (installation_id, last_finished_at, last_error_code)
VALUES (sqlc.arg(installation_id)::bigint, sqlc.arg(at)::timestamptz, sqlc.arg(code)::text)
ON CONFLICT (installation_id) DO UPDATE
SET last_finished_at = EXCLUDED.last_finished_at, last_error_code = EXCLUDED.last_error_code;

-- name: DiscardRun :exec
DELETE FROM people_sync_runs
WHERE id = sqlc.arg(run_id)::bigint AND installation_id = sqlc.arg(installation_id)::bigint;

-- name: LatestRunID :one
SELECT COALESCE(max(id), 0)::bigint FROM people_sync_runs WHERE installation_id = sqlc.arg(installation_id)::bigint;
