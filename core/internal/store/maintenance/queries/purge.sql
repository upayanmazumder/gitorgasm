-- name: PurgeExpiredSessions :execrows
DELETE FROM sessions WHERE id_hash IN (
  SELECT id_hash FROM sessions WHERE expires_at < sqlc.arg(before)::timestamptz LIMIT sqlc.arg(batch)::bigint);

-- name: PurgeWebhookDeliveries :execrows
DELETE FROM webhook_deliveries WHERE delivery_id IN (
  SELECT delivery_id FROM webhook_deliveries
   WHERE received_at < sqlc.arg(processed_before)::timestamptz
     AND (processed_at IS NOT NULL OR received_at < sqlc.arg(unprocessed_before)::timestamptz)
   LIMIT sqlc.arg(batch)::bigint);

-- name: InstallationIDsDueForSync :many
-- Skips an installation whose last sync attempt succeeded within the cooldown. Failed, interrupted and
-- never-synced installations stay due. This mirrors the succeeded state of tenancy.GetSyncStatus.
SELECT i.github_id FROM installations i LEFT JOIN sync_state s ON s.installation_id = i.github_id
WHERE i.deleted_at IS NULL AND i.suspended_at IS NULL
  AND NOT (s.last_succeeded_at IS NOT NULL
    AND s.last_succeeded_at > now() - make_interval(secs => sqlc.arg(cooldown_secs)::double precision)
    AND s.last_error_code IS NULL
    AND NOT (s.last_started_at IS NOT NULL AND (s.last_finished_at IS NULL OR s.last_started_at > s.last_finished_at))
    AND NOT (s.requested_at IS NOT NULL AND (s.last_finished_at IS NULL OR s.requested_at > s.last_finished_at)))
ORDER BY i.github_id;

-- name: InstallationSyncFreshness :one
-- sqlc types aggregate timestamps as interface{}: min() over no rows is NULL.
SELECT min(s.last_succeeded_at) AS oldest_success,
       min(coalesce(s.last_succeeded_at, i.created_at)) AS oldest_anchor,
       count(*) FILTER (WHERE s.last_succeeded_at IS NULL)::bigint AS never_synced
  FROM installations i
  LEFT JOIN sync_state s ON s.installation_id = i.github_id
 WHERE i.deleted_at IS NULL AND i.suspended_at IS NULL;
