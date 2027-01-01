-- name: GetSyncState :one
SELECT s.last_started_at, s.last_succeeded_at, s.last_finished_at, s.last_error_code
FROM installations i JOIN session_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(user_id)::bigint
LEFT JOIN people_sync_state s ON s.installation_id = i.github_id
WHERE i.github_id = sqlc.arg(installation_id)::bigint AND i.deleted_at IS NULL;

-- name: ListMembers :many
SELECT m.github_user_id, m.login, m.role, count(*) OVER () AS total
FROM organization_members m JOIN session_installations ui
ON ui.installation_id = m.installation_id AND ui.user_id = sqlc.arg(user_id)::bigint
JOIN installations i ON i.github_id = m.installation_id AND i.deleted_at IS NULL
WHERE m.installation_id = sqlc.arg(installation_id)::bigint AND (sqlc.arg(role)::text = '' OR m.role = sqlc.arg(role)::text)
AND (sqlc.arg(search_pattern)::text = '' OR m.login ILIKE sqlc.arg(search_pattern)::text ESCAPE '\')
ORDER BY
	CASE WHEN sqlc.arg(sort)::text = 'login' AND NOT sqlc.arg(descending)::boolean THEN lower(m.login) END ASC,
	CASE WHEN sqlc.arg(sort)::text = 'login' AND sqlc.arg(descending)::boolean THEN lower(m.login) END DESC,
	CASE WHEN sqlc.arg(sort)::text = 'role' AND NOT sqlc.arg(descending)::boolean THEN m.role END ASC,
	CASE WHEN sqlc.arg(sort)::text = 'role' AND sqlc.arg(descending)::boolean THEN m.role END DESC,
	lower(m.login), m.github_user_id
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: ListInvitations :many
SELECT invitation.github_id, invitation.invitee_id, invitation.invitee_login,
invitation.role, invitation.invited_at, invitation.team_count, count(*) OVER () AS total
FROM organization_invitations invitation JOIN session_installations ui
ON ui.installation_id = invitation.installation_id AND ui.user_id = sqlc.arg(user_id)::bigint
JOIN installations i ON i.github_id = invitation.installation_id AND i.deleted_at IS NULL
WHERE invitation.installation_id = sqlc.arg(installation_id)::bigint
ORDER BY invitation.invited_at DESC, invitation.github_id DESC LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;
