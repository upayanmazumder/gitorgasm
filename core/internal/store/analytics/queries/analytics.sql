-- name: ContributorRepositories :many
WITH kinds AS (
	SELECT e.repository_id, r.name, r.full_name, e.kind, count(*) AS event_count,
		COALESCE(sum((e.metadata->>'additions')::bigint), 0)::bigint AS additions,
		COALESCE(sum((e.metadata->>'deletions')::bigint), 0)::bigint AS deletions
	FROM contribution_events e
	JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL
	JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
	JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE e.installation_id = sqlc.arg(installation_id)
		AND e.user_id = sqlc.arg(contributor_id) AND e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.occurred_at < sqlc.arg(to_at)::timestamptz
	GROUP BY e.repository_id, r.name, r.full_name, e.kind
)
SELECT repository_id, name, full_name, jsonb_object_agg(kind, event_count)::jsonb AS counts,
	sum(additions)::bigint AS additions, sum(deletions)::bigint AS deletions,
	sum(event_count)::bigint AS events, count(*) OVER () AS total
FROM kinds GROUP BY repository_id, name, full_name
ORDER BY events DESC, repository_id
OFFSET sqlc.arg(page_offset)::bigint LIMIT sqlc.arg(page_limit)::bigint;

-- name: ContributorFirstDay :one
-- The contributor's first UTC day with activity before to_at, or null when there is none.
SELECT min(d.day)::date AS first_day
FROM contribution_daily_rollups d
JOIN repositories r ON r.installation_id = d.installation_id AND r.github_id = d.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = d.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = d.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE d.installation_id = sqlc.arg(installation_id) AND d.user_id = sqlc.arg(contributor_id)
	AND d.day < (sqlc.arg(to_at)::timestamptz AT TIME ZONE 'UTC')::date;

-- name: ContributorHeatmap :many
SELECT d.day, COALESCE(sum(d.event_count), 0)::bigint AS event_count
FROM contribution_daily_rollups d
JOIN repositories r ON r.installation_id = d.installation_id AND r.github_id = d.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = d.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = d.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE d.installation_id = sqlc.arg(installation_id) AND d.user_id = sqlc.arg(contributor_id)
	AND d.day >= (sqlc.arg(from_at)::timestamptz AT TIME ZONE 'UTC')::date
	AND d.day < (sqlc.arg(to_at)::timestamptz AT TIME ZONE 'UTC')::date
GROUP BY d.day ORDER BY d.day;

-- name: DeleteRepositoryRollups :exec
DELETE FROM contribution_daily_rollups
WHERE installation_id = sqlc.arg(installation_id) AND repository_id = ANY(sqlc.arg(repository_ids)::bigint[]);

-- name: RebuildRepositoryRollups :exec
INSERT INTO contribution_daily_rollups
	(installation_id, repository_id, user_id, day, kind, is_bot, event_count, additions, deletions)
SELECT e.installation_id, e.repository_id, e.user_id, (e.occurred_at AT TIME ZONE 'UTC')::date,
	e.kind, e.is_bot, count(*),
	COALESCE(sum((e.metadata->>'additions')::bigint), 0),
	COALESCE(sum((e.metadata->>'deletions')::bigint), 0)
FROM contribution_events e JOIN repositories r
	ON r.github_id = e.repository_id AND r.installation_id = e.installation_id
WHERE e.installation_id = sqlc.arg(installation_id) AND e.repository_id = ANY(sqlc.arg(repository_ids)::bigint[])
GROUP BY e.installation_id, e.repository_id, e.user_id, (e.occurred_at AT TIME ZONE 'UTC')::date, e.kind, e.is_bot;

-- name: OverviewCounts :one
SELECT
	(SELECT count(*) FROM repositories r WHERE r.installation_id = i.github_id AND r.deleted_at IS NULL)::bigint AS repository_count,
	(SELECT count(*) FROM organization_members m WHERE m.installation_id = i.github_id)::bigint AS member_count,
	(SELECT count(*) FROM teams t WHERE t.installation_id = i.github_id AND (t.privacy <> 'secret'
		OR EXISTS (SELECT FROM team_memberships m WHERE m.installation_id = t.installation_id
			AND m.team_id = t.github_id AND m.github_user_id = sqlc.arg(viewer_github_id))
		OR EXISTS (SELECT FROM organization_members o WHERE o.installation_id = t.installation_id
			AND o.github_user_id = sqlc.arg(viewer_github_id) AND o.role = 'admin')))::bigint AS team_count
FROM installations i JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(user_id)
WHERE i.github_id = sqlc.arg(installation_id) AND i.deleted_at IS NULL;

-- name: CountActiveContributors :one
SELECT count(DISTINCT e.user_id)::bigint
FROM contribution_events e
JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE e.installation_id = sqlc.arg(installation_id)
	AND e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.occurred_at < sqlc.arg(to_at)::timestamptz;

-- name: TopContributors :many
SELECT e.user_id,
	(array_agg(e.user_login ORDER BY e.occurred_at DESC, e.repository_id DESC, e.event_id DESC))[1]::text AS user_login,
	count(*)::bigint AS event_count
FROM contribution_events e
JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE e.installation_id = sqlc.arg(installation_id)
	AND e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.occurred_at < sqlc.arg(to_at)::timestamptz
GROUP BY e.user_id ORDER BY count(*) DESC, e.user_id LIMIT 10;

