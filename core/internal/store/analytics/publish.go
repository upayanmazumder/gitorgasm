package analytics

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics/analyticsdb"
)

var queries = analyticsdb.New()

// Bucket is the key of one daily rollup row of an installation.
type Bucket struct {
	RepositoryID int64
	UserID       int64
	Day          pgtype.Date
	Kind         string
	IsBot        bool
}

// RecomputeBuckets brings the listed buckets to their events' totals; list the old and the new bucket of each changed event.
func RecomputeBuckets(ctx context.Context, tx pgx.Tx, installationID int64, buckets []Bucket) error {
	if len(buckets) == 0 {
		return nil
	}
	n := len(buckets)
	p := analyticsdb.RecomputeRollupBucketsParams{InstallationID: installationID, RepositoryIds: make([]int64, n),
		UserIds: make([]int64, n), Days: make([]pgtype.Date, n), Kinds: make([]string, n), IsBots: make([]bool, n)}
	for i, b := range buckets {
		p.RepositoryIds[i], p.UserIds[i], p.Days[i], p.Kinds[i], p.IsBots[i] = b.RepositoryID, b.UserID, b.Day, b.Kind, b.IsBot
	}
	return queries.RecomputeRollupBuckets(ctx, tx, p)
}

// ReconcileRepositories brings every bucket of the repositories to their events' totals, writing only buckets that differ.
func ReconcileRepositories(ctx context.Context, tx pgx.Tx, installationID int64, repositoryIDs []int64) error {
	if len(repositoryIDs) == 0 {
		return nil
	}
	return queries.ReconcileRepositoryRollups(ctx, tx, analyticsdb.ReconcileRepositoryRollupsParams{
		InstallationID: installationID, RepositoryIds: repositoryIDs})
}
