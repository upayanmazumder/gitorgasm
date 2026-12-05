package analytics

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics/analyticsdb"
)

var queries = analyticsdb.New()

// RebuildRepositories rebuilds every affected UTC-day bucket from final published events.
// Removing old buckets first accounts for deleted events and events moved to another date.
func RebuildRepositories(ctx context.Context, tx pgx.Tx, installationID int64, repositoryIDs []int64) error {
	if len(repositoryIDs) == 0 {
		return nil
	}
	params := analyticsdb.DeleteRepositoryRollupsParams{InstallationID: installationID, RepositoryIds: repositoryIDs}
	if err := queries.DeleteRepositoryRollups(ctx, tx, params); err != nil {
		return err
	}
	return queries.RebuildRepositoryRollups(ctx, tx, analyticsdb.RebuildRepositoryRollupsParams(params))
}
