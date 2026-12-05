-- name: LookupCredential :one
SELECT u.id, u.github_id, u.login, s.key_version, s.github_token_sealed, s.github_token_expires_at,
       s.github_refresh_sealed, s.github_refresh_expires_at, s.token_refreshed_at, s.expires_at
  FROM sessions s JOIN users u ON u.id = s.user_id
 WHERE s.id_hash = sqlc.arg(id_hash) AND s.user_id = sqlc.arg(user_id) AND s.expires_at > sqlc.arg(now)::timestamptz;

-- name: LockCredential :one
SELECT u.id, u.github_id, u.login, s.key_version, s.github_token_sealed, s.github_token_expires_at,
       s.github_refresh_sealed, s.github_refresh_expires_at, s.token_refreshed_at, s.expires_at
  FROM sessions s JOIN users u ON u.id = s.user_id
 WHERE s.id_hash = sqlc.arg(id_hash) AND s.user_id = sqlc.arg(user_id) AND s.expires_at > sqlc.arg(now)::timestamptz
   FOR UPDATE OF s;

-- name: ReplaceSessionTokens :execrows
UPDATE sessions
   SET key_version = sqlc.arg(key_version), github_token_sealed = sqlc.arg(github_token_sealed),
       github_token_expires_at = sqlc.narg(github_token_expires_at),
       github_refresh_sealed = sqlc.narg(github_refresh_sealed),
       github_refresh_expires_at = sqlc.narg(github_refresh_expires_at),
       token_refreshed_at = sqlc.narg(token_refreshed_at)
 WHERE id_hash = sqlc.arg(id_hash) AND user_id = sqlc.arg(user_id);

-- name: InvalidateSessionTokens :exec
UPDATE sessions SET github_token_expires_at = sqlc.arg(now)::timestamptz, github_refresh_sealed = NULL,
       github_refresh_expires_at = NULL
 WHERE id_hash = sqlc.arg(id_hash) AND user_id = sqlc.arg(user_id);
