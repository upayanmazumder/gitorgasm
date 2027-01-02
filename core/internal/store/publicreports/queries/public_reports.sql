-- name: GetPublicReport :one
SELECT login_key, login, account_id, status, error_code, requested_at, started_at, finished_at,
	data_as_of, period_start, period_end, overview
FROM public_reports WHERE login_key = sqlc.arg(login_key)::text;

-- name: LockPublicReport :one
SELECT login_key, login, account_id, status, error_code, requested_at, started_at, finished_at,
	data_as_of, period_start, period_end, overview
FROM public_reports WHERE login_key = sqlc.arg(login_key)::text FOR UPDATE;

-- name: ClearExpiredPublicReportData :exec
UPDATE public_reports
SET data_as_of = NULL, period_start = NULL, period_end = NULL, overview = NULL, repositories = NULL, scoreboards = NULL
WHERE login_key = sqlc.arg(login_key)::text AND data_as_of < sqlc.arg(expired_before)::timestamptz;

-- name: RequestPublicReport :one
INSERT INTO public_reports (login_key, login, status, requested_at)
VALUES (sqlc.arg(login_key)::text, sqlc.arg(login)::text, 'queued', now())
ON CONFLICT (login_key) DO UPDATE
SET status = 'queued', requested_at = now(), error_code = NULL, login = EXCLUDED.login
RETURNING login_key, login, account_id, status, error_code, requested_at, started_at, finished_at,
	data_as_of, period_start, period_end, overview;

-- name: StartPublicReport :execrows
UPDATE public_reports SET status = 'collecting', started_at = now(), error_code = NULL
WHERE login_key = sqlc.arg(login_key)::text;

-- name: FinishPublicReport :execrows
UPDATE public_reports
SET status = 'ready', error_code = NULL, finished_at = now(), login = sqlc.arg(login)::text,
	account_id = sqlc.arg(account_id)::bigint, data_as_of = sqlc.arg(data_as_of)::timestamptz,
	period_start = sqlc.arg(period_start)::timestamptz, period_end = sqlc.arg(period_end)::timestamptz,
	overview = sqlc.arg(overview)::jsonb, repositories = sqlc.arg(repositories)::jsonb,
	scoreboards = sqlc.arg(scoreboards)::jsonb
WHERE login_key = sqlc.arg(login_key)::text;

-- name: FailPublicReport :execrows
UPDATE public_reports SET status = 'failed', error_code = sqlc.arg(error_code)::text, finished_at = now()
WHERE login_key = sqlc.arg(login_key)::text;

-- name: LoadPublicReportScoresPage :one
WITH snap AS (
	SELECT pr.scoreboards AS result FROM public_reports pr
	WHERE pr.login_key = sqlc.arg(login_key)::text AND pr.scoreboards IS NOT NULL
), matched AS (
	SELECT a.value, a.ord, count(*) OVER () AS total,
		CASE sqlc.arg(sort)::text
			WHEN 'commits' THEN (a.value->'counts'->>'commits')::numeric
			WHEN 'pull_requests' THEN (a.value->'counts'->>'pullRequests')::numeric
			WHEN 'reviews' THEN (a.value->'counts'->>'reviews')::numeric
			WHEN 'issues' THEN (a.value->'counts'->>'issues')::numeric
			WHEN 'lines' THEN (a.value->>'additions')::numeric + (a.value->>'deletions')::numeric
		END AS sort_num,
		lower(COALESCE(a.value->>'userLogin', a.value->>'repoName')) AS sort_text
	FROM snap, jsonb_array_elements(COALESCE(snap.result -> sqlc.arg(view)::text, '[]'::jsonb)) WITH ORDINALITY AS a(value, ord)
	WHERE sqlc.arg(search)::text = '' OR CASE sqlc.arg(view)::text
		WHEN 'contributors' THEN a.value->>'userLogin' ILIKE sqlc.arg(search) ESCAPE '\'
		ELSE a.value->>'repoName' ILIKE sqlc.arg(search) ESCAPE '\' END
), ordered AS (
	SELECT m.value, m.total, row_number() OVER (ORDER BY
		CASE WHEN sqlc.arg(descending)::boolean THEN m.sort_num END DESC NULLS LAST,
		CASE WHEN NOT sqlc.arg(descending)::boolean THEN m.sort_num END ASC NULLS LAST,
		CASE WHEN sqlc.arg(sort)::text = 'name' AND sqlc.arg(descending)::boolean THEN m.sort_text END DESC,
		CASE WHEN sqlc.arg(sort)::text = 'name' AND NOT sqlc.arg(descending)::boolean THEN m.sort_text END ASC,
		CASE WHEN sqlc.arg(sort)::text = 'rank' AND sqlc.arg(descending)::boolean THEN m.ord END DESC,
		m.ord) AS pos
	FROM matched m
)
SELECT CASE WHEN fast.length IS NOT NULL THEN fast.board_rows
	ELSE COALESCE((SELECT jsonb_agg(p.value ORDER BY p.pos)
		FROM (SELECT value, pos FROM ordered ORDER BY pos OFFSET sqlc.arg(page_offset)::bigint LIMIT sqlc.arg(page_limit)::bigint) p), '[]'::jsonb)
	END::jsonb AS board_rows,
	COALESCE(fast.length, (SELECT total FROM matched LIMIT 1), 0)::bigint AS total,
	COALESCE(jsonb_array_length(stored.result->'contributors'), 0)::bigint AS contributors,
	COALESCE(jsonb_array_length(stored.result->'repositories'), 0)::bigint AS repositories
