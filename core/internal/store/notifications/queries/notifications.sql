-- API queries. They run under store.WithUser; RLS confines every row to app.user_id, and each
-- query names the user too. An organization notification is visible only while the caller still
-- holds a grant on a live installation, so losing access hides its title and body too.

-- name: ListNotifications :many
-- The organization login resolves only through the caller's current grant.
SELECT n.id, n.category, a.login AS organization, n.title, n.body, n.url, n.created_at, n.read_at
FROM notifications n
LEFT JOIN session_installations ui ON ui.user_id = n.user_id AND ui.installation_id = n.installation_id
LEFT JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
LEFT JOIN accounts a ON a.github_id = i.account_id
WHERE n.user_id = sqlc.arg(user_id)::bigint
	AND (NOT sqlc.arg(unread_only)::boolean OR n.read_at IS NULL)
	AND (n.installation_id IS NULL OR i.github_id IS NOT NULL)
ORDER BY n.created_at DESC, n.id DESC
OFFSET sqlc.arg(page_offset)::bigint LIMIT sqlc.arg(page_limit)::bigint;

-- name: CountNotifications :one
SELECT count(*) FROM notifications n
WHERE n.user_id = sqlc.arg(user_id)::bigint AND (NOT sqlc.arg(unread_only)::boolean OR n.read_at IS NULL)
	AND (n.installation_id IS NULL OR EXISTS (
		SELECT FROM session_installations ui
		JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
		WHERE ui.user_id = n.user_id AND ui.installation_id = n.installation_id));

-- name: CountUnread :one
SELECT count(*) FROM notifications n
WHERE n.user_id = sqlc.arg(user_id)::bigint AND n.read_at IS NULL
	AND (n.installation_id IS NULL OR EXISTS (
		SELECT FROM session_installations ui
		JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
		WHERE ui.user_id = n.user_id AND ui.installation_id = n.installation_id));

-- name: MarkNotificationRead :execrows
-- A read notification keeps its first read time, but still counts as found. A hidden one is not found.
UPDATE notifications n SET read_at = coalesce(n.read_at, now())
WHERE n.id = sqlc.arg(id)::bigint AND n.user_id = sqlc.arg(user_id)::bigint
	AND (n.installation_id IS NULL OR EXISTS (
		SELECT FROM session_installations ui
		JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
		WHERE ui.user_id = n.user_id AND ui.installation_id = n.installation_id));

-- name: MarkAllNotificationsRead :exec
UPDATE notifications n SET read_at = now()
WHERE n.user_id = sqlc.arg(user_id)::bigint AND n.read_at IS NULL
	AND (n.installation_id IS NULL OR EXISTS (
		SELECT FROM session_installations ui
		JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
		WHERE ui.user_id = n.user_id AND ui.installation_id = n.installation_id));

-- name: ListPreferences :many
-- An override for an organization the caller can no longer access has a null login.
SELECT p.installation_id, a.login, p.category, p.push, p.inbox
FROM notification_preferences p
LEFT JOIN session_installations ui ON ui.user_id = p.user_id AND ui.installation_id = p.installation_id
LEFT JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
LEFT JOIN accounts a ON a.github_id = i.account_id
WHERE p.user_id = sqlc.arg(user_id)::bigint
ORDER BY lower(a.login) NULLS FIRST, p.installation_id NULLS FIRST, p.category;

-- name: DeletePreferences :exec
-- Only the rows ListPreferences shows to this session: overrides for organizations outside its
-- grants belong to the user's other sessions and stay.
DELETE FROM notification_preferences p
WHERE p.user_id = sqlc.arg(user_id)::bigint
	AND (p.installation_id IS NULL OR EXISTS (
		SELECT FROM session_installations ui
		JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
		WHERE ui.user_id = p.user_id AND ui.installation_id = p.installation_id
			AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')));

-- name: InsertPreferences :exec
-- installation_ids uses 0 for an account default. The four arrays have equal length, so the
-- set-returning unnest calls advance in lockstep.
INSERT INTO notification_preferences (user_id, installation_id, category, push, inbox)
SELECT sqlc.arg(user_id)::bigint, NULLIF(unnest(sqlc.arg(installation_ids)::bigint[]), 0),
	unnest(sqlc.arg(categories)::text[]), unnest(sqlc.arg(pushes)::boolean[]), unnest(sqlc.arg(inboxes)::boolean[]);

-- name: UpsertPushSubscription :exec
INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth, user_agent)
VALUES (sqlc.arg(endpoint)::text, sqlc.arg(user_id)::bigint, sqlc.arg(p256dh)::text, sqlc.arg(auth)::text,
	sqlc.narg(user_agent)::text)
ON CONFLICT (endpoint) DO UPDATE
	SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth,
	    user_agent = EXCLUDED.user_agent, last_seen_at = now(), failures = 0;

-- name: DeletePushSubscription :exec
DELETE FROM push_subscriptions WHERE endpoint = sqlc.arg(endpoint)::text AND user_id = sqlc.arg(user_id)::bigint;
