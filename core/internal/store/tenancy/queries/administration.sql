-- name: GetAccessibleAdministrationInstallation :one
SELECT a.login, a.github_id AS account_id, i.github_id AS installation_id, a.type,
	(i.suspended_at IS NOT NULL)::boolean AS suspended, i.suspended_at
FROM accounts a
JOIN installations i ON i.account_id = a.github_id AND i.deleted_at IS NULL
JOIN session_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(user_id)::bigint
WHERE lower(a.login) = lower(sqlc.arg(login)::text)
ORDER BY a.updated_at DESC, i.github_id DESC
LIMIT 1;
