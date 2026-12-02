package analytics

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// RebuildRepositories rebuilds every affected UTC-day bucket from final published events.
// Removing old buckets first accounts for deleted events and events moved to another date.
func RebuildRepositories(ctx context.Context, tx pgx.Tx, installationID int64, repositoryIDs []int64) error {
	if len(repositoryIDs) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM contribution_daily_rollups
		WHERE installation_id = $1 AND repository_id = ANY($2::bigint[])`, installationID, repositoryIDs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO contribution_daily_rollups
		(installation_id, repository_id, user_id, day, kind, is_bot, event_count, additions, deletions)
		SELECT e.installation_id, e.repository_id, e.user_id, (e.occurred_at AT TIME ZONE 'UTC')::date,
		       e.kind, e.is_bot, count(*),
		       COALESCE(sum((e.metadata->>'additions')::bigint), 0),
		       COALESCE(sum((e.metadata->>'deletions')::bigint), 0)
		  FROM contribution_events e JOIN repositories r
		    ON r.github_id = e.repository_id AND r.installation_id = e.installation_id
		 WHERE e.installation_id = $1 AND e.repository_id = ANY($2::bigint[])
		 GROUP BY e.installation_id, e.repository_id, e.user_id, (e.occurred_at AT TIME ZONE 'UTC')::date, e.kind, e.is_bot`,
		installationID, repositoryIDs)
	return err
}
