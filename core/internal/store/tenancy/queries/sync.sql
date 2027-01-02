-- name: SettleSyncRequest :exec
UPDATE sync_state SET requested_at = NULL WHERE installation_id = sqlc.arg(installation_id)::bigint;

-- name: RequestSync :exec
INSERT INTO sync_state (installation_id, requested_at) VALUES (sqlc.arg(installation_id)::bigint, now())
ON CONFLICT (installation_id) DO UPDATE SET requested_at = EXCLUDED.requested_at;

-- name: RequestSessionSync :execrows
-- The API's RequestSync, only for an installation that the bound session itself was granted.
INSERT INTO sync_state (installation_id, requested_at)
SELECT ui.installation_id, now() FROM session_installations ui
JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
WHERE ui.installation_id = sqlc.arg(installation_id)::bigint AND ui.user_id = sqlc.arg(user_id)::bigint AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')
ON CONFLICT (installation_id) DO UPDATE SET requested_at = EXCLUDED.requested_at;
