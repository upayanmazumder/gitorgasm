package scores

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores/scoresdb"
)

var ErrStaleGeneration = errors.New("scoring generation changed")

// MaxQuerySnapshots bounds cached custom query results per installation.
const MaxQuerySnapshots = 200

type ScoringState struct {
	Generation       int64      `json:"generation"`
	ScoredGeneration int64      `json:"scored_generation"`
	LastIngestedAt   *time.Time `json:"last_ingested_at"`
	LastScoredAt     *time.Time `json:"last_scored_at"`
	IngestionFailed  bool       `json:"ingestion_failed"`
	InputVersion     int16      `json:"input_version"`
	DataAsOf         *time.Time `json:"data_as_of"`
	PendingWork      bool       `json:"pending_work"`
	// QuarantinedSources wait for a new delivery; their data is missing, which IngestionFailed reports.
	QuarantinedSources int64 `json:"quarantined_sources"`
	// DeferredSources back off after failures and keep PendingWork set until NextRetryAt.
	DeferredSources   int64      `json:"deferred_sources"`
	NextRetryAt       *time.Time `json:"next_retry_at"`
	InputProvisional  bool       `json:"-"`
	ProvisionalBucket *time.Time `json:"-"`
}

func GetScoringState(ctx context.Context, q store.DBTX, installationID, userID int64) (ScoringState, error) {
	row, err := queries.GetScoringState(ctx, q, scoresdb.GetScoringStateParams{UserID: userID, InstallationID: installationID})
	return scoringState(scoresdb.GetWorkerScoringStateRow(row), err)
}

// WorkerScoringState reads only the installation bound by the actual worker login.
func WorkerScoringState(ctx context.Context, q store.DBTX, installationID int64) (ScoringState, error) {
	row, err := queries.GetWorkerScoringState(ctx, q, installationID)
	return scoringState(row, err)
}

// WorkerUnpublishedGeneration returns zero unless a final generation needs scoring.
func WorkerUnpublishedGeneration(ctx context.Context, q store.DBTX, installationID int64) (int64, error) {
	return queries.GetUnpublishedGeneration(ctx, q, installationID)
}

func scoringState(row scoresdb.GetWorkerScoringStateRow, err error) (ScoringState, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return ScoringState{}, store.ErrNotFound
	}
	out := ScoringState{
		Generation: row.Generation, ScoredGeneration: row.ScoredGeneration,
		LastIngestedAt: row.LastIngestedAt, LastScoredAt: row.LastScoredAt, IngestionFailed: row.IngestionFailed,
		InputVersion: row.InputVersion, DataAsOf: row.DataAsOf, PendingWork: row.PendingWork,
		QuarantinedSources: row.QuarantinedSources, DeferredSources: row.DeferredSources,
		InputProvisional: row.InputProvisional, ProvisionalBucket: row.ProvisionalBucket,
	}
	// sqlc types a filtered aggregate timestamp as interface{}; pgx yields time.Time or nil.
	if at, ok := row.NextRetryAt.(time.Time); ok {
		at = at.UTC()
		out.NextRetryAt = &at
	}
	return out, err
}

// QuerySnapshot names a custom result stored for a user request.
type QuerySnapshot struct {
	// Key identifies the anchored query within a generation.
	Key string
	// RequestKey identifies the query without its as_of anchor, across generations. Empty for
	// the default board.
	RequestKey string
	DataAsOf   time.Time
}

// StoreSnapshot stores a user request's result for the current generation. A result with a
// request key replaces older results of the same query.
func StoreSnapshot(ctx context.Context, tx pgx.Tx, installationID, generation, userID int64, snap QuerySnapshot, result json.RawMessage) error {
	current, err := queries.LockScoringGeneration(ctx, tx, scoresdb.LockScoringGenerationParams{UserID: userID, InstallationID: installationID})
	if err := storeSnapshot(ctx, tx, current, err, installationID, generation, snap.Key, result, false, &snap.DataAsOf, snap.RequestKey); err != nil {
		return err
	}
	if snap.RequestKey == "" {
		return nil
	}
	return queries.DeleteReplacedQuerySnapshots(ctx, tx, scoresdb.DeleteReplacedQuerySnapshotsParams{
		InstallationID: installationID, RequestKey: snap.RequestKey, Generation: generation})
}

// LastResult is the newest stored result a request can show while new scores are prepared.
type LastResult struct {
	Generation  int64
	Key         string
	Provisional bool
	DataAsOf    time.Time
}

// LastFinalSnapshot returns the newest stored result for requestKey, or for the default board
// when requestKey is empty. found is false when none is stored.
func LastFinalSnapshot(ctx context.Context, q store.DBTX, installationID, userID int64, requestKey string) (last LastResult, found bool, err error) {
	row, err := queries.LastFinalSnapshot(ctx, q, scoresdb.LastFinalSnapshotParams{
		UserID: userID, InstallationID: installationID, RequestKey: requestKey})
	if errors.Is(err, pgx.ErrNoRows) {
		return LastResult{}, false, nil
	}
	if err != nil {
		return LastResult{}, false, err
	}
	return LastResult{Generation: row.Generation, Key: row.QueryKey, Provisional: row.Provisional, DataAsOf: row.DataAsOf}, true, nil
}

