-- name: DeleteStaleRuns :exec
DELETE FROM contribution_runs WHERE installation_id = sqlc.arg(installation_id)
AND ((completed_at IS NULL AND (input_version <> sqlc.arg(input_version)::smallint OR started_at < sqlc.arg(resume_cutoff)::timestamptz)) OR started_at < sqlc.arg(retention_cutoff)::timestamptz);

-- name: GetOpenFullRun :one
SELECT id, installation_id, window_end, input_version, full_history FROM contribution_runs
WHERE installation_id = sqlc.arg(installation_id) AND completed_at IS NULL AND source_scope IS NULL ORDER BY id DESC LIMIT 1;

-- name: BeginRun :one
INSERT INTO contribution_runs (installation_id, window_end, input_version, full_history)
SELECT sqlc.arg(installation_id)::bigint, sqlc.arg(window_end)::timestamptz, sqlc.arg(input_version)::smallint,
COALESCE((SELECT input_version FROM scoring_state WHERE installation_id = sqlc.arg(installation_id)), 0) < sqlc.arg(input_version)::smallint
RETURNING id, full_history;

-- name: LastFullCollection :one
-- The latest finished full pass, whatever its coverage. Scoped and unfinished passes do not count.
SELECT window_end, input_version FROM contribution_runs
WHERE installation_id = sqlc.arg(installation_id) AND source_scope IS NULL AND completed_at IS NOT NULL
ORDER BY window_end DESC LIMIT 1;

-- name: GetIngestionInputVersion :one
SELECT COALESCE((SELECT input_version FROM scoring_state WHERE installation_id = sqlc.arg(installation_id)), 0)::smallint AS input_version;

-- name: ClaimRunRepository :one
WITH claimed AS (
  INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase)
  SELECT cr.id, r.github_id,
         LEAST(GREATEST(CASE WHEN cr.full_history THEN sqlc.arg(history_start)::timestamptz ELSE LEAST(COALESCE(s.ingested_until - make_interval(secs => sqlc.arg(commit_lookback_secs)::double precision), sqlc.arg(history_start)::timestamptz), sqlc.arg(window_cap)::timestamptz) END,
                        GREATEST(sqlc.arg(history_start)::timestamptz, CASE WHEN r.fork THEN r.github_created_at END)), sqlc.arg(window_cap)::timestamptz),
         LEAST(GREATEST(CASE WHEN cr.full_history OR cr.source_scope IS NOT NULL THEN sqlc.arg(history_start)::timestamptz ELSE LEAST(COALESCE(s.ingested_until - make_interval(secs => sqlc.arg(activity_lookback_secs)::double precision), sqlc.arg(history_start)::timestamptz), sqlc.arg(window_cap)::timestamptz) END,
                        GREATEST(sqlc.arg(history_start)::timestamptz, CASE WHEN r.fork THEN r.github_created_at END)), sqlc.arg(window_cap)::timestamptz),
         'commits'
    FROM contribution_runs cr JOIN repositories r ON r.installation_id = cr.installation_id AND r.github_id = sqlc.arg(repository_id)
    LEFT JOIN repository_ingest_state s ON s.repository_id = r.github_id
   WHERE cr.id = sqlc.arg(run_id) AND cr.installation_id = sqlc.arg(installation_id) AND cr.completed_at IS NULL
     AND (cr.source_repository_id IS NULL OR cr.source_repository_id = r.github_id)
  ON CONFLICT (run_id, repository_id) DO NOTHING
  RETURNING repository_id, commits_since, activity_since, phase, next_url, item_id, nested_step, nested_url, nested_state
), progress AS (
  SELECT * FROM claimed
  UNION ALL
  SELECT rr.repository_id, rr.commits_since, rr.activity_since, rr.phase, rr.next_url, rr.item_id, rr.nested_step, rr.nested_url, rr.nested_state
    FROM contribution_run_repositories rr JOIN contribution_runs cr ON cr.id = rr.run_id
   WHERE rr.run_id = sqlc.arg(run_id) AND rr.repository_id = sqlc.arg(repository_id) AND cr.installation_id = sqlc.arg(installation_id)
  LIMIT 1
)
SELECT p.commits_since, p.activity_since, p.phase, p.next_url, p.item_id, p.nested_step, p.nested_url, p.nested_state,
       GREATEST(sqlc.arg(history_start)::timestamptz, CASE WHEN r.fork THEN r.github_created_at END)::timestamptz AS history_floor,
       (r.fork AND COALESCE(r.parent_full_name, '') <> '' AND COALESCE(r.parent_default_branch, '') <> '' AND r.default_branch IS NOT NULL)::boolean AS fork_compare,
       -- A named parent without a branch is one the installation cannot read; see SetRepositoryParent.
       (r.fork AND COALESCE(r.parent_full_name, '') <> '' AND COALESCE(r.parent_default_branch, '') = '' AND r.default_branch IS NOT NULL)::boolean AS fork_own_commits,
       COALESCE(r.parent_full_name, '')::text AS parent_full_name, COALESCE(r.parent_default_branch, '')::text AS parent_default_branch,
       COALESCE(r.default_branch, '')::text AS default_branch,
       split_part(r.full_name, '/', 1)::text AS owner_key
  FROM progress p JOIN repositories r ON r.github_id = p.repository_id AND r.installation_id = sqlc.arg(installation_id);

