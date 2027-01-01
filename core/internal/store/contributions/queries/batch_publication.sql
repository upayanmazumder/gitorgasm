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

-- name: DeleteReplacedEvents :exec
-- A full-history replacement keeps kept scopes it did not complete and scopes whose own dirty source is open, as a list omits a moved issue.
DELETE FROM contribution_events e USING contribution_run_repositories rr
WHERE rr.run_id = sqlc.arg(run_id) AND e.installation_id = sqlc.arg(installation_id) AND e.repository_id = rr.repository_id
AND rr.repository_id = ANY(sqlc.arg(repository_ids)::bigint[])
AND ((sqlc.arg(full_history)::boolean AND NOT COALESCE(rr.nested_state->'kept_scopes' @> jsonb_build_array(e.source_scope), false)
      AND NOT EXISTS (SELECT 1 FROM contribution_dirty_sources d WHERE d.installation_id = e.installation_id
          AND d.repository_id = e.repository_id AND d.source_scope = e.source_scope AND d.source_scope <> 'commits')) OR (e.kind = 'commit' AND e.occurred_at >= rr.commits_since AND e.occurred_at < sqlc.arg(until)::timestamptz)
     OR e.source_scope = ANY(rr.completed_scopes) OR e.kind = ANY(rr.completed_kinds));

-- name: AdvanceIngestState :exec
INSERT INTO repository_ingest_state (repository_id, ingested_until)
SELECT repository_id, sqlc.arg(ingested_until)::timestamptz FROM unnest(sqlc.arg(repository_ids)::bigint[]) AS repo(repository_id)
ON CONFLICT (repository_id) DO UPDATE SET ingested_until = GREATEST(repository_ingest_state.ingested_until, EXCLUDED.ingested_until);

-- name: MarkRepositoriesPublished :exec
UPDATE contribution_run_repositories SET published_at = clock_timestamp()
WHERE run_id = sqlc.arg(run_id) AND repository_id = ANY(sqlc.arg(repository_ids)::bigint[]);

-- name: DeleteStagedRepositories :exec
DELETE FROM staged_contributions WHERE run_id = sqlc.arg(run_id) AND repository_id = ANY(sqlc.arg(repository_ids)::bigint[]);
