-- name: InsertAuditEvent :exec
INSERT INTO audit_events (actor_user_id, installation_id, action, target, request_id, metadata)
VALUES (sqlc.narg(actor_user_id), sqlc.narg(installation_id), sqlc.arg(action), NULLIF(sqlc.arg(target)::text, ''), NULLIF(sqlc.arg(request_id)::text, ''), sqlc.arg(metadata)::jsonb);

-- name: HasAuditAccess :one
SELECT true FROM installations i
JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(actor_user_id)
WHERE i.github_id = sqlc.arg(installation_id) AND i.deleted_at IS NULL;

-- name: ListAuditEntries :many
SELECT e.id, e.occurred_at, e.actor_user_id, e.action, e.target, e.metadata, e.request_id, count(*) OVER () AS total
FROM audit_events e
JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(actor_user_id)
WHERE e.installation_id = sqlc.arg(installation_id) AND (sqlc.arg(action)::text = '' OR e.action = sqlc.arg(action)::text)
ORDER BY e.occurred_at DESC, e.id DESC
OFFSET sqlc.arg(page_offset)::bigint LIMIT sqlc.arg(page_limit)::bigint;