-- name: LockRunRepository :one
SELECT cr.installation_id FROM contribution_runs cr
JOIN contribution_run_repositories rr ON rr.run_id = cr.id
JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
WHERE cr.id = sqlc.arg(run_id) AND rr.repository_id = sqlc.arg(repository_id) AND cr.completed_at IS NULL FOR UPDATE OF rr;

-- name: SaveRunRepositoryProgress :exec
-- kept_scopes lives beside the pass's own nested state and accumulates until the repository's run is reset.
-- unlisted_issues, the issues the run's complete inventory did not list, is kept the same way until publication reads it.
UPDATE contribution_run_repositories SET phase = sqlc.arg(phase)::text, next_url = sqlc.arg(next_url)::text,
item_id = sqlc.arg(item_id)::text, nested_step = sqlc.arg(nested_step)::text, nested_url = sqlc.arg(nested_url)::text,
nested_state = (sqlc.arg(nested_state)::jsonb - 'kept_scopes' - 'unlisted_issues') || CASE WHEN nested_state->'kept_scopes' IS NULL AND COALESCE(cardinality(sqlc.arg(kept_scopes)::text[]), 0) = 0 THEN '{}'::jsonb
	ELSE jsonb_build_object('kept_scopes', to_jsonb(ARRAY(SELECT DISTINCT scope FROM unnest(ARRAY(SELECT jsonb_array_elements_text(nested_state->'kept_scopes')) || sqlc.arg(kept_scopes)::text[]) scope ORDER BY scope))) END
	|| CASE WHEN COALESCE(cardinality(sqlc.arg(unlisted_issues)::text[]), 0) > 0
		THEN jsonb_build_object('unlisted_issues', to_jsonb(ARRAY(SELECT DISTINCT scope FROM unnest(sqlc.arg(unlisted_issues)::text[]) scope ORDER BY scope)))
	WHEN jsonb_typeof(nested_state->'unlisted_issues') = 'array' THEN jsonb_build_object('unlisted_issues', nested_state->'unlisted_issues')
	ELSE '{}'::jsonb END,
completed_scopes = ARRAY(SELECT DISTINCT scope FROM unnest(completed_scopes || sqlc.arg(completed_scopes)::text[]) scope ORDER BY scope),
completed_kinds = ARRAY(SELECT DISTINCT kind FROM unnest(completed_kinds || sqlc.arg(completed_kinds)::text[]) kind ORDER BY kind)
WHERE run_id = sqlc.arg(run_id) AND repository_id = sqlc.arg(repository_id);

-- name: GetCommitDetails :many
SELECT sha, additions, deletions FROM contribution_commit_details
WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id) AND sha = ANY(sqlc.arg(shas)::text[]);

-- name: ResetRunRepository :exec
UPDATE contribution_run_repositories SET phase = 'skipped', next_url = '',
item_id = '', nested_step = '', nested_url = '', nested_state = '{}', completed_scopes = '{}', completed_kinds = '{}'
WHERE run_id = sqlc.arg(run_id) AND repository_id = sqlc.arg(repository_id);

