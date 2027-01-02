-- name: MarkDirtySource :execrows
-- A hint is capped five minutes past the database clock (MaxHintLead), so a wrong timestamp cannot hold its source back.
-- The stored hint is capped the same way, since an earlier release kept hints uncapped.
INSERT INTO contribution_dirty_sources
(installation_id, repository_id, source_scope, event_time, is_deleted, full_history)
SELECT i.github_id, r.github_id, sqlc.arg(source_scope)::text, LEAST(sqlc.arg(event_time)::timestamptz, now() + interval '5 minutes'),
sqlc.arg(is_deleted)::boolean, sqlc.arg(full_history)::boolean
FROM installations i JOIN repositories r ON r.installation_id = i.github_id
WHERE i.github_id = sqlc.arg(installation_id) AND r.github_id = sqlc.arg(repository_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
ON CONFLICT (installation_id, repository_id, source_scope) DO UPDATE SET revision = contribution_dirty_sources.revision + 1,
requested_at = now(), event_time = GREATEST(LEAST(contribution_dirty_sources.event_time, now() + interval '5 minutes'), EXCLUDED.event_time),
is_deleted = CASE WHEN EXCLUDED.event_time >= LEAST(contribution_dirty_sources.event_time, now() + interval '5 minutes')
	THEN EXCLUDED.is_deleted ELSE contribution_dirty_sources.is_deleted END,
full_history = contribution_dirty_sources.full_history OR EXCLUDED.full_history;

-- name: EnsureDirtySourcePending :exec
-- Queues a source that a full pass could not read, keeping the failure state of one already pending.
INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, event_time)
SELECT i.github_id, r.github_id, sqlc.arg(source_scope)::text, now()
FROM installations i JOIN repositories r ON r.installation_id = i.github_id
WHERE i.github_id = sqlc.arg(installation_id) AND r.github_id = sqlc.arg(repository_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
ON CONFLICT (installation_id, repository_id, source_scope) DO NOTHING;

-- name: GetDirtyRepository :one
SELECT r.github_id, r.name, r.full_name, r.description, r.private, r.fork, r.archived,
r.visibility, r.default_branch, r.language, r.stargazers, r.pushed_at, r.synced_at
FROM repositories r JOIN installations i ON i.github_id = r.installation_id
WHERE r.installation_id = sqlc.arg(installation_id) AND r.github_id = sqlc.arg(repository_id)::bigint AND r.deleted_at IS NULL AND i.deleted_at IS NULL AND i.suspended_at IS NULL;

-- name: DeleteStaleDirtyRuns :exec
DELETE FROM contribution_runs cr WHERE cr.installation_id = sqlc.arg(installation_id) AND cr.source_scope IS NOT NULL
AND cr.completed_at IS NULL AND (cr.input_version <> sqlc.arg(input_version)::smallint OR cr.started_at < sqlc.arg(resume_cutoff)::timestamptz
OR EXISTS (SELECT 1 FROM repositories r WHERE r.github_id = cr.source_repository_id AND r.installation_id = sqlc.arg(installation_id) AND r.deleted_at IS NOT NULL)
OR NOT EXISTS (SELECT 1 FROM contribution_dirty_sources d WHERE d.installation_id = cr.installation_id
	AND d.repository_id = cr.source_repository_id AND d.source_scope = cr.source_scope AND d.quarantined_at IS NULL)
OR EXISTS (SELECT 1 FROM contribution_runs f WHERE f.installation_id = cr.installation_id AND f.source_scope IS NULL AND f.id > cr.id));

-- name: DeleteDirtySourcesOfDeletedRepositories :exec
DELETE FROM contribution_dirty_sources d USING repositories r
WHERE d.installation_id = sqlc.arg(installation_id) AND r.installation_id = sqlc.arg(installation_id) AND d.repository_id = r.github_id AND r.deleted_at IS NOT NULL;

-- name: ClaimOpenDirtyRun :one
SELECT cr.id, cr.source_repository_id, cr.source_scope, cr.dirty_revision, cr.source_deleted, cr.full_history, cr.window_end
FROM contribution_runs cr JOIN installations i ON i.github_id = cr.installation_id
WHERE cr.installation_id = sqlc.arg(installation_id) AND cr.source_scope IS NOT NULL AND cr.completed_at IS NULL
AND i.deleted_at IS NULL AND i.suspended_at IS NULL ORDER BY cr.id LIMIT 1 FOR UPDATE OF cr;

-- name: ClaimNextDirtySource :one
SELECT d.repository_id, d.source_scope, d.revision, d.is_deleted, d.full_history, d.event_time
FROM contribution_dirty_sources d JOIN installations i ON i.github_id = d.installation_id
JOIN repositories r ON r.github_id = d.repository_id AND r.installation_id = d.installation_id
WHERE d.installation_id = sqlc.arg(installation_id) AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
AND d.quarantined_at IS NULL AND (d.retry_at IS NULL OR d.retry_at <= now())
-- A hint at or after the window end cannot be covered by it, so the source waits for a later window.
-- Writes cap a hint at five minutes, so one ten minutes or more ahead (UncappedHintLead) was stored by an earlier
-- release from a wrong clock, not a pending change, and is claimed now.
AND (d.event_time < sqlc.arg(window_end)::timestamptz OR d.event_time >= sqlc.arg(window_end)::timestamptz + interval '10 minutes')
-- The first request orders the queue: a re-mark moves requested_at, so a busy source would otherwise never get its turn.
ORDER BY d.first_requested_at, d.repository_id, d.source_scope LIMIT 1 FOR UPDATE OF d;

-- name: InsertDirtyRun :one
INSERT INTO contribution_runs
(installation_id, window_end, input_version, full_history, source_repository_id, source_scope, dirty_revision, source_deleted)
VALUES (sqlc.arg(installation_id), sqlc.arg(window_end)::timestamptz, sqlc.arg(input_version)::smallint, sqlc.arg(full_history),
sqlc.arg(source_repository_id)::bigint, sqlc.arg(source_scope)::text, sqlc.arg(dirty_revision)::bigint, sqlc.arg(source_deleted)) RETURNING id;

-- name: LockDirtyRunForPublish :one
SELECT cr.window_end, rr.commits_since, cr.full_history, rr.completed_scopes FROM contribution_runs cr
JOIN contribution_run_repositories rr ON rr.run_id = cr.id AND rr.repository_id = cr.source_repository_id
JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
JOIN installations i ON i.github_id = cr.installation_id
WHERE cr.id = sqlc.arg(run_id) AND cr.installation_id = sqlc.arg(installation_id) AND cr.source_repository_id = sqlc.arg(repository_id)::bigint AND cr.source_scope = sqlc.arg(source_scope)::text
AND cr.dirty_revision = sqlc.arg(revision)::bigint AND cr.completed_at IS NULL AND cr.input_version = sqlc.arg(input_version)::smallint AND rr.phase = 'done'
AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL FOR UPDATE OF cr;

-- name: DeleteSourceEvents :many
-- Deletes covered events the run did not stage and returns their rollup buckets; InsertStagedEvents updates the rest in place.
-- retired_scope is another scope of the same object that publication replaces with none, or ''.
DELETE FROM contribution_events WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id)::bigint
AND ((source_scope = sqlc.arg(source_scope)::text AND sqlc.arg(source_scope)::text <> 'commits') OR (sqlc.arg(source_scope)::text = 'commits' AND kind = 'commit'
AND (sqlc.arg(full_history)::boolean OR (occurred_at >= sqlc.arg(since)::timestamptz AND occurred_at < sqlc.arg(until)::timestamptz)))
OR (sqlc.arg(retired_scope)::text <> '' AND source_scope = sqlc.arg(retired_scope)::text))
-- The staged row is kept for InsertStagedEvents, whose staged CTE filters must pass it.
AND NOT EXISTS (SELECT 1 FROM staged_contributions s WHERE s.run_id = sqlc.arg(run_id)
	AND s.repository_id = contribution_events.repository_id AND s.event_id = contribution_events.event_id)
