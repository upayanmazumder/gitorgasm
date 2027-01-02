-- System queries. They run on the BYPASSRLS system pool and only through System's fixed methods.

-- name: FanOutInstallation :many
-- Recipients hold a grant that GitHub confirmed after verified_after, and are still members: in the
-- synced member list of an organization, or the owner of a personal account. A grant left behind by
-- someone who lost access and never came back gets nothing. The member list counts only when the
-- latest people sync finished and published: a failed, cancelled or interrupted sync leaves it
-- unconfirmed, and then no organization member is notified.
-- Preference order: the organization override, then the account default, then on.
-- Only new inbox rows push, so a repeated job pushes nothing twice.
WITH members AS (
	SELECT ui.user_id,
		coalesce(
			(SELECT p.inbox FROM notification_preferences p
			  WHERE p.user_id = ui.user_id AND p.category = sqlc.arg(category)::text
			    AND p.installation_id = sqlc.arg(installation_id)::bigint),
			(SELECT p.inbox FROM notification_preferences p
			  WHERE p.user_id = ui.user_id AND p.category = sqlc.arg(category)::text AND p.installation_id IS NULL),
			true)::boolean AS inbox,
		coalesce(
			(SELECT p.push FROM notification_preferences p
			  WHERE p.user_id = ui.user_id AND p.category = sqlc.arg(category)::text
			    AND p.installation_id = sqlc.arg(installation_id)::bigint),
			(SELECT p.push FROM notification_preferences p
			  WHERE p.user_id = ui.user_id AND p.category = sqlc.arg(category)::text AND p.installation_id IS NULL),
			true)::boolean AS push
	FROM user_installations ui
	JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
	JOIN accounts a ON a.github_id = i.account_id
	JOIN users u ON u.id = ui.user_id
	WHERE ui.installation_id = sqlc.arg(installation_id)::bigint
	  AND ui.verified_at >= sqlc.arg(verified_after)::timestamptz
	  AND CASE WHEN a.type = 'Organization'
	           THEN EXISTS (SELECT FROM organization_members m
	                         WHERE m.installation_id = ui.installation_id AND m.github_user_id = u.github_id)
	                AND EXISTS (SELECT FROM people_sync_state s
	                             WHERE s.installation_id = ui.installation_id AND s.last_error_code IS NULL
	                               AND s.last_succeeded_at IS NOT NULL
	                               AND s.last_finished_at = s.last_succeeded_at
	                               AND s.last_started_at <= s.last_finished_at)
	           ELSE a.github_id = u.github_id END
), inserted AS (
	INSERT INTO notifications (user_id, installation_id, category, title, body, url, dedupe_key)
	SELECT m.user_id, sqlc.arg(installation_id)::bigint, sqlc.arg(category)::text, sqlc.arg(title)::text,
		sqlc.arg(body)::text, sqlc.arg(url)::text, sqlc.arg(dedupe_key)::text
	FROM members m WHERE m.inbox
	ON CONFLICT (user_id, dedupe_key) DO NOTHING
	RETURNING user_id
)
SELECT inserted.user_id, m.push FROM inserted JOIN members m ON m.user_id = inserted.user_id;

-- name: FanOutAnnouncement :many
-- Announcements are global categories, so only the account default applies.
WITH a AS (
	SELECT id, kind, title, body, url FROM announcements WHERE id = sqlc.arg(announcement_id)::bigint
), members AS (
	SELECT u.id AS user_id,
		coalesce((SELECT p.inbox FROM notification_preferences p, a
		           WHERE p.user_id = u.id AND p.category = a.kind AND p.installation_id IS NULL), true)::boolean AS inbox,
		coalesce((SELECT p.push FROM notification_preferences p, a
		           WHERE p.user_id = u.id AND p.category = a.kind AND p.installation_id IS NULL), true)::boolean AS push
	FROM users u
), inserted AS (
	INSERT INTO notifications (user_id, installation_id, category, title, body, url, dedupe_key)
	SELECT m.user_id, NULL, a.kind, a.title, a.body, a.url, 'announcement:' || a.id
	FROM members m, a WHERE m.inbox
	ON CONFLICT (user_id, dedupe_key) DO NOTHING
	RETURNING user_id
)
SELECT inserted.user_id, m.push FROM inserted JOIN members m ON m.user_id = inserted.user_id;

-- name: NotifyUser :execrows
-- A notification the user asked for ignores preferences.
INSERT INTO notifications (user_id, category, title, body, url, dedupe_key)
SELECT u.id, 'product_update', sqlc.arg(title)::text, sqlc.arg(body)::text, sqlc.arg(url)::text,
	sqlc.arg(dedupe_key)::text
FROM users u WHERE u.id = sqlc.arg(user_id)::bigint
ON CONFLICT (user_id, dedupe_key) DO NOTHING;

-- name: SubscriptionsForUsers :many
-- last_seen_at changes on every registration, so with the owner and keys it names the registration sent to.
SELECT endpoint, user_id, p256dh, auth, last_seen_at FROM push_subscriptions
WHERE user_id = ANY(sqlc.arg(user_ids)::bigint[])
ORDER BY user_id, endpoint;