// StoreWorkerSnapshot publishes the bound worker's final default board, scored up to asOf, with the same CAS fence.
func StoreWorkerSnapshot(ctx context.Context, tx pgx.Tx, installationID, generation int64, asOf time.Time, result json.RawMessage) error {
	current, err := queries.LockWorkerScoringGeneration(ctx, tx, installationID)
	return storeSnapshot(ctx, tx, current, err, installationID, generation, "default", result, true, &asOf, "")
}

// StoreWorkerPublicSnapshot publishes the generation's public snapshot along with its data_as_of watermark.
func StoreWorkerPublicSnapshot(ctx context.Context, tx pgx.Tx, installationID, generation int64, asOf time.Time, result json.RawMessage) error {
	current, err := queries.LockWorkerScoringGeneration(ctx, tx, installationID)
	return storeSnapshot(ctx, tx, current, err, installationID, generation, "public", result, false, &asOf, "")
}

// WorkerDefaultBoardsUnchanged reports whether result has the same boards as the default
// snapshot members see now. Call it before the new snapshot replaces the older ones.
func WorkerDefaultBoardsUnchanged(ctx context.Context, q store.DBTX, installationID, generation int64, result json.RawMessage) (bool, error) {
	return queries.WorkerDefaultBoardsUnchanged(ctx, q, scoresdb.WorkerDefaultBoardsUnchangedParams{
		InstallationID: installationID, Generation: generation, Result: result})
}

// ReserveWorkerProvisionalScore reserves one calculation slot across worker replicas.
// A nonzero retry delay means the same job can try again in the next slot.
func ReserveWorkerProvisionalScore(ctx context.Context, tx pgx.Tx, installationID int64, bucket, now time.Time) (bool, time.Duration, error) {
	state, err := queries.LockProvisionalScoringState(ctx, tx, installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	newest, claimedUntil := state.ProvisionalBucket, state.ProvisionalClaimedUntil
	slotEnd := queue.ProvisionalScoreBucketEnd(now)
	// The latest due bucket can run while the current one is still collecting.
	if newest == nil || bucket.After(*newest) ||
		(bucket.Before(*newest) && !queue.ProvisionalScoreBucketEnd(bucket).Equal(slotEnd)) {
		return false, 0, nil
	}
	if bucket.After(now) {
		return false, bucket.Sub(now), nil
	}
	if claimedUntil != nil && claimedUntil.After(now) {
		return false, claimedUntil.Sub(now), nil
	}
	err = queries.ClaimProvisionalScoringSlot(ctx, tx, scoresdb.ClaimProvisionalScoringSlotParams{InstallationID: installationID, ClaimedUntil: slotEnd})
	return err == nil, 0, err
}

// ScheduleWorkerProvisionalBucket moves the stored provisional bucket to at least bucket and returns
// it. ok is false when no provisional generation waits to be scored.
func ScheduleWorkerProvisionalBucket(ctx context.Context, tx pgx.Tx, installationID int64, bucket time.Time) (scheduled time.Time, ok bool, err error) {
	scheduled, err = queries.ScheduleProvisionalBucket(ctx, tx, scoresdb.ScheduleProvisionalBucketParams{
		InstallationID: installationID, Bucket: bucket})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return scheduled, err == nil, err
}

// StoreWorkerProvisionalSnapshot may advance the displayed generation without
// waiting for ingestion to stop, but never replaces an equally new or newer result.
func StoreWorkerProvisionalSnapshot(ctx context.Context, tx pgx.Tx, installationID, generation int64, asOf time.Time, result json.RawMessage) error {
	_, err := queries.LockProvisionalEligibleGeneration(ctx, tx, scoresdb.LockProvisionalEligibleGenerationParams{
		InstallationID: installationID, Generation: generation})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleGeneration
	}
	if err != nil {
		return err
	}
	return writeSnapshot(ctx, tx, installationID, generation, "default", result, true, true, &asOf, "")
}

func storeSnapshot(ctx context.Context, tx pgx.Tx, current int64, err error, installationID, generation int64, queryKey string, result json.RawMessage, markScored bool, dataAsOf *time.Time, requestKey string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	if err != nil {
		return err
	}
	if current != generation {
		return ErrStaleGeneration
	}
	return writeSnapshot(ctx, tx, installationID, generation, queryKey, result, markScored, false, dataAsOf, requestKey)
}

