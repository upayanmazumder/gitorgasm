-- name: PublicSnapshotActivity :one
-- The activity summary stored with a generation's public board; NULL for a board stored without one.
SELECT (ss.result -> 'activity')::jsonb AS activity FROM score_snapshots ss
WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = 'public';