RETURNING repository_id, user_id, (occurred_at AT TIME ZONE 'UTC')::date AS day, kind, is_bot;

-- name: AdvanceScoringGeneration :one
INSERT INTO scoring_state (installation_id, generation, data_as_of) VALUES (sqlc.arg(installation_id), 1, sqlc.arg(data_as_of)::timestamptz)
ON CONFLICT (installation_id) DO UPDATE SET generation = scoring_state.generation + 1,
data_as_of = GREATEST(scoring_state.data_as_of, EXCLUDED.data_as_of) RETURNING generation;

-- name: AcknowledgeDirtySource :execrows
DELETE FROM contribution_dirty_sources WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id)::bigint
AND source_scope = sqlc.arg(source_scope)::text AND revision = sqlc.arg(revision)::bigint;

-- name: AdvanceDirtySourceFirstRequest :exec
-- A newer revision waits only for deliveries after the published run was claimed, so its age starts there.
UPDATE contribution_dirty_sources d SET first_requested_at = GREATEST(d.first_requested_at, cr.started_at)
FROM contribution_runs cr
WHERE cr.id = sqlc.arg(run_id) AND cr.installation_id = d.installation_id AND cr.source_repository_id = d.repository_id
AND cr.source_scope = d.source_scope AND d.installation_id = sqlc.arg(installation_id) AND d.repository_id = sqlc.arg(repository_id)::bigint
AND d.source_scope = sqlc.arg(source_scope)::text AND d.revision > sqlc.arg(revision)::bigint;