FROM snap
-- Concatenating an empty object returns the stored value decompressed once, for the counts and the page.
CROSS JOIN LATERAL (SELECT snap.result || '{}'::jsonb AS result OFFSET 0) stored
-- The stored boards are in rank order, so a rank page without a search reads its rows by position
-- instead of sorting the whole board.
LEFT JOIN LATERAL (
	SELECT b.length, COALESCE((SELECT jsonb_agg(e.value ORDER BY e.pos) FROM (
		SELECT p.pos, b.board -> (CASE WHEN sqlc.arg(descending)::boolean THEN b.length - 1 - p.pos ELSE p.pos END)::integer AS value
		FROM generate_series(sqlc.arg(page_offset)::bigint, LEAST(sqlc.arg(page_offset)::bigint + sqlc.arg(page_limit)::bigint, b.length) - 1) AS p(pos)
		OFFSET 0) e), '[]'::jsonb) AS board_rows
	FROM (SELECT v.board, jsonb_array_length(v.board)::bigint AS length
		-- The condition stays inside, so a cached generic plan never builds the page for other requests.
		FROM (SELECT COALESCE(stored.result -> sqlc.arg(view)::text, '[]'::jsonb) AS board
			WHERE sqlc.arg(sort)::text = 'rank' AND sqlc.arg(search)::text = '' OFFSET 0) v) b
) fast ON true;

-- name: ListPublicReportRepositories :one
WITH rep AS (
	SELECT pr.repositories AS items FROM public_reports pr
	WHERE pr.login_key = sqlc.arg(login_key)::text AND pr.repositories IS NOT NULL
), matched AS (
	SELECT e.value, e.ord, count(*) OVER () AS total,
		lower(e.value->>'name') AS sort_name,
		(e.value->>'pushed_at')::timestamptz AS sort_pushed,
		(e.value->>'stargazers')::bigint AS sort_stars
	FROM rep, jsonb_array_elements(rep.items) WITH ORDINALITY AS e(value, ord)
	WHERE (sqlc.arg(search)::text = '' OR e.value->>'full_name' ILIKE sqlc.arg(search)::text ESCAPE '\')
		AND (sqlc.arg(kind)::text = 'all'
			OR (sqlc.arg(kind)::text = 'source' AND NOT (e.value->>'fork')::boolean AND NOT (e.value->>'archived')::boolean)
			OR (sqlc.arg(kind)::text = 'fork' AND (e.value->>'fork')::boolean)
			OR (sqlc.arg(kind)::text = 'archived' AND (e.value->>'archived')::boolean))
), ordered AS (
	SELECT m.value, m.total, row_number() OVER (ORDER BY
		CASE WHEN sqlc.arg(sort)::text = 'name' AND NOT sqlc.arg(descending)::boolean THEN m.sort_name END ASC,
		CASE WHEN sqlc.arg(sort)::text = 'name' AND sqlc.arg(descending)::boolean THEN m.sort_name END DESC,
		CASE WHEN sqlc.arg(sort)::text = 'pushed' AND NOT sqlc.arg(descending)::boolean THEN m.sort_pushed END ASC NULLS LAST,
		CASE WHEN sqlc.arg(sort)::text = 'pushed' AND sqlc.arg(descending)::boolean THEN m.sort_pushed END DESC NULLS LAST,
		CASE WHEN sqlc.arg(sort)::text = 'stars' AND NOT sqlc.arg(descending)::boolean THEN m.sort_stars END ASC,
		CASE WHEN sqlc.arg(sort)::text = 'stars' AND sqlc.arg(descending)::boolean THEN m.sort_stars END DESC,
		(m.value->>'github_id')::bigint) AS pos
	FROM matched m
)
SELECT COALESCE((SELECT jsonb_agg(p.value ORDER BY p.pos)
		FROM (SELECT value, pos FROM ordered ORDER BY pos OFFSET sqlc.arg(page_offset)::bigint LIMIT sqlc.arg(page_limit)::bigint) p), '[]'::jsonb)::jsonb AS repository_rows,
	COALESCE((SELECT total FROM matched LIMIT 1), 0)::bigint AS total;
