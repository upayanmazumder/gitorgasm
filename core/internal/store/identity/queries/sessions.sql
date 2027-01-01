-- name: UpsertUser :one
INSERT INTO users (github_id, login, name, avatar_url)
VALUES (sqlc.arg(github_id), sqlc.arg(login), sqlc.narg(name), sqlc.narg(avatar_url))
ON CONFLICT (github_id) DO UPDATE
   SET login = EXCLUDED.login, name = EXCLUDED.name, avatar_url = EXCLUDED.avatar_url, updated_at = now()
RETURNING id;

-- name: CreateSession :exec
INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, github_refresh_sealed,
                      github_token_expires_at, expires_at, github_refresh_expires_at, token_refreshed_at)
VALUES (sqlc.arg(id_hash), sqlc.arg(user_id), sqlc.arg(key_version), sqlc.arg(github_token_sealed), sqlc.narg(github_refresh_sealed),
        sqlc.narg(github_token_expires_at), sqlc.arg(expires_at), sqlc.narg(github_refresh_expires_at), sqlc.narg(token_refreshed_at));

-- name: LookupSession :one
WITH s AS (
  UPDATE sessions SET last_seen_at = now()
   WHERE id_hash = sqlc.arg(id_hash) AND expires_at > now() AND last_seen_at < now() - interval '1 minute'
  RETURNING user_id
)
-- A session that never published its own grants, or whose grants were expired by either
-- release, is stale and re-verifies before it reads anything private.
SELECT u.id, u.github_id, u.login, u.name, u.avatar_url, ss.grants_generation,
       (ss.session_grants_verified_at IS NULL
        OR ss.session_grants_verified_at <= now() - make_interval(secs => sqlc.arg(max_grant_age_secs)::float8)
        OR ss.grants_verified_at <= now() - make_interval(secs => sqlc.arg(max_grant_age_secs)::float8))::boolean AS grants_stale
  FROM sessions ss JOIN users u ON u.id = ss.user_id
 WHERE ss.id_hash = sqlc.arg(id_hash) AND ss.expires_at > now();

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id_hash = sqlc.arg(id_hash);

-- name: LockSessionGrants :one
-- Publication requires the exact live session. Revocation and sign-out lock this row first too.
SELECT grants_generation FROM sessions
 WHERE id_hash = sqlc.arg(id_hash) AND user_id = sqlc.arg(user_id) AND expires_at > now()
   FOR UPDATE;

-- name: ReplaceSessionInstallations :exec
WITH removed AS (
  DELETE FROM session_installations
   WHERE session_id_hash = sqlc.arg(id_hash)
     AND NOT (installation_id = ANY(coalesce(sqlc.arg(installation_ids)::bigint[], '{}'::bigint[])))
)
INSERT INTO session_installations (session_id_hash, user_id, installation_id)
SELECT sqlc.arg(id_hash), sqlc.arg(user_id)::bigint, unnest(coalesce(sqlc.arg(installation_ids)::bigint[], '{}'::bigint[]))
ON CONFLICT (session_id_hash, installation_id) DO UPDATE SET verified_at = now();

-- name: MarkGrantsVerified :exec
UPDATE sessions SET grants_verified_at = now(), session_grants_verified_at = now(),
       grants_generation = grants_generation + 1
 WHERE id_hash = sqlc.arg(id_hash) AND user_id = sqlc.arg(user_id);
