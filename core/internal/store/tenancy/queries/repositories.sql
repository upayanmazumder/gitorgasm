-- name: ListUserRepositories :many
SELECT r.github_id, r.name, r.full_name, r.description, r.private, r.fork, r.archived, r.visibility,
	r.default_branch, r.language, r.stargazers, r.pushed_at, r.synced_at, count(*) OVER () AS total
FROM repositories r
JOIN installations i ON i.github_id = r.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(user_id)::bigint
WHERE r.installation_id = sqlc.arg(installation_id)::bigint AND r.deleted_at IS NULL
AND (sqlc.arg(search_pattern)::text = '' OR lower(r.full_name) LIKE sqlc.arg(search_pattern)::text ESCAPE '\')
AND (sqlc.arg(visibility)::text = 'all' OR (sqlc.arg(visibility)::text = 'public') = NOT r.private)
AND (sqlc.arg(kind)::text = 'all'
	OR (sqlc.arg(kind)::text = 'source' AND NOT r.fork AND NOT r.archived)
	OR (sqlc.arg(kind)::text = 'fork' AND r.fork)
	OR (sqlc.arg(kind)::text = 'archived' AND r.archived))
ORDER BY
	CASE WHEN sqlc.arg(sort)::text = 'name' AND NOT sqlc.arg(descending)::boolean THEN lower(r.name) END ASC,
	CASE WHEN sqlc.arg(sort)::text = 'name' AND sqlc.arg(descending)::boolean THEN lower(r.name) END DESC,
	CASE WHEN sqlc.arg(sort)::text = 'pushed' AND NOT sqlc.arg(descending)::boolean THEN r.pushed_at END ASC NULLS LAST,
	CASE WHEN sqlc.arg(sort)::text = 'pushed' AND sqlc.arg(descending)::boolean THEN r.pushed_at END DESC NULLS LAST,
	CASE WHEN sqlc.arg(sort)::text = 'stars' AND NOT sqlc.arg(descending)::boolean THEN r.stargazers END ASC,
	CASE WHEN sqlc.arg(sort)::text = 'stars' AND sqlc.arg(descending)::boolean THEN r.stargazers END DESC,
	r.github_id
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: ListPublicRepositories :many
SELECT r.github_id, r.name, r.full_name, r.description, r.fork, r.archived, r.language, r.stargazers, r.pushed_at,
	count(*) OVER () AS total
FROM repositories r
JOIN installations i ON i.github_id = r.installation_id AND i.deleted_at IS NULL
WHERE r.installation_id = sqlc.arg(installation_id)::bigint AND r.deleted_at IS NULL AND NOT r.private
AND (sqlc.arg(search_pattern)::text = '' OR lower(r.full_name) LIKE sqlc.arg(search_pattern)::text ESCAPE '\')
AND (sqlc.arg(kind)::text = 'all'
	OR (sqlc.arg(kind)::text = 'source' AND NOT r.fork AND NOT r.archived)
	OR (sqlc.arg(kind)::text = 'fork' AND r.fork)
	OR (sqlc.arg(kind)::text = 'archived' AND r.archived))
ORDER BY
	CASE WHEN sqlc.arg(sort)::text = 'name' AND NOT sqlc.arg(descending)::boolean THEN lower(r.name) END ASC,
	CASE WHEN sqlc.arg(sort)::text = 'name' AND sqlc.arg(descending)::boolean THEN lower(r.name) END DESC,
	CASE WHEN sqlc.arg(sort)::text = 'pushed' AND NOT sqlc.arg(descending)::boolean THEN r.pushed_at END ASC NULLS LAST,
	CASE WHEN sqlc.arg(sort)::text = 'pushed' AND sqlc.arg(descending)::boolean THEN r.pushed_at END DESC NULLS LAST,
	CASE WHEN sqlc.arg(sort)::text = 'stars' AND NOT sqlc.arg(descending)::boolean THEN r.stargazers END ASC,
	CASE WHEN sqlc.arg(sort)::text = 'stars' AND sqlc.arg(descending)::boolean THEN r.stargazers END DESC,
	r.github_id
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: ListForks :many
SELECT github_id, full_name, (parent_full_name IS NOT NULL)::boolean AS resolved FROM repositories
WHERE installation_id = sqlc.arg(installation_id)::bigint AND github_id = ANY(sqlc.arg(ids)::bigint[])
AND fork
ORDER BY github_id;

-- name: SetRepositoryParent :execrows
-- An empty parent name stores no branch. A named parent with an empty branch is one the installation cannot read;
-- the empty string, not NULL, keeps an earlier release comparing with it, which fails as it did before.
UPDATE repositories SET parent_full_name = sqlc.arg(parent_full_name)::text,
	parent_default_branch = CASE WHEN sqlc.arg(parent_full_name)::text = '' THEN NULL ELSE sqlc.arg(parent_default_branch)::text END
WHERE installation_id = sqlc.arg(installation_id)::bigint AND github_id = sqlc.arg(repository_id)::bigint
AND (parent_full_name IS DISTINCT FROM sqlc.arg(parent_full_name)::text
	OR parent_default_branch IS DISTINCT FROM CASE WHEN sqlc.arg(parent_full_name)::text = '' THEN NULL ELSE sqlc.arg(parent_default_branch)::text END);

-- name: ListUnseenRepositories :many
SELECT github_id, full_name, synced_at FROM repositories
WHERE installation_id = sqlc.arg(installation_id)::bigint AND deleted_at IS NULL AND synced_at < sqlc.arg(sync_started_at)::timestamptz
ORDER BY github_id;

-- name: TombstoneUnseenRepositories :execrows
UPDATE repositories SET deleted_at = now()
WHERE installation_id = sqlc.arg(installation_id)::bigint AND deleted_at IS NULL AND synced_at < sqlc.arg(sync_started_at)::timestamptz;

-- name: TombstoneUnseenRepositoriesWithDelta :one
WITH tombstoned AS (
	UPDATE repositories SET deleted_at = now()
	WHERE installation_id = sqlc.arg(installation_id)::bigint AND deleted_at IS NULL AND synced_at < sqlc.arg(sync_started_at)::timestamptz
		AND NOT (github_id = ANY(sqlc.arg(keep)::bigint[]))
	RETURNING private
)
SELECT count(*)::bigint AS total, COALESCE(bool_or(NOT private), false)::boolean AS public_deleted FROM tombstoned;

-- name: DeletePublicSnapshots :exec
DELETE FROM score_snapshots WHERE installation_id = sqlc.arg(installation_id)::bigint AND query_key = 'public';

-- name: BumpMetadataScoringGeneration :one
UPDATE scoring_state SET generation = generation + 1
WHERE installation_id = sqlc.arg(installation_id)::bigint AND generation > 0
RETURNING generation, input_provisional, provisional_bucket;

-- name: StartSync :exec
INSERT INTO sync_state (installation_id, last_started_at)
VALUES (sqlc.arg(installation_id)::bigint, sqlc.arg(at)::timestamptz)
ON CONFLICT (installation_id) DO UPDATE SET last_started_at = EXCLUDED.last_started_at,
	last_error = NULL, last_error_code = NULL, repositories_seen = 0;

-- name: FinishSync :exec
UPDATE sync_state
SET last_succeeded_at = CASE WHEN sqlc.arg(code)::text = '' THEN now() ELSE last_succeeded_at END,
	last_finished_at = now(), last_error = NULLIF(sqlc.arg(code)::text, ''), last_error_code = NULLIF(sqlc.arg(code)::text, ''),
	repositories_seen = sqlc.arg(seen)::int
WHERE installation_id = sqlc.arg(installation_id)::bigint;
