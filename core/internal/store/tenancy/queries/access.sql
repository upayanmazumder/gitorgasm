-- name: StoreLiveAccess :one
UPDATE installations i SET permissions = sqlc.arg(permissions)::jsonb, events = sqlc.arg(events)::jsonb,
repository_selection = sqlc.arg(repository_selection)::text,
-- Only the suspension read before the GitHub request may be lifted; a newer one stays, and the later of two wins.
suspended_at = CASE WHEN i.suspended_at IS NOT DISTINCT FROM sqlc.narg(seen_suspended_at)::timestamptz
	THEN sqlc.narg(suspended_at)::timestamptz ELSE greatest(i.suspended_at, sqlc.narg(suspended_at)::timestamptz) END,
permissions_checked_at = now(), updated_at = now()
FROM session_installations ui WHERE ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(user_id)::bigint
AND i.github_id = sqlc.arg(installation_id)::bigint AND i.account_id = sqlc.arg(account_id)::bigint AND i.deleted_at IS NULL
RETURNING i.permissions_checked_at, i.suspended_at;
