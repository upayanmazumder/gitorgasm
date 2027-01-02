-- name: LockWebhookDelivery :one
SELECT (processed_at IS NOT NULL)::boolean AS processed FROM webhook_deliveries
 WHERE delivery_id = sqlc.arg(delivery_id) FOR UPDATE;

-- name: LockGitHubUser :exec
SELECT id FROM users WHERE github_id = sqlc.arg(github_id) FOR NO KEY UPDATE;

-- name: RecordGitHubUserRevocation :one
-- The receipt time of the delivery follows GitHub's revocation, so any grant read at or before
-- it may precede the revocation. A later delivery never moves the time back.
INSERT INTO github_user_revocations (github_id, revoked_at)
SELECT sqlc.arg(github_id), d.received_at FROM webhook_deliveries d WHERE d.delivery_id = sqlc.arg(delivery_id)
ON CONFLICT (github_id) DO UPDATE
   SET revoked_at = greatest(github_user_revocations.revoked_at, EXCLUDED.revoked_at)
RETURNING revoked_at;

-- name: LockUserInstallationsByGitHubUser :exec
-- User-wide grants before session grants, the order of an installation removal.
SELECT FROM user_installations
 WHERE user_id = (SELECT id FROM users WHERE github_id = sqlc.arg(github_id))
 ORDER BY installation_id FOR UPDATE;

-- name: LockSessionsByGitHubUser :exec
-- Sessions before their grants, as sign-out and the expiry purge do; in one order for all writers.
SELECT FROM sessions
 WHERE user_id = (SELECT id FROM users WHERE github_id = sqlc.arg(github_id))
 ORDER BY id_hash FOR UPDATE;

-- name: LockSessionInstallationsByGitHubUser :exec
-- Session grants in session order, the order of an installation removal.
SELECT FROM session_installations
 WHERE user_id = (SELECT id FROM users WHERE github_id = sqlc.arg(github_id))
 ORDER BY session_id_hash, installation_id FOR UPDATE;

-- name: DeleteSessionsReadBefore :exec
-- A session whose grants were read after the revocation comes from a later authorization.
DELETE FROM sessions
 WHERE user_id = (SELECT id FROM users WHERE github_id = sqlc.arg(github_id))
   AND (grants_read_at IS NULL OR grants_read_at <= sqlc.arg(revoked_at)::timestamptz);

-- name: PruneUserInstallationsToSessions :exec
DELETE FROM user_installations ui
 WHERE ui.user_id = (SELECT id FROM users WHERE github_id = sqlc.arg(github_id))
   AND NOT EXISTS (SELECT FROM session_installations si
                    WHERE si.user_id = ui.user_id AND si.installation_id = ui.installation_id);

-- name: ExpireUserGrants :exec
-- A verification that started before this expiry no longer publishes its result.
-- Sessions are locked in id order, as a revocation locks them.
UPDATE sessions SET grants_verified_at = '-infinity', session_grants_verified_at = '-infinity',
       grants_generation = grants_generation + 1
 WHERE id_hash IN (SELECT id_hash FROM sessions
                    WHERE user_id = (SELECT id FROM users WHERE github_id = sqlc.arg(github_id))
                    ORDER BY id_hash FOR UPDATE);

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

-- name: LockSessionInstallationsByInstallation :exec
-- Session grants in session order, the order of a user revocation.
SELECT FROM session_installations WHERE installation_id = sqlc.arg(installation_id)
 ORDER BY session_id_hash FOR UPDATE;

-- name: DeleteSessionInstallationsByInstallation :exec
DELETE FROM session_installations WHERE installation_id = sqlc.arg(installation_id);