-- name: RecordSendSuccess :exec
-- The outcome of a send applies only while the endpoint still holds the registration it went to.
UPDATE push_subscriptions SET last_sent_at = now(), failures = 0
WHERE endpoint = sqlc.arg(endpoint)::text AND user_id = sqlc.arg(user_id)::bigint AND p256dh = sqlc.arg(p256dh)::text
	AND auth = sqlc.arg(auth)::text AND last_seen_at = sqlc.arg(registered_at)::timestamptz;

-- name: RecordSendFailure :exec
UPDATE push_subscriptions SET failures = failures + 1
WHERE endpoint = sqlc.arg(endpoint)::text AND user_id = sqlc.arg(user_id)::bigint AND p256dh = sqlc.arg(p256dh)::text
	AND auth = sqlc.arg(auth)::text AND last_seen_at = sqlc.arg(registered_at)::timestamptz;

-- name: DeleteSubscription :exec
DELETE FROM push_subscriptions
WHERE endpoint = sqlc.arg(endpoint)::text AND user_id = sqlc.arg(user_id)::bigint AND p256dh = sqlc.arg(p256dh)::text
	AND auth = sqlc.arg(auth)::text AND last_seen_at = sqlc.arg(registered_at)::timestamptz;

-- name: ClaimEndpoint :execrows
-- One browser keeps its endpoint across sign-ins; the newest owner takes a stored one in one statement.
UPDATE push_subscriptions
SET user_id = sqlc.arg(user_id)::bigint, p256dh = sqlc.arg(p256dh)::text, auth = sqlc.arg(auth)::text,
	user_agent = sqlc.narg(user_agent)::text, last_seen_at = now(), failures = 0
WHERE endpoint = sqlc.arg(endpoint)::text;

-- name: InsertAnnouncement :one
-- A repeated key inserts nothing and returns no row.
INSERT INTO announcements (kind, key, title, body, url, published_at)
VALUES (sqlc.arg(kind)::text, sqlc.arg(key)::text, sqlc.arg(title)::text, sqlc.arg(body)::text,
	sqlc.arg(url)::text, sqlc.arg(published_at)::timestamptz)
ON CONFLICT (key) DO NOTHING
RETURNING id;

-- name: AnnouncementIDByKey :one
-- A separate statement: its snapshot includes a concurrent insert that won the key.
SELECT id FROM announcements WHERE key = sqlc.arg(key)::text;

-- name: KnownAnnouncementKeys :many
SELECT key FROM announcements WHERE key = ANY(sqlc.arg(keys)::text[]);

-- name: DigestDelivered :one
-- A digest counts as delivered once a current grant holder's inbox holds it; the lookup per holder uses
-- the inbox's unique key.
SELECT EXISTS (SELECT FROM user_installations ui
	JOIN notifications n ON n.user_id = ui.user_id AND n.dedupe_key = sqlc.arg(dedupe_key)::text
	WHERE ui.installation_id = sqlc.arg(installation_id)::bigint AND n.installation_id = ui.installation_id)::boolean;

-- name: NewestRelease :one
SELECT key, published_at FROM announcements WHERE kind = 'release_note'
ORDER BY published_at DESC, id DESC LIMIT 1;

-- name: InstallationDigest :one
-- Bot activity is left out. Days are UTC calendar days, from inclusive, to exclusive.
-- Only the three counted kinds and repositories still in the installation take part, so the
-- repository count names where the counted activity happened.
SELECT a.login,
	coalesce(sum(r.event_count) FILTER (WHERE r.kind = 'commit'), 0)::bigint AS commits,
	coalesce(sum(r.event_count) FILTER (WHERE r.kind = 'pr_merge'), 0)::bigint AS merged,
	coalesce(sum(r.event_count) FILTER (WHERE r.kind = 'review'), 0)::bigint AS reviews,
	count(DISTINCT r.repository_id)::bigint AS repositories
FROM installations i
JOIN accounts a ON a.github_id = i.account_id
LEFT JOIN (contribution_daily_rollups r
	JOIN repositories rp ON rp.github_id = r.repository_id AND rp.installation_id = r.installation_id
		AND rp.deleted_at IS NULL)
	ON r.installation_id = i.github_id AND NOT r.is_bot AND r.kind IN ('commit', 'pr_merge', 'review')
	AND r.day >= sqlc.arg(from_day)::date AND r.day < sqlc.arg(to_day)::date
WHERE i.github_id = sqlc.arg(installation_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL
GROUP BY a.login;

-- name: PurgeNotifications :execrows
DELETE FROM notifications WHERE id IN (
	SELECT id FROM notifications
	 WHERE (read_at IS NOT NULL AND created_at < sqlc.arg(read_before)::timestamptz)
	    OR created_at < sqlc.arg(any_before)::timestamptz
	 LIMIT sqlc.arg(batch)::bigint);

-- name: PurgePushSubscriptions :execrows
-- The outer condition repeats the test, so a registration refreshed while the purge waited on its row stays.
DELETE FROM push_subscriptions s WHERE s.endpoint IN (
	SELECT endpoint FROM push_subscriptions
	 WHERE last_seen_at < sqlc.arg(idle_before)::timestamptz OR failures >= sqlc.arg(max_failures)::integer
	 LIMIT sqlc.arg(batch)::bigint)
	AND (s.last_seen_at < sqlc.arg(idle_before)::timestamptz OR s.failures >= sqlc.arg(max_failures)::integer);

-- name: GetAnnouncement :one
SELECT id, kind, key, title, body, url, published_at FROM announcements WHERE id = sqlc.arg(id)::bigint;
