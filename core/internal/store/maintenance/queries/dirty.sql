-- name: DirtySourceBacklog :many
-- A global aggregate by bounded state and reason; no installation, repository or scope leaves the query.
-- sqlc types aggregate timestamps as interface{}: min() over no rows is NULL.
SELECT (CASE WHEN d.quarantined_at IS NOT NULL THEN 'quarantined'
             WHEN d.retry_at > statement_timestamp() THEN 'backoff' ELSE 'pending' END)::text AS state,
       (CASE WHEN d.quarantined_at IS NULL THEN ''
             WHEN d.last_error_code = ANY(sqlc.arg(reasons)::text[]) THEN d.last_error_code ELSE 'other' END)::text AS reason,
       count(*)::bigint AS sources,
       min(d.first_requested_at) AS oldest_requested
  FROM contribution_dirty_sources d
  JOIN installations i ON i.github_id = d.installation_id
  JOIN repositories r ON r.github_id = d.repository_id AND r.installation_id = d.installation_id
 WHERE i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
 GROUP BY 1, 2;
