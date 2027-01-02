-- name: ListScoringPresets :many
SELECT p.name, p.query, p.is_active FROM scoring_presets p
JOIN session_installations ui ON ui.installation_id = p.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE p.installation_id = sqlc.arg(installation_id) ORDER BY lower(p.name), p.name;

-- name: GetScoringPresetQuery :one
SELECT p.query FROM scoring_presets p
JOIN session_installations ui ON ui.installation_id = p.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE p.installation_id = sqlc.arg(installation_id) AND p.name = sqlc.arg(name);

-- name: ActiveRules :one
SELECT NULLIF(p.query->'rules', 'null'::jsonb)::jsonb AS rules FROM scoring_presets p
JOIN session_installations ui ON ui.installation_id = p.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE p.installation_id = sqlc.arg(installation_id) AND p.is_active;

-- name: WorkerActiveRules :one
SELECT NULLIF(p.query->'rules', 'null'::jsonb)::jsonb AS rules FROM scoring_presets p
JOIN installations i ON i.github_id = p.installation_id AND i.deleted_at IS NULL
WHERE p.installation_id = sqlc.arg(installation_id) AND p.is_active;

-- name: HasPresetAccess :one
SELECT EXISTS (SELECT 1 FROM session_installations ui
	JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
	WHERE ui.installation_id = sqlc.arg(installation_id) AND ui.user_id = sqlc.arg(user_id));

