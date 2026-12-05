-- name: HasDirtySources :one
SELECT EXISTS (SELECT FROM contribution_dirty_sources WHERE installation_id = sqlc.arg(installation_id))::boolean;
