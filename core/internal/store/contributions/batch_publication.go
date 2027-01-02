package contributions

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions/contributionsdb"
)

type publicationWindow struct {
	until       time.Time
	fullHistory bool
}

func lockFullRun(ctx context.Context, tx pgx.Tx, runID, installationID int64) (publicationWindow, error) {
	var w publicationWindow
	if err := lockInputs(ctx, tx, installationID); err != nil {
		return w, err
	}
	row, err := queries.LockFullRun(ctx, tx, contributionsdb.LockFullRunParams{RunID: runID, InstallationID: installationID})
	if err != nil {
		return w, err
	}
	w = publicationWindow{until: row.WindowEnd, fullHistory: row.FullHistory}
	if int(row.InputVersion) != InputVersion {
		err = ErrIncomplete
	}
	return w, err
}

// PublishContributionBatch publishes up to limit finished repositories before selecting the scoring bucket.
// If a bucket is returned, insert that bucket's provisional score job before committing.
func PublishContributionBatch(ctx context.Context, tx pgx.Tx, runID, installationID int64, nextBucket func() time.Time, limit int) (int, *time.Time, error) {
	window, err := lockFullRun(ctx, tx, runID, installationID)
	if err != nil {
		return 0, nil, err
	}
	published, err := replaceReadyRepositories(ctx, tx, runID, installationID, window, &limit)
	if err != nil || published == 0 {
		return published, nil, err
	}
	if err := queries.UpsertProvisionalScoringState(ctx, tx, contributionsdb.UpsertProvisionalScoringStateParams{
		InstallationID: installationID, DataAsOf: window.until}); err != nil {
		return 0, nil, err
	}
	// A scorer may have read the previous generation while replacement was running.
	// Select only after the generation update holds the scoring row lock.
	bucket := nextBucket()
	affected, err := queries.AdvanceProvisionalBucket(ctx, tx, contributionsdb.AdvanceProvisionalBucketParams{
		Bucket: bucket, InstallationID: installationID})
	if err != nil || affected == 0 {
		return published, nil, err
	}
	return published, &bucket, nil
}

func replaceReadyRepositories(ctx context.Context, tx pgx.Tx, runID, installationID int64, window publicationWindow, limit *int) (int, error) {
	var batchLimit *int64
	if limit != nil {
		n := int64(*limit)
		batchLimit = &n
	}
	repositories, err := queries.ListReadyRepositories(ctx, tx, contributionsdb.ListReadyRepositoriesParams{
		InstallationID: installationID, RunID: runID, BatchLimit: batchLimit})
	if err != nil || len(repositories) == 0 {
		return 0, err
	}
	// Quarantined rows are acknowledged before unseen comments are marked, so an unseen one gets a fresh row and its own read.
	if err := queries.AcknowledgeCoveredQuarantinedSources(ctx, tx, contributionsdb.AcknowledgeCoveredQuarantinedSourcesParams{
		RunID: runID, InstallationID: installationID, RepositoryIds: repositories}); err != nil {
		return 0, err
	}
	retired, err := queries.LockRetiredCommentSources(ctx, tx, contributionsdb.LockRetiredCommentSourcesParams{
		RunID: runID, InstallationID: installationID, RepositoryIds: repositories})
	if err != nil {
		return 0, err
	}
	retiredIssues, err := queries.LockRetiredIssueSources(ctx, tx, contributionsdb.LockRetiredIssueSourcesParams{
		RunID: runID, InstallationID: installationID, RepositoryIds: repositories})
	if err != nil {
		return 0, err
	}
	retiredRepositories, retiredScopes := make([]int64, 0, len(retired)+len(retiredIssues)), make([]string, 0, len(retired)+len(retiredIssues))
	for _, r := range retired {
		retiredRepositories, retiredScopes = append(retiredRepositories, r.RepositoryID), append(retiredScopes, r.SourceScope)
	}
	for _, r := range retiredIssues {
		retiredRepositories, retiredScopes = append(retiredRepositories, r.RepositoryID), append(retiredScopes, r.SourceScope)
	}
	if err := queries.MarkUnseenCommentSources(ctx, tx, contributionsdb.MarkUnseenCommentSourcesParams{
		RunID: runID, InstallationID: installationID, RepositoryIds: repositories}); err != nil {
		return 0, err
	}
	if err := queries.MarkUnseenIssueSources(ctx, tx, contributionsdb.MarkUnseenIssueSourcesParams{
		RunID: runID, InstallationID: installationID, RepositoryIds: repositories, FullHistory: window.fullHistory}); err != nil {
		return 0, err
	}
	deleted, err := queries.DeleteReplacedEvents(ctx, tx, contributionsdb.DeleteReplacedEventsParams{
		RunID: runID, InstallationID: installationID, RepositoryIds: repositories,
		FullHistory: window.fullHistory, Until: window.until,
		RetiredRepositoryIds: retiredRepositories, RetiredScopes: retiredScopes})
	if err != nil {
		return 0, err
	}
	// The locked list also drops the retired rows, so a delivery that waited on the lock starts a new revision.
	if err := queries.DeleteRetiredCommentSources(ctx, tx, contributionsdb.DeleteRetiredCommentSourcesParams{
		InstallationID: installationID, RepositoryIds: retiredRepositories, Scopes: retiredScopes}); err != nil {
		return 0, err
	}
	written, err := insertStaged(ctx, tx, runID, installationID, repositories...)
	if err != nil {
		return 0, err
	}
	if err := queries.AdvanceIngestState(ctx, tx, contributionsdb.AdvanceIngestStateParams{
		IngestedUntil: window.until, RepositoryIds: repositories}); err != nil {
		return 0, err
	}
	if err := refreshRollups(ctx, tx, installationID, repositories, window.fullHistory, append(buckets(deleted), written...)); err != nil {
		return 0, err
	}
	if err := queries.MarkRepositoriesPublished(ctx, tx, contributionsdb.MarkRepositoriesPublishedParams{
		RunID: runID, RepositoryIds: repositories}); err != nil {
		return 0, err
	}
	err = queries.DeleteStagedRepositories(ctx, tx, contributionsdb.DeleteStagedRepositoriesParams{RunID: runID, RepositoryIds: repositories})
	return len(repositories), err
}
