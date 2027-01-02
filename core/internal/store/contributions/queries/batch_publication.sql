-- name: LockFullRun :one
SELECT window_end, full_history, input_version FROM contribution_runs
WHERE id = sqlc.arg(run_id) AND installation_id = sqlc.arg(installation_id) AND source_scope IS NULL AND completed_at IS NULL FOR UPDATE;

-- name: UpsertProvisionalScoringState :exec
INSERT INTO scoring_state (installation_id, generation, data_as_of, input_provisional)
VALUES (sqlc.arg(installation_id), 1, sqlc.arg(data_as_of)::timestamptz, true)
ON CONFLICT (installation_id) DO UPDATE SET generation = scoring_state.generation + 1,
data_as_of = GREATEST(scoring_state.data_as_of, EXCLUDED.data_as_of), input_provisional = true;

-- name: AdvanceProvisionalBucket :execrows
UPDATE scoring_state SET provisional_bucket = sqlc.arg(bucket)::timestamptz WHERE installation_id = sqlc.arg(installation_id)
AND (provisional_bucket IS NULL OR provisional_bucket < sqlc.arg(bucket)::timestamptz);

-- name: ListReadyRepositories :many
SELECT rr.repository_id FROM contribution_run_repositories rr
JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = sqlc.arg(installation_id)
WHERE rr.run_id = sqlc.arg(run_id) AND rr.phase = 'done' AND rr.published_at IS NULL
ORDER BY rr.repository_id LIMIT sqlc.narg(batch_limit)::bigint FOR UPDATE OF rr;

-- name: DeleteReplacedEvents :many
-- Deletes covered events the pass did not return and returns their rollup buckets; InsertStagedEvents updates the rest in place.
-- A full-history replacement keeps kept scopes it did not complete and scopes whose own dirty source is open, as a list omits a moved issue.
DELETE FROM contribution_events e USING contribution_run_repositories rr
WHERE rr.run_id = sqlc.arg(run_id) AND e.installation_id = sqlc.arg(installation_id) AND e.repository_id = rr.repository_id
AND rr.repository_id = ANY(sqlc.arg(repository_ids)::bigint[])
AND ((sqlc.arg(full_history)::boolean AND NOT COALESCE(rr.nested_state->'kept_scopes' @> jsonb_build_array(e.source_scope), false)
      AND NOT EXISTS (SELECT 1 FROM contribution_dirty_sources d WHERE d.installation_id = e.installation_id
          AND d.repository_id = e.repository_id AND d.source_scope = e.source_scope AND d.source_scope <> 'commits')) OR (e.kind = 'commit' AND e.occurred_at >= rr.commits_since AND e.occurred_at < sqlc.arg(until)::timestamptz)
     OR e.source_scope = ANY(rr.completed_scopes) OR e.kind = ANY(rr.completed_kinds))
-- The staged row is kept for InsertStagedEvents, whose staged CTE filters must pass it.
AND NOT EXISTS (SELECT 1 FROM staged_contributions s WHERE s.run_id = rr.run_id AND s.repository_id = e.repository_id AND s.event_id = e.event_id)
RETURNING e.repository_id, e.user_id, (e.occurred_at AT TIME ZONE 'UTC')::date AS day, e.kind, e.is_bot;

-- name: AdvanceIngestState :exec
INSERT INTO repository_ingest_state (repository_id, ingested_until)
SELECT repository_id, sqlc.arg(ingested_until)::timestamptz FROM unnest(sqlc.arg(repository_ids)::bigint[]) AS repo(repository_id)
ON CONFLICT (repository_id) DO UPDATE SET ingested_until = GREATEST(repository_ingest_state.ingested_until, EXCLUDED.ingested_until);

-- name: MarkRepositoriesPublished :exec
-- The joined row sets gitorgasm.kept_scopes before any row is updated; keep_kept_scopes lets only such a publication through.
UPDATE contribution_run_repositories rr SET published_at = clock_timestamp()
FROM (SELECT set_config('gitorgasm.kept_scopes', 'honoured', true) AS kept_scopes) honoured
WHERE rr.run_id = sqlc.arg(run_id) AND rr.repository_id = ANY(sqlc.arg(repository_ids)::bigint[]) AND honoured.kept_scopes = 'honoured';

-- name: DeleteStagedRepositories :exec
DELETE FROM staged_contributions WHERE run_id = sqlc.arg(run_id) AND repository_id = ANY(sqlc.arg(repository_ids)::bigint[]);

-- name: AcknowledgeCoveredQuarantinedSources :exec
-- A published repository of a full pass read each completed scope, each object of a completed kind and each object it
-- staged after its collection began, so a quarantined revision requested before then is covered; a later revision stays.
DELETE FROM contribution_dirty_sources d USING contribution_run_repositories rr, contribution_runs cr
WHERE rr.run_id = sqlc.arg(run_id) AND cr.id = rr.run_id AND cr.installation_id = sqlc.arg(installation_id) AND cr.source_scope IS NULL
AND rr.repository_id = ANY(sqlc.arg(repository_ids)::bigint[]) AND rr.phase = 'done'
AND d.installation_id = sqlc.arg(installation_id) AND d.repository_id = rr.repository_id
AND d.quarantined_at IS NOT NULL
AND (d.source_scope = ANY(rr.completed_scopes) OR split_part(d.source_scope, ':', 1) = ANY(rr.completed_kinds)
     OR EXISTS (SELECT 1 FROM staged_contributions s WHERE s.run_id = rr.run_id AND s.repository_id = d.repository_id
                AND s.source_scope = d.source_scope))
AND d.requested_at < COALESCE(rr.collection_started_at, cr.started_at);