-- name: OrganizationLastActivityDay :one
-- Organization and contributor reads are separate so a cached generic plan keeps the contributor's index.
SELECT (d.day::timestamp AT TIME ZONE 'UTC')::timestamptz AS day
FROM contribution_daily_rollups d
JOIN repositories r ON r.installation_id = d.installation_id AND r.github_id = d.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = d.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = d.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE d.installation_id = sqlc.arg(installation_id)
ORDER BY d.day DESC LIMIT 1;

-- name: ContributorLastActivityDay :one
SELECT (d.day::timestamp AT TIME ZONE 'UTC')::timestamptz AS day
FROM contribution_daily_rollups d
JOIN repositories r ON r.installation_id = d.installation_id AND r.github_id = d.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = d.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = d.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE d.installation_id = sqlc.arg(installation_id) AND d.user_id = sqlc.arg(contributor_id)
ORDER BY d.day DESC LIMIT 1;

-- name: ContributorLogin :one
SELECT candidate.login::text AS login FROM (
	SELECT m.login, 0 AS priority, NULL::timestamptz AS occurred_at, 0::bigint AS repository_id, ''::text AS event_id
	FROM organization_members m
	JOIN installations i ON i.github_id = m.installation_id AND i.deleted_at IS NULL
	JOIN user_installations ui ON ui.installation_id = m.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE m.installation_id = sqlc.arg(installation_id) AND m.github_user_id = sqlc.arg(contributor_id)
	UNION ALL
	SELECT e.user_login, 1, e.occurred_at, e.repository_id, e.event_id
	FROM contribution_events e
	JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL
	JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
	JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE e.installation_id = sqlc.arg(installation_id) AND e.user_id = sqlc.arg(contributor_id)
) candidate
ORDER BY priority, occurred_at DESC, repository_id DESC, event_id DESC LIMIT 1;

-- name: ReadOrganizationTotals :many
SELECT e.kind, count(*)::bigint AS event_count,
	COALESCE(sum((e.metadata->>'additions')::bigint), 0)::bigint AS additions,
	COALESCE(sum((e.metadata->>'deletions')::bigint), 0)::bigint AS deletions
FROM contribution_events e
JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE e.installation_id = sqlc.arg(installation_id)
	AND e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.occurred_at < sqlc.arg(to_at)::timestamptz
GROUP BY e.kind;

-- name: ReadContributorTotals :many
SELECT e.kind, count(*)::bigint AS event_count,
	COALESCE(sum((e.metadata->>'additions')::bigint), 0)::bigint AS additions,
	COALESCE(sum((e.metadata->>'deletions')::bigint), 0)::bigint AS deletions
FROM contribution_events e
JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE e.installation_id = sqlc.arg(installation_id)
	AND e.user_id = sqlc.arg(contributor_id)
	AND e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.occurred_at < sqlc.arg(to_at)::timestamptz
GROUP BY e.kind;

-- name: PublicRepositoryCount :one
SELECT count(*)::bigint FROM repositories r
JOIN installations i ON i.github_id = r.installation_id AND i.deleted_at IS NULL
WHERE r.installation_id = sqlc.arg(installation_id) AND r.deleted_at IS NULL AND NOT r.private;

-- name: PublicActivity :one
-- One authorized, time-bounded scan feeds every aggregate, so row visibility runs once per event.
WITH events AS MATERIALIZED (
	SELECT e.user_id, e.user_login, e.kind, e.occurred_at, e.repository_id, e.event_id
	FROM contribution_events e
	JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL AND NOT r.private
	JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
	WHERE e.installation_id = sqlc.arg(installation_id)
		AND e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.occurred_at < sqlc.arg(to_at)::timestamptz
), kinds AS (
	SELECT kind, count(*)::bigint AS event_count FROM events GROUP BY kind
), contributors AS (
	SELECT user_id, count(*)::bigint AS event_count,
		(array_agg(user_login ORDER BY occurred_at DESC, repository_id DESC, event_id DESC))[1]::text AS user_login
	FROM events GROUP BY user_id
), top AS (
	SELECT user_id, user_login, event_count FROM contributors ORDER BY event_count DESC, user_id LIMIT 10
)
SELECT (SELECT count(*) FROM contributors)::bigint AS active_contributors,
	COALESCE((SELECT array_agg(kind ORDER BY kind) FROM kinds), '{}')::text[] AS kinds,
	COALESCE((SELECT array_agg(event_count ORDER BY kind) FROM kinds), '{}')::bigint[] AS kind_counts,
	COALESCE((SELECT array_agg(user_id ORDER BY event_count DESC, user_id) FROM top), '{}')::bigint[] AS top_user_ids,
	COALESCE((SELECT array_agg(user_login ORDER BY event_count DESC, user_id) FROM top), '{}')::text[] AS top_user_logins,
	COALESCE((SELECT array_agg(event_count ORDER BY event_count DESC, user_id) FROM top), '{}')::bigint[] AS top_event_counts;

-- name: SearchContributors :many
-- All-time contributors whose current or any earlier login contains search, busiest first.
SELECT e.user_id,
	(array_agg(e.user_login ORDER BY e.occurred_at DESC, e.repository_id DESC, e.event_id DESC))[1]::text AS user_login,
	count(*)::bigint AS event_count
FROM contribution_events e
JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE e.installation_id = sqlc.arg(installation_id)
GROUP BY e.user_id
HAVING sqlc.arg(search)::text = '' OR bool_or(e.user_login ILIKE sqlc.arg(search) ESCAPE '\')
ORDER BY count(*) DESC, e.user_id
LIMIT sqlc.arg(row_limit)::bigint;
