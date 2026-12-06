-- name: SettleSyncRequest :exec
UPDATE sync_state SET requested_at = NULL WHERE installation_id = sqlc.arg(installation_id)::bigint;

-- name: RequestSync :exec
INSERT INTO sync_state (installation_id, requested_at) VALUES (sqlc.arg(installation_id)::bigint, now())
ON CONFLICT (installation_id) DO UPDATE SET requested_at = EXCLUDED.requested_at;