func writeSnapshot(ctx context.Context, tx pgx.Tx, installationID, generation int64, queryKey string, result json.RawMessage, markScored, provisional bool, dataAsOf *time.Time, requestKey string) error {
	var request *string
	if requestKey != "" {
		request = &requestKey
	}
	if err := queries.UpsertScoreSnapshot(ctx, tx, scoresdb.UpsertScoreSnapshotParams{
		InstallationID: installationID, Generation: generation, QueryKey: queryKey, Result: result,
		Provisional: provisional, DataAsOf: dataAsOf, RequestKey: request}); err != nil {
		return err
	}
	if markScored {
		if err := queries.MarkGenerationScored(ctx, tx, scoresdb.MarkGenerationScoredParams{InstallationID: installationID, Generation: generation}); err != nil {
			return err
		}
		return queries.DeleteOlderScoreSnapshots(ctx, tx, scoresdb.DeleteOlderScoreSnapshotsParams{
			InstallationID: installationID, Generation: generation, Provisional: provisional})
	}
	return queries.TrimQuerySnapshots(ctx, tx, scoresdb.TrimQuerySnapshotsParams{InstallationID: installationID, Keep: MaxQuerySnapshots})
}

// LoadSnapshot returns a full authorized snapshot, or nil when it does not exist.
func LoadSnapshot(ctx context.Context, q store.DBTX, installationID, generation, userID, viewerGitHubID int64, queryKey string) (json.RawMessage, error) {
	data, err := queries.LoadSnapshot(ctx, q, scoresdb.LoadSnapshotParams{
		UserID: userID, InstallationID: installationID, Generation: generation, QueryKey: queryKey, ViewerGithubID: viewerGitHubID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

// LoadSnapshotBoard returns one complete authorized board, or nil when its snapshot does not exist.
func LoadSnapshotBoard(ctx context.Context, q store.DBTX, installationID, generation, userID, viewerGitHubID int64, queryKey, view string) (json.RawMessage, error) {
	data, err := queries.LoadSnapshotBoard(ctx, q, scoresdb.LoadSnapshotBoardParams{
		UserID: userID, InstallationID: installationID, Generation: generation, QueryKey: queryKey,
		View: view, ViewerGithubID: viewerGitHubID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

// VisibleTeamsDigest identifies which team ids the viewer may see. It changes when a team gains or
// loses secret privacy, or when the viewer's membership or owner role changes, none of which
// advance the scoring state.
func VisibleTeamsDigest(ctx context.Context, q store.DBTX, installationID, userID, viewerGitHubID int64) (string, error) {
	return queries.VisibleTeamsDigest(ctx, q, scoresdb.VisibleTeamsDigestParams{
		UserID: userID, InstallationID: installationID, ViewerGithubID: viewerGitHubID})
}

// SnapshotExists reports whether an authorized snapshot exists without loading it.
func SnapshotExists(ctx context.Context, q store.DBTX, installationID, generation, userID int64, queryKey string) (bool, error) {
	return queries.SnapshotExists(ctx, q, scoresdb.SnapshotExistsParams{
		UserID: userID, InstallationID: installationID, Generation: generation, QueryKey: queryKey})
}

// BoardCounts holds the row count of each board in a snapshot.
type BoardCounts struct {
	Contributors int64 `json:"contributors"`
	Repositories int64 `json:"repositories"`
	Teams        int64 `json:"teams"`
}

// Score board names as stored in snapshot results.
const (
	ViewContributors = "contributors"
	ViewRepositories = "repositories"
	ViewTeams        = "teams"
)

// SnapshotPage is one page of a stored snapshot board.
type SnapshotPage struct {
	Rows        json.RawMessage
	Total       int64
	Counts      BoardCounts
	Provisional bool
	// DataAsOf is the watermark the snapshot was scored up to; nil when it is unknown.
	DataAsOf *time.Time
}

// LoadSnapshotPage returns one page of a snapshot board ordered by sort (rank, name, commits,
// pull_requests, reviews, issues or lines) and direction, filtered by a literal
// case-insensitive substring of its identity, without decoding the snapshot in Go.
// found is false when the authorized snapshot does not exist.
func LoadSnapshotPage(ctx context.Context, q store.DBTX, installationID, generation, userID, viewerGitHubID int64, queryKey, view, search, sort string,
	descending bool, offset, limit int,
) (page SnapshotPage, found bool, err error) {
	if view != ViewContributors && view != ViewRepositories && view != ViewTeams {
		return SnapshotPage{}, false, errors.New("invalid score board view")
	}
	if offset < 0 || limit < 1 || limit > store.MaxPageLimit {
		return SnapshotPage{}, false, store.ErrInvalidPage
	}
	row, err := queries.LoadSnapshotPage(ctx, q, scoresdb.LoadSnapshotPageParams{
		UserID: userID, InstallationID: installationID, Generation: generation, QueryKey: queryKey,
		View: view, Search: store.LikePattern(search), Sort: sort, Descending: descending,
		PageOffset: int64(offset), PageLimit: int64(limit), ViewerGithubID: viewerGitHubID})
	if errors.Is(err, pgx.ErrNoRows) {
		return SnapshotPage{}, false, nil
	}
	if err != nil {
		return SnapshotPage{}, false, err
	}
	return SnapshotPage{
		Rows: row.BoardRows, Total: row.Total, Provisional: row.Provisional, DataAsOf: row.DataAsOf,
		Counts: BoardCounts{Contributors: row.Contributors, Repositories: row.Repositories, Teams: row.Teams},
	}, true, nil
}
