-- name: LockWebhookDelivery :one
SELECT (processed_at IS NOT NULL)::boolean AS processed FROM webhook_deliveries
 WHERE delivery_id = sqlc.arg(delivery_id) FOR UPDATE;

-- name: LockGitHubUser :exec
SELECT id FROM users WHERE github_id = sqlc.arg(github_id) FOR NO KEY UPDATE;

-- name: DeleteUserInstallationsByGitHubUser :exec
DELETE FROM user_installations
 WHERE user_id = (SELECT id FROM users WHERE github_id = sqlc.arg(github_id));

-- name: DeleteSessionsByGitHubUser :exec
DELETE FROM sessions
 WHERE user_id = (SELECT id FROM users WHERE github_id = sqlc.arg(github_id));

-- name: ExpireUserGrants :exec
UPDATE sessions SET grants_verified_at = '-infinity'
 WHERE user_id = (SELECT id FROM users WHERE github_id = sqlc.arg(github_id));

-- name: InsertAccountIfAbsent :exec
INSERT INTO accounts (github_id, login, type, avatar_url)
VALUES (sqlc.arg(github_id), sqlc.arg(login), sqlc.arg(type), sqlc.narg(avatar_url))
ON CONFLICT (github_id) DO NOTHING;

-- name: InsertInstallationIfAbsent :execrows
INSERT INTO installations (github_id, account_id, repository_selection)
VALUES (sqlc.arg(github_id), sqlc.arg(account_id), sqlc.arg(repository_selection))
ON CONFLICT (github_id) DO NOTHING;

-- name: SoftDeleteInstallation :exec
UPDATE installations SET deleted_at = now(), updated_at = now()
 WHERE github_id = sqlc.arg(github_id);

-- name: DeleteUserInstallationsByInstallation :exec
DELETE FROM user_installations WHERE installation_id = sqlc.arg(installation_id);