-- name: DeleteUnpublishedDirtyRun :execrows
DELETE FROM contribution_runs WHERE id = sqlc.arg(run_id) AND installation_id = sqlc.arg(installation_id)
AND source_repository_id = sqlc.arg(repository_id)::bigint AND source_scope = sqlc.arg(source_scope)::text AND dirty_revision = sqlc.arg(revision)::bigint AND completed_at IS NULL;

-- name: LockDirtySourceRevision :one
SELECT event_time, requested_at, first_requested_at FROM contribution_dirty_sources
WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id)::bigint
AND source_scope = sqlc.arg(source_scope)::text AND revision = sqlc.arg(revision)::bigint FOR UPDATE;

-- name: EnsureDirtySourceCovers :exec
-- A quarantined target has no runnable wake, so this hint revives it as a new revision; the reset trigger clears its failure state.
-- The older queue age always carries over; the revision only moves when the target does not already cover the hint.
INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, requested_at, first_requested_at, event_time)
SELECT i.github_id, r.github_id, sqlc.arg(source_scope)::text, sqlc.arg(requested_at)::timestamptz, sqlc.arg(first_requested_at)::timestamptz, sqlc.arg(event_time)::timestamptz
FROM installations i JOIN repositories r ON r.installation_id = i.github_id
WHERE i.github_id = sqlc.arg(installation_id) AND r.github_id = sqlc.arg(repository_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
ON CONFLICT (installation_id, repository_id, source_scope) DO UPDATE SET revision = CASE
	WHEN contribution_dirty_sources.event_time < EXCLUDED.event_time OR contribution_dirty_sources.quarantined_at IS NOT NULL
	THEN contribution_dirty_sources.revision + 1 ELSE contribution_dirty_sources.revision END,
event_time = GREATEST(contribution_dirty_sources.event_time, EXCLUDED.event_time),
first_requested_at = LEAST(contribution_dirty_sources.first_requested_at, EXCLUDED.first_requested_at);

-- name: DirtySourceCovers :one
-- Only a runnable row covers a hint: a quarantined one waits for a delivery that may never come.
SELECT EXISTS (SELECT 1 FROM contribution_dirty_sources WHERE installation_id = sqlc.arg(installation_id)
AND repository_id = sqlc.arg(repository_id)::bigint AND source_scope = sqlc.arg(source_scope)::text
AND event_time >= sqlc.arg(event_time)::timestamptz AND quarantined_at IS NULL)::boolean;

-- name: FailDirtySource :one
-- Backoff: 1 minute, doubling for each of eight failures, then daily; a quarantine waits for a new revision.
-- An object that stays missing, of unverified ownership or moved to a place GitHub does not show keeps its events,
-- so after 14 failures it is read weekly.
-- restart counts the first backoff after failed attempts that kept the run, so those attempts set no exponent.
-- A first github_not_found restarts the count the same way: publication retires an issue only after two of them,
-- and earlier failures of another kind must not stand in for the second.
-- hold retries after exactly one hour, for an answer that counts only if a read an hour later repeats it.
UPDATE contribution_dirty_sources SET attempts = CASE WHEN sqlc.arg(restart)::boolean
	OR (sqlc.arg(code)::text = 'github_not_found' AND last_error_code IS DISTINCT FROM 'github_not_found') THEN 1 ELSE attempts + 1 END,
last_attempt_at = now(), last_error_code = sqlc.arg(code)::text,
retry_at = CASE WHEN sqlc.arg(quarantine)::boolean THEN NULL
	WHEN sqlc.arg(hold)::boolean THEN now() + interval '1 hour'
	WHEN sqlc.arg(restart)::boolean
		OR (sqlc.arg(code)::text = 'github_not_found' AND last_error_code IS DISTINCT FROM 'github_not_found') THEN now() + interval '1 minute'
	WHEN attempts + 1 > 14 AND sqlc.arg(code)::text IN (
		'github_not_found', 'comment_parent_unverified', 'issue_repository_unverified', 'issues_disabled',
		'unverified_redirect', 'redirect_target_unavailable', 'moved_outside_installation')
		THEN now() + interval '7 days'
	WHEN attempts + 1 > 8 THEN now() + interval '1 day'
	ELSE now() + LEAST(interval '1 minute' * power(2, LEAST(attempts, 16)), interval '6 hours') END,
quarantined_at = CASE WHEN sqlc.arg(quarantine)::boolean THEN now() END
WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id)::bigint
AND source_scope = sqlc.arg(source_scope)::text AND revision = sqlc.arg(revision)::bigint
RETURNING retry_at;