-- name: BumpChangedRulesGeneration :one
UPDATE scoring_state AS st SET generation = st.generation + 1
WHERE st.installation_id = sqlc.arg(installation_id) AND st.generation > 0
	AND EXISTS (SELECT FROM session_installations ui
		WHERE ui.installation_id = st.installation_id AND ui.user_id = sqlc.arg(user_id) AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex'))
	AND sqlc.arg(before)::jsonb IS DISTINCT FROM (SELECT NULLIF(p.query->'rules', 'null'::jsonb)
		FROM scoring_presets p WHERE p.installation_id = sqlc.arg(installation_id) AND p.is_active)
RETURNING generation;

-- name: UpsertScoringPreset :one
INSERT INTO scoring_presets (installation_id, name, query)
SELECT sqlc.arg(installation_id)::bigint, sqlc.arg(name)::text, sqlc.arg(query)::jsonb
WHERE ((SELECT count(*) FROM scoring_presets WHERE installation_id = sqlc.arg(installation_id)) < sqlc.arg(max_presets)::bigint
	OR EXISTS (SELECT 1 FROM scoring_presets WHERE installation_id = sqlc.arg(installation_id) AND name = sqlc.arg(name)))
	-- A missing row means the preset limit, or a grant revoked after lockPresets; the caller tells them apart.
	AND EXISTS (SELECT 1 FROM session_installations ui
		WHERE ui.installation_id = sqlc.arg(installation_id)::bigint AND ui.user_id = sqlc.arg(user_id))
ON CONFLICT (installation_id, name) DO UPDATE SET query = EXCLUDED.query, updated_at = now()
RETURNING name, query, is_active;

-- name: GetScoringPreset :one
SELECT name, query, is_active FROM scoring_presets WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.name = sqlc.arg(name)
	AND EXISTS (SELECT 1 FROM session_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: GetScoringPresetActive :one
SELECT is_active FROM scoring_presets WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.name = sqlc.arg(name)
	AND EXISTS (SELECT 1 FROM session_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: DeleteScoringPreset :exec
DELETE FROM scoring_presets WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.name = sqlc.arg(name)
	AND EXISTS (SELECT 1 FROM session_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: DeactivateScoringPresets :exec
UPDATE scoring_presets SET is_active = false, updated_at = now()
WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.is_active
	AND EXISTS (SELECT 1 FROM session_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: ActivateScoringPreset :exec
UPDATE scoring_presets SET is_active = true, updated_at = now()
WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.name = sqlc.arg(name)
	AND EXISTS (SELECT 1 FROM session_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: GetScoringState :one
SELECT COALESCE(state.generation, 0)::bigint AS generation, COALESCE(state.scored_generation, 0)::bigint AS scored_generation,
	state.last_ingested_at, state.last_scored_at, (state.last_failed_at IS NOT NULL OR dirty.quarantined > 0)::boolean AS ingestion_failed,
	COALESCE(state.input_version, 0)::smallint AS input_version, state.data_as_of,
	(EXISTS (SELECT FROM contribution_runs cr WHERE cr.installation_id = i.github_id AND cr.completed_at IS NULL
	        AND (cr.source_repository_id IS NULL OR EXISTS (SELECT FROM repositories r WHERE r.github_id = cr.source_repository_id AND r.installation_id = cr.installation_id AND r.deleted_at IS NULL)))
	    OR dirty.unresolved > 0)::boolean AS pending_work,
	COALESCE(state.input_provisional, false)::boolean AS input_provisional,
	state.provisional_bucket,
	dirty.quarantined AS quarantined_sources, dirty.deferred AS deferred_sources, dirty.next_retry_at
FROM installations i
LEFT JOIN scoring_state state ON state.installation_id = i.github_id
CROSS JOIN LATERAL (
	-- A quarantined source is not runnable work, but its data is incomplete; a backed-off source stays pending unless parked (missing, unverified or not confirmed deleted on GitHub).
	SELECT count(*) FILTER (WHERE ds.quarantined_at IS NULL AND NOT (ds.attempts > 0 AND ds.retry_at > now()
		AND ds.last_error_code IN ('github_not_found', 'comment_parent_unverified', 'issue_repository_unverified', 'issues_disabled', 'gone_unconfirmed', 'gone_pending', 'unverified_redirect', 'redirect_target_unavailable', 'moved_outside_installation')))::bigint AS unresolved,
		count(*) FILTER (WHERE ds.quarantined_at IS NOT NULL)::bigint AS quarantined,
		count(*) FILTER (WHERE ds.quarantined_at IS NULL AND ds.retry_at > now())::bigint AS deferred,
		min(ds.retry_at) FILTER (WHERE ds.quarantined_at IS NULL AND ds.retry_at > now()) AS next_retry_at
	FROM contribution_dirty_sources ds JOIN repositories r ON r.github_id = ds.repository_id AND r.installation_id = ds.installation_id AND r.deleted_at IS NULL
	WHERE ds.installation_id = i.github_id
) dirty
JOIN session_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(user_id)
WHERE i.github_id = sqlc.arg(installation_id) AND i.deleted_at IS NULL;

-- name: GetWorkerScoringState :one
SELECT COALESCE(state.generation, 0)::bigint AS generation, COALESCE(state.scored_generation, 0)::bigint AS scored_generation,
	state.last_ingested_at, state.last_scored_at, (state.last_failed_at IS NOT NULL OR dirty.quarantined > 0)::boolean AS ingestion_failed,
	COALESCE(state.input_version, 0)::smallint AS input_version, state.data_as_of,
	(EXISTS (SELECT FROM contribution_runs cr WHERE cr.installation_id = i.github_id AND cr.completed_at IS NULL
	        AND (cr.source_repository_id IS NULL OR EXISTS (SELECT FROM repositories r WHERE r.github_id = cr.source_repository_id AND r.installation_id = cr.installation_id AND r.deleted_at IS NULL)))
	    OR dirty.unresolved > 0)::boolean AS pending_work,
	COALESCE(state.input_provisional, false)::boolean AS input_provisional,
	state.provisional_bucket,
	dirty.quarantined AS quarantined_sources, dirty.deferred AS deferred_sources, dirty.next_retry_at
FROM installations i
LEFT JOIN scoring_state state ON state.installation_id = i.github_id
CROSS JOIN LATERAL (
	-- A quarantined source is not runnable work, but its data is incomplete; a backed-off source stays pending unless parked (missing, unverified or not confirmed deleted on GitHub).
	SELECT count(*) FILTER (WHERE ds.quarantined_at IS NULL AND NOT (ds.attempts > 0 AND ds.retry_at > now()
		AND ds.last_error_code IN ('github_not_found', 'comment_parent_unverified', 'issue_repository_unverified', 'issues_disabled', 'gone_unconfirmed', 'gone_pending', 'unverified_redirect', 'redirect_target_unavailable', 'moved_outside_installation')))::bigint AS unresolved,
		count(*) FILTER (WHERE ds.quarantined_at IS NOT NULL)::bigint AS quarantined,
		count(*) FILTER (WHERE ds.quarantined_at IS NULL AND ds.retry_at > now())::bigint AS deferred,
		min(ds.retry_at) FILTER (WHERE ds.quarantined_at IS NULL AND ds.retry_at > now()) AS next_retry_at
	FROM contribution_dirty_sources ds JOIN repositories r ON r.github_id = ds.repository_id AND r.installation_id = ds.installation_id AND r.deleted_at IS NULL
	WHERE ds.installation_id = i.github_id
) dirty
WHERE i.github_id = sqlc.arg(installation_id) AND i.deleted_at IS NULL;

-- name: GetUnpublishedGeneration :one
SELECT COALESCE((SELECT generation FROM scoring_state
	WHERE installation_id = sqlc.arg(installation_id) AND generation > scored_generation AND NOT input_provisional), 0)::bigint AS generation;

-- name: LockScoringGeneration :one
SELECT state.generation FROM scoring_state state
JOIN session_installations ui ON ui.installation_id = state.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE state.installation_id = sqlc.arg(installation_id) FOR UPDATE OF state;

-- name: LockWorkerScoringGeneration :one
SELECT generation FROM scoring_state WHERE installation_id = sqlc.arg(installation_id) FOR UPDATE;

-- name: LockProvisionalScoringState :one
SELECT provisional_bucket, provisional_claimed_until FROM scoring_state
WHERE installation_id = sqlc.arg(installation_id) AND input_provisional AND generation > scored_generation FOR UPDATE;

-- name: ScheduleProvisionalBucket :one
-- Moves the provisional bucket to at least the given one, never back, while a provisional generation waits.
UPDATE scoring_state SET provisional_bucket = GREATEST(provisional_bucket, sqlc.arg(bucket)::timestamptz)
WHERE installation_id = sqlc.arg(installation_id) AND input_provisional AND generation > scored_generation
RETURNING provisional_bucket::timestamptz AS provisional_bucket;

-- name: ClaimProvisionalScoringSlot :exec
UPDATE scoring_state SET provisional_claimed_until = sqlc.arg(claimed_until)::timestamptz WHERE installation_id = sqlc.arg(installation_id);

-- name: LockProvisionalEligibleGeneration :one
SELECT true FROM scoring_state
WHERE installation_id = sqlc.arg(installation_id) AND scored_generation < sqlc.arg(generation)::bigint AND generation >= sqlc.arg(generation)::bigint FOR UPDATE;

-- name: UpsertScoreSnapshot :exec
INSERT INTO score_snapshots (installation_id, generation, query_key, result, provisional, data_as_of, request_key)
VALUES (sqlc.arg(installation_id), sqlc.arg(generation), sqlc.arg(query_key), sqlc.arg(result)::jsonb, sqlc.arg(provisional)::boolean, sqlc.narg(data_as_of), sqlc.narg(request_key))
ON CONFLICT (installation_id, generation, query_key)
DO UPDATE SET result = EXCLUDED.result, created_at = now(), provisional = EXCLUDED.provisional, data_as_of = EXCLUDED.data_as_of,
	request_key = EXCLUDED.request_key;

-- name: MarkGenerationScored :exec
UPDATE scoring_state SET scored_generation = sqlc.arg(generation)::bigint, last_scored_at = now()
WHERE installation_id = sqlc.arg(installation_id);

-- name: WorkerDefaultBoardsUnchanged :one
-- True when the default board members see now has the same boards as result. That board can be
-- a provisional one of this generation, which replaced the older final boards during the sync.
SELECT COALESCE((SELECT ss.result->'contributors' IS NOT DISTINCT FROM (sqlc.arg(result)::jsonb)->'contributors'
		AND ss.result->'repositories' IS NOT DISTINCT FROM (sqlc.arg(result)::jsonb)->'repositories'
		-- Team ids are provenance, not board content, so a board first stored with them is unchanged.
		AND (SELECT jsonb_agg(t.value - 'teamId' ORDER BY t.ord) FROM jsonb_array_elements(COALESCE(ss.result->'teams', '[]')) WITH ORDINALITY AS t(value, ord))
			IS NOT DISTINCT FROM (SELECT jsonb_agg(t.value - 'teamId' ORDER BY t.ord)
			FROM jsonb_array_elements(COALESCE((sqlc.arg(result)::jsonb)->'teams', '[]')) WITH ORDINALITY AS t(value, ord))
	FROM score_snapshots ss
	WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.query_key = 'default' AND ss.generation <= sqlc.arg(generation)::bigint
	ORDER BY ss.generation DESC LIMIT 1), false)::boolean AS unchanged;

-- name: DeleteOlderScoreSnapshots :exec
-- Custom results with a request_key stay as the last result of their query until a newer one
-- replaces them or TrimQuerySnapshots evicts them. A provisional publication keeps the public boards and
-- the newest final default board, which a stale default query shows, until a final publication.
DELETE FROM score_snapshots AS ss WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation < sqlc.arg(generation)::bigint
	AND ((ss.query_key = 'default' AND NOT (sqlc.arg(provisional)::boolean AND NOT ss.provisional AND ss.generation = (
			SELECT max(f.generation) FROM score_snapshots f WHERE f.installation_id = ss.installation_id
				AND f.query_key = 'default' AND NOT f.provisional AND f.generation < sqlc.arg(generation)::bigint)))
		OR (ss.query_key = 'public' AND NOT sqlc.arg(provisional)::boolean)
		OR (ss.query_key NOT IN ('default', 'public') AND ss.request_key IS NULL));

-- name: DeleteReplacedQuerySnapshots :exec
DELETE FROM score_snapshots WHERE installation_id = sqlc.arg(installation_id) AND request_key = sqlc.arg(request_key)::text
	AND generation < sqlc.arg(generation)::bigint;

-- name: TrimQuerySnapshots :exec
-- Keeps the newest custom results of an installation across generations.
DELETE FROM score_snapshots AS ss WHERE ss.installation_id = sqlc.arg(installation_id)
	AND ss.query_key NOT IN ('default', 'public') AND (ss.generation, ss.query_key) NOT IN (
	  SELECT k.generation, k.query_key FROM score_snapshots k WHERE k.installation_id = sqlc.arg(installation_id) AND k.query_key NOT IN ('default', 'public')
	   ORDER BY k.created_at DESC, k.generation DESC LIMIT sqlc.arg(keep)::bigint);

-- name: LastFinalSnapshot :one
-- The newest final result a stale request can show: the same custom query, or the default board.
SELECT last.generation, last.query_key, last.provisional, last.data_as_of::timestamptz AS data_as_of FROM (
	SELECT ss.generation, ss.query_key, ss.provisional,
		COALESCE(ss.data_as_of, (SELECT p.data_as_of FROM score_snapshots p WHERE p.installation_id = ss.installation_id
			AND p.generation = ss.generation AND p.query_key = 'public')) AS data_as_of
	FROM score_snapshots ss
	JOIN session_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE ss.installation_id = sqlc.arg(installation_id) AND NOT ss.provisional
		AND CASE WHEN sqlc.arg(request_key)::text = '' THEN ss.query_key = 'default' ELSE ss.request_key = sqlc.arg(request_key)::text END
) last
WHERE last.data_as_of IS NOT NULL
ORDER BY last.generation DESC LIMIT 1;

-- name: LoadSnapshot :one
WITH snap AS (
	SELECT ss.result FROM score_snapshots ss
	JOIN session_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = sqlc.arg(query_key)
), visible_teams AS (
	-- Stored team rows are authorized by GitHub team id; a row without one is not served.
	SELECT to_jsonb(t.github_id) AS team_id FROM teams t
	WHERE t.installation_id = sqlc.arg(installation_id) AND (t.privacy <> 'secret'
		OR EXISTS (SELECT FROM team_memberships m WHERE m.installation_id = t.installation_id
			AND m.team_id = t.github_id AND m.github_user_id = sqlc.arg(viewer_github_id))
		OR EXISTS (SELECT FROM organization_members o WHERE o.installation_id = t.installation_id
			AND o.github_user_id = sqlc.arg(viewer_github_id) AND o.role = 'admin'))
)
SELECT jsonb_set(snap.result, '{teams}', COALESCE((
	-- Ranks count only the visible teams; equal stored ranks stay equal (1, 1, 3).
	SELECT jsonb_agg(jsonb_set(v.value - 'teamId', '{rank}', to_jsonb(v.visible_rank)) ORDER BY v.ord) FROM (
		SELECT t.value, t.ord, rank() OVER (ORDER BY (t.value->>'rank')::numeric) AS visible_rank
		FROM jsonb_array_elements(COALESCE(snap.result->'teams', '[]'::jsonb)) WITH ORDINALITY AS t(value, ord)
		WHERE t.value->'teamId' IN (SELECT team_id FROM visible_teams)) v), '[]'::jsonb))::jsonb AS result
FROM snap;

-- name: LoadSnapshotBoard :one
SELECT CASE WHEN sqlc.arg(view)::text = 'teams' THEN COALESCE((
	-- Ranks count only the visible teams; equal stored ranks stay equal (1, 1, 3).
	SELECT jsonb_agg(jsonb_set(v.value - 'teamId', '{rank}', to_jsonb(v.visible_rank)) ORDER BY v.ord) FROM (
		SELECT e.value, e.ord, rank() OVER (ORDER BY (e.value->>'rank')::numeric) AS visible_rank
		FROM jsonb_array_elements(COALESCE(ss.result->'teams', '[]'::jsonb)) WITH ORDINALITY AS e(value, ord)
		WHERE e.value->'teamId' IN (
			SELECT to_jsonb(t.github_id) FROM teams t
			WHERE t.installation_id = ss.installation_id AND (t.privacy <> 'secret'
				OR EXISTS (SELECT FROM team_memberships m WHERE m.installation_id = t.installation_id
					AND m.team_id = t.github_id AND m.github_user_id = sqlc.arg(viewer_github_id))
				OR EXISTS (SELECT FROM organization_members o WHERE o.installation_id = t.installation_id
					AND o.github_user_id = sqlc.arg(viewer_github_id) AND o.role = 'admin')))) v), '[]'::jsonb)
	ELSE COALESCE(ss.result -> sqlc.arg(view)::text, '[]'::jsonb)
END::jsonb AS board_rows
FROM score_snapshots ss
JOIN session_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = sqlc.arg(query_key);

-- name: VisibleTeamsDigest :one
SELECT COALESCE(md5(string_agg(t.github_id::text, ',' ORDER BY t.github_id)), '')::text AS digest
FROM teams t
JOIN session_installations ui ON ui.installation_id = t.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE t.installation_id = sqlc.arg(installation_id) AND (t.privacy <> 'secret'
	OR EXISTS (SELECT FROM team_memberships m WHERE m.installation_id = t.installation_id
		AND m.team_id = t.github_id AND m.github_user_id = sqlc.arg(viewer_github_id))
	OR EXISTS (SELECT FROM organization_members o WHERE o.installation_id = t.installation_id
		AND o.github_user_id = sqlc.arg(viewer_github_id) AND o.role = 'admin'));

-- name: SnapshotExists :one
SELECT EXISTS (SELECT FROM score_snapshots ss
	JOIN session_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = sqlc.arg(query_key));

-- name: LoadSnapshotPage :one
WITH snap AS (
	-- Older final boards stored no watermark of their own; the public board of their generation has it.
	SELECT ss.result, ss.provisional, COALESCE(ss.data_as_of, (SELECT p.data_as_of FROM score_snapshots p
		WHERE p.installation_id = ss.installation_id AND p.generation = ss.generation AND p.query_key = 'public')) AS data_as_of
	FROM score_snapshots ss
	JOIN session_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = sqlc.arg(query_key)
), visible_teams AS (
	-- Stored team rows are authorized by GitHub team id; a row without one is not served.
	SELECT to_jsonb(t.github_id) AS team_id FROM teams t
	WHERE t.installation_id = sqlc.arg(installation_id) AND (t.privacy <> 'secret'
		OR EXISTS (SELECT FROM team_memberships m WHERE m.installation_id = t.installation_id
			AND m.team_id = t.github_id AND m.github_user_id = sqlc.arg(viewer_github_id))
		OR EXISTS (SELECT FROM organization_members o WHERE o.installation_id = t.installation_id
			AND o.github_user_id = sqlc.arg(viewer_github_id) AND o.role = 'admin'))
), entries AS (
	SELECT a.value, a.ord FROM snap, jsonb_array_elements(COALESCE(snap.result -> sqlc.arg(view)::text, '[]'::jsonb)) WITH ORDINALITY AS a(value, ord)
	WHERE sqlc.arg(view)::text <> 'teams'
	UNION ALL
	-- Ranks count only the visible teams; equal stored ranks stay equal (1, 1, 3).
	SELECT jsonb_set(t.value, '{rank}', to_jsonb(rank() OVER (ORDER BY (t.value->>'rank')::numeric))), t.ord
	FROM snap, jsonb_array_elements(COALESCE(snap.result->'teams', '[]'::jsonb)) WITH ORDINALITY AS t(value, ord)
	WHERE sqlc.arg(view)::text = 'teams' AND t.value->'teamId' IN (SELECT team_id FROM visible_teams)
), matched AS (
	SELECT r.value, r.ord, count(*) OVER () AS total,
		CASE sqlc.arg(sort)::text
			WHEN 'commits' THEN (r.value->'counts'->>'commits')::numeric
			WHEN 'pull_requests' THEN (r.value->'counts'->>'pullRequests')::numeric
			WHEN 'reviews' THEN (r.value->'counts'->>'reviews')::numeric
			WHEN 'issues' THEN (r.value->'counts'->>'issues')::numeric
			WHEN 'lines' THEN (r.value->>'additions')::numeric + (r.value->>'deletions')::numeric
		END AS sort_num,
		lower(COALESCE(r.value->>'userLogin', r.value->>'repoName', r.value->>'teamName', r.value->>'teamSlug')) AS sort_text
	FROM entries r
	WHERE sqlc.arg(search)::text = '' OR CASE sqlc.arg(view)::text
		WHEN 'contributors' THEN r.value->>'userLogin' ILIKE sqlc.arg(search) ESCAPE '\'
		WHEN 'repositories' THEN r.value->>'repoName' ILIKE sqlc.arg(search) ESCAPE '\'
		ELSE r.value->>'teamName' ILIKE sqlc.arg(search) ESCAPE '\' OR r.value->>'teamSlug' ILIKE sqlc.arg(search) ESCAPE '\' END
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
	ELSE COALESCE((SELECT jsonb_agg(p.value - 'teamId' ORDER BY p.pos)
		FROM (SELECT value, pos FROM ordered ORDER BY pos OFFSET sqlc.arg(page_offset)::bigint LIMIT sqlc.arg(page_limit)::bigint) p), '[]'::jsonb)
	END::jsonb AS board_rows,
	COALESCE(fast.length, (SELECT total FROM matched LIMIT 1), 0)::bigint AS total,
	COALESCE(jsonb_array_length(stored.result->'contributors'), 0)::bigint AS contributors,
	COALESCE(jsonb_array_length(stored.result->'repositories'), 0)::bigint AS repositories,
	(SELECT count(*) FROM jsonb_array_elements(COALESCE(stored.result->'teams', '[]'::jsonb)) AS v(value)
		WHERE v.value->'teamId' IN (SELECT team_id FROM visible_teams))::bigint AS teams,
	snap.provisional, snap.data_as_of
FROM snap
-- Concatenating an empty object returns the stored value decompressed once, for the counts and the page.
CROSS JOIN LATERAL (SELECT snap.result || '{}'::jsonb AS result OFFSET 0) stored
-- The stored contributor and repository boards are in rank order, so a rank page without a search
-- reads its rows by position instead of sorting the whole board.
LEFT JOIN LATERAL (
	SELECT b.length, COALESCE((SELECT jsonb_agg(e.value ORDER BY e.pos) FROM (
		SELECT p.pos, (b.board -> (CASE WHEN sqlc.arg(descending)::boolean THEN b.length - 1 - p.pos ELSE p.pos END)::integer) - 'teamId' AS value
		FROM generate_series(sqlc.arg(page_offset)::bigint, LEAST(sqlc.arg(page_offset)::bigint + sqlc.arg(page_limit)::bigint, b.length) - 1) AS p(pos)
		OFFSET 0) e), '[]'::jsonb) AS board_rows
	FROM (SELECT v.board, jsonb_array_length(v.board)::bigint AS length
		-- The condition stays inside, so a cached generic plan never builds the page for other requests.
		FROM (SELECT COALESCE(stored.result -> sqlc.arg(view)::text, '[]'::jsonb) AS board
			WHERE sqlc.arg(sort)::text = 'rank' AND sqlc.arg(search)::text = '' AND sqlc.arg(view)::text <> 'teams' OFFSET 0) v) b
) fast ON true;

-- name: GetPublicScoringState :one
SELECT COALESCE(pub.generation, 0)::bigint AS scored_generation,
	pub.data_as_of AS public_data_as_of,
	st.data_as_of AS state_data_as_of,
	st.input_provisional,
	(st.scored_generation > 0)::boolean AS state_scored
FROM scoring_state st
LEFT JOIN LATERAL (
	SELECT ss.generation, ss.data_as_of FROM score_snapshots ss
	WHERE ss.installation_id = st.installation_id AND ss.query_key = 'public'
	ORDER BY ss.generation DESC LIMIT 1
) pub ON true
WHERE st.installation_id = sqlc.arg(installation_id)::bigint;

-- name: LoadPublicSnapshotPage :one
WITH snap AS (
	SELECT ss.result FROM score_snapshots ss
	WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = 'public'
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
