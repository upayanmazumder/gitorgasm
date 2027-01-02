-- name: HasDirtySources :one
SELECT EXISTS (SELECT FROM contribution_dirty_sources WHERE installation_id = sqlc.arg(installation_id) AND quarantined_at IS NULL)::boolean;

-- name: HasClaimableDirtySource :one
-- Matches the claim's filter: a runnable source of a live repository whose retry, if any, is due.
SELECT EXISTS (SELECT FROM contribution_dirty_sources d
JOIN installations i ON i.github_id = d.installation_id AND i.deleted_at IS NULL AND i.suspended_at IS NULL
JOIN repositories r ON r.github_id = d.repository_id AND r.installation_id = d.installation_id AND r.deleted_at IS NULL
WHERE d.installation_id = sqlc.arg(installation_id) AND d.quarantined_at IS NULL AND (d.retry_at IS NULL OR d.retry_at <= now()))::boolean;
