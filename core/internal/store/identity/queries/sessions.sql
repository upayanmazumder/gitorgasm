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

-- name: DeleteUserSession :exec
DELETE FROM sessions WHERE id_hash = sqlc.arg(id_hash) AND user_id = sqlc.arg(user_id);

-- name: LockUser :exec
-- Every writer of a user's sessions and grants takes this row lock first; it still admits foreign key checks.
SELECT id FROM users WHERE id = sqlc.arg(id) FOR NO KEY UPDATE;

-- name: LockRevocationByGitHubID :one
-- Sign-in and grant refresh take the revocation row of the GitHub user before the user row, as
-- revocation does. The row exists before the user row, so a revocation that commits during a
-- first sign-in is seen.
INSERT INTO github_user_revocations (github_id) VALUES (sqlc.arg(github_id))
ON CONFLICT (github_id) DO UPDATE SET github_id = EXCLUDED.github_id
RETURNING revoked_at;

-- name: LockRevocationByUser :one
INSERT INTO github_user_revocations (github_id)
SELECT github_id FROM users WHERE id = sqlc.arg(user_id)
ON CONFLICT (github_id) DO UPDATE SET github_id = EXCLUDED.github_id
RETURNING revoked_at;

-- name: LockSessionGrants :one
-- Publication requires the exact live session of this user.
SELECT grants_generation FROM sessions
 WHERE id_hash = sqlc.arg(id_hash) AND user_id = sqlc.arg(user_id) AND expires_at > now()
   FOR UPDATE;

-- name: ReplaceSessionInstallations :exec
WITH removed AS (
  DELETE FROM session_installations
   WHERE session_id_hash = sqlc.arg(id_hash)
     AND NOT (installation_id = ANY(coalesce(sqlc.arg(installation_ids)::bigint[], '{}'::bigint[])))
)
-- A removed installation gets no new grant, as in the user-wide set.
INSERT INTO session_installations (session_id_hash, user_id, installation_id)
SELECT sqlc.arg(id_hash), sqlc.arg(user_id)::bigint, ids.id
FROM unnest(coalesce(sqlc.arg(installation_ids)::bigint[], '{}'::bigint[])) AS ids(id)
WHERE NOT EXISTS (SELECT FROM installations i WHERE i.github_id = ids.id AND i.deleted_at IS NOT NULL)
ON CONFLICT (session_id_hash, installation_id) DO UPDATE SET verified_at = now();

-- name: MarkGrantsVerified :execrows
UPDATE sessions SET grants_verified_at = now(), session_grants_verified_at = now(),
       grants_read_at = sqlc.arg(read_at)::timestamptz, grants_generation = grants_generation + 1
 WHERE id_hash = sqlc.arg(id_hash) AND user_id = sqlc.arg(user_id) AND expires_at > now();

-- name: DatabaseNow :one
SELECT clock_timestamp()::timestamptz AS now;

-- name: SessionAwaitsOwnGrants :one
-- A live session that has not published grants of its own yet, as a session of the previous
-- release: it verifies them on its next request.
SELECT EXISTS (SELECT FROM sessions
	WHERE id_hash = sqlc.arg(id_hash) AND user_id = sqlc.arg(user_id) AND expires_at > now()
		AND session_grants_verified_at IS NULL);