-- name: DeleteStagedRepository :exec
DELETE FROM staged_contributions WHERE run_id = sqlc.arg(run_id) AND repository_id = sqlc.arg(repository_id);

-- name: DeleteStagedCommits :exec
DELETE FROM staged_contributions WHERE run_id = sqlc.arg(run_id) AND repository_id = sqlc.arg(repository_id) AND kind = 'commit';

-- name: GetPendingRunKind :one
SELECT (CASE WHEN cr.source_scope IS NULL THEN 'full' ELSE 'scoped' END)::text AS kind
FROM contribution_runs cr
WHERE cr.installation_id = sqlc.arg(installation_id) AND cr.input_version = sqlc.arg(input_version)::smallint
  AND cr.completed_at IS NULL AND cr.started_at >= sqlc.arg(resume_cutoff)::timestamptz
  AND (cr.source_repository_id IS NULL OR EXISTS (
      SELECT 1 FROM repositories r
      WHERE r.github_id = cr.source_repository_id AND r.installation_id = cr.installation_id AND r.deleted_at IS NULL))
  -- A scoped attempt older than any full run never resumes; the full pass discards it.
  AND (cr.source_scope IS NULL OR NOT EXISTS (
      SELECT 1 FROM contribution_runs f
      WHERE f.installation_id = cr.installation_id AND f.source_scope IS NULL AND f.id > cr.id))
ORDER BY cr.id LIMIT 1;

-- name: ReopenUnlistedQuarantinedSources :exec
-- A quarantined source that a complete listing did not find waits for a delivery that may never come, so a new revision
-- reads it once more; a row quarantined after this repository's collection began is not reopened by the same listing.
UPDATE contribution_dirty_sources d SET revision = d.revision + 1, requested_at = now()
FROM contribution_runs cr
JOIN contribution_run_repositories rr ON rr.run_id = cr.id AND rr.repository_id = sqlc.arg(repository_id)::bigint
WHERE cr.id = sqlc.arg(run_id) AND cr.completed_at IS NULL AND d.installation_id = cr.installation_id
AND d.repository_id = rr.repository_id AND d.source_scope = ANY(sqlc.arg(scopes)::text[])
AND d.quarantined_at IS NOT NULL AND d.quarantined_at < COALESCE(rr.collection_started_at, cr.started_at);

-- name: MarkRevalidatedSources :exec
-- Stored sources a full pass could not find are read on their own before anything is retired.
INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, event_time)
SELECT cr.installation_id, r.github_id, scope, cr.window_end
FROM contribution_runs cr
JOIN installations i ON i.github_id = cr.installation_id AND i.deleted_at IS NULL AND i.suspended_at IS NULL
JOIN repositories r ON r.installation_id = cr.installation_id AND r.github_id = sqlc.arg(repository_id)::bigint AND r.deleted_at IS NULL
CROSS JOIN unnest(sqlc.arg(scopes)::text[]) AS scope
WHERE cr.id = sqlc.arg(run_id) AND cr.completed_at IS NULL AND scope ~ '^(pull|issue|comment|review_comment):[1-9][0-9]*$'
ON CONFLICT (installation_id, repository_id, source_scope) DO NOTHING;

-- name: ListStoredIssueNumbers :many
SELECT DISTINCT substr(source_scope, 7)::bigint AS number FROM contribution_events
WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id)::bigint
AND kind IN ('issue_open', 'issue_close') AND source_scope ~ '^issue:[1-9][0-9]*$' ORDER BY number;

-- name: AbandonScopedRuns :exec
-- Unpublished scoped attempts only; their dirty revisions stay pending.
DELETE FROM contribution_runs WHERE installation_id = sqlc.arg(installation_id) AND source_scope IS NOT NULL AND completed_at IS NULL;

-- name: HasStagedRepositoryEvents :one
SELECT EXISTS (SELECT FROM staged_contributions WHERE run_id = sqlc.arg(run_id) AND repository_id = sqlc.arg(repository_id))::boolean;
