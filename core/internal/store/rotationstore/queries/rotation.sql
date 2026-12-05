-- name: CountSessionsNotOnKey :one
SELECT count(*) FROM sessions WHERE key_version <> sqlc.arg(active_version);

-- name: LockSessionsForRotation :many
SELECT id_hash, user_id, key_version, github_token_sealed, github_refresh_sealed
  FROM sessions WHERE key_version <> sqlc.arg(active_version)
 ORDER BY id_hash LIMIT sqlc.arg(batch_size)::bigint FOR UPDATE SKIP LOCKED;

-- name: ResealSession :exec
UPDATE sessions SET key_version = sqlc.arg(key_version), github_token_sealed = sqlc.arg(github_token_sealed),
       github_refresh_sealed = sqlc.narg(github_refresh_sealed)
 WHERE id_hash = sqlc.arg(id_hash);