-- name: DirtySourceHeldAnHour :one
-- The claimed revision last failed with code at least an hour ago by the database clock, with no failure since.
SELECT EXISTS (SELECT 1 FROM contribution_dirty_sources
WHERE installation_id = sqlc.arg(installation_id) AND repository_id = sqlc.arg(repository_id)::bigint
AND source_scope = sqlc.arg(source_scope)::text AND revision = sqlc.arg(revision)::bigint AND quarantined_at IS NULL
AND last_error_code = sqlc.arg(code)::text AND last_attempt_at <= statement_timestamp() - interval '1 hour')::boolean;

-- name: NoteDirtySourceAttempt :one
-- Only the claimed revision whose exact unpublished run still exists is counted.
UPDATE contribution_dirty_sources d SET attempts = d.attempts + 1, last_attempt_at = now(), last_error_code = sqlc.arg(code)::text
WHERE d.installation_id = sqlc.arg(installation_id) AND d.repository_id = sqlc.arg(repository_id)::bigint
AND d.source_scope = sqlc.arg(source_scope)::text AND d.revision = sqlc.arg(revision)::bigint
AND EXISTS (SELECT 1 FROM contribution_runs cr WHERE cr.id = sqlc.arg(run_id) AND cr.installation_id = d.installation_id
	AND cr.source_repository_id = d.repository_id AND cr.source_scope = d.source_scope AND cr.dirty_revision = d.revision AND cr.completed_at IS NULL)
RETURNING d.attempts;

-- name: NextDirtyRetry :one
-- A retry that fell due after the drain's last claim still counts, so no backed-off source is left without a wake.
-- A hint that waits for a later window (less than UncappedHintLead ahead) wakes one second after it, by the database clock.
SELECT GREATEST(d.retry_at, CASE WHEN d.event_time >= sqlc.arg(window_end)::timestamptz
	AND d.event_time < sqlc.arg(window_end)::timestamptz + interval '10 minutes'
	THEN now() + (d.event_time - sqlc.arg(window_end)::timestamptz) + interval '1 second' END)::timestamptz AS wake_at
FROM contribution_dirty_sources d
JOIN installations i ON i.github_id = d.installation_id AND i.deleted_at IS NULL AND i.suspended_at IS NULL
JOIN repositories r ON r.github_id = d.repository_id AND r.installation_id = d.installation_id AND r.deleted_at IS NULL
WHERE d.installation_id = sqlc.arg(installation_id) AND d.quarantined_at IS NULL
AND (d.retry_at IS NOT NULL OR (d.event_time >= sqlc.arg(window_end)::timestamptz
	AND d.event_time < sqlc.arg(window_end)::timestamptz + interval '10 minutes'))
ORDER BY wake_at LIMIT 1;
