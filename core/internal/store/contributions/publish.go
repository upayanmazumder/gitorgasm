package contributions

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions/contributionsdb"
)

const publishStatementTimeout = "10min"

var ErrIncomplete = errors.New("contribution run is incomplete")

var queries = contributionsdb.New()

func lockInputs(ctx context.Context, tx pgx.Tx, installationID int64) error {
	if err := store.LockScoringInput(ctx, tx, installationID); err != nil {
		return err
	}
	// sqlc cannot express: SET LOCAL takes a literal, not a bind parameter.
	_, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '`+publishStatementTimeout+`'`)
	return err
}

// PublishContributionRun closes the full pass and advances one final scoring generation.
func PublishContributionRun(ctx context.Context, tx pgx.Tx, runID, installationID int64) (int64, error) {
	window, err := lockFullRun(ctx, tx, runID, installationID)
	if err != nil {
		return 0, err
	}
	unfinished, err := queries.HasUnfinishedRepositories(ctx, tx, runID)
	if err != nil {
		return 0, err
	}
	if unfinished {
		return 0, ErrIncomplete
	}
	complete, err := queries.IsRunCoverageComplete(ctx, tx, contributionsdb.IsRunCoverageCompleteParams{RunID: runID, InstallationID: installationID})
	if err != nil {
		return 0, err
	}
	if _, err := replaceReadyRepositories(ctx, tx, runID, installationID, window, nil); err != nil {
		return 0, err
	}
	generation, err := queries.UpsertFinalScoringState(ctx, tx, contributionsdb.UpsertFinalScoringStateParams{
		InstallationID: installationID, Complete: complete, DataAsOf: window.until, InputVersion: InputVersion})
	if err != nil {
		return 0, err
	}
	err = queries.FinalizeRun(ctx, tx, contributionsdb.FinalizeRunParams{RunID: runID, InstallationID: installationID})
	return generation, err
}

func insertStaged(ctx context.Context, tx pgx.Tx, runID, installationID int64, repositoryIDs ...int64) error {
	return queries.InsertStagedEvents(ctx, tx, contributionsdb.InsertStagedEventsParams{
		InstallationID: installationID, RunID: runID, RepositoryIds: repositoryIDs})
}

func finishRun(ctx context.Context, tx pgx.Tx, runID, installationID int64) error {
	if err := queries.CompleteRun(ctx, tx, contributionsdb.CompleteRunParams{RunID: runID, InstallationID: installationID}); err != nil {
		return err
	}
	return queries.DeleteStagedRun(ctx, tx, runID)
}

func RecordIngestionFailure(ctx context.Context, q store.DBTX, installationID int64, code string) error {
	return queries.RecordIngestionFailure(ctx, q, contributionsdb.RecordIngestionFailureParams{
		InstallationID: installationID, Code: code, MaxLength: store.MaxErrorText})
}

func LastIngestion(ctx context.Context, q store.DBTX, installationID int64) (*time.Time, error) {
	at, err := queries.LastIngestion(ctx, q, installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return at, err
}

// ContributionRows is an API-authorized deterministic stream; workers use WorkerContributionRows.
func ContributionRows(ctx context.Context, q store.DBTX, installationID, userID int64) (pgx.Rows, error) {
	// sqlc cannot express: the scorer streams pgx.Rows, while generated :many methods buffer a slice.
	return q.Query(ctx, contributionColumns+` JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = $2
		WHERE e.installation_id = $1 AND r.deleted_at IS NULL ORDER BY e.occurred_at, e.repository_id, e.event_id`, installationID, userID)
}

// WorkerContributionRows is explicitly tenant-bound and never accepts a user-ID bypass.
func WorkerContributionRows(ctx context.Context, q store.DBTX, installationID int64) (pgx.Rows, error) {
	// sqlc cannot express: the scorer streams pgx.Rows, while generated :many methods buffer a slice.
	return q.Query(ctx, contributionColumns+` WHERE e.installation_id = $1 AND r.deleted_at IS NULL
		ORDER BY e.occurred_at, e.repository_id, e.event_id`, installationID)
}

// WorkerPublicContributionRows is WorkerContributionRows limited to public repositories.
func WorkerPublicContributionRows(ctx context.Context, q store.DBTX, installationID int64) (pgx.Rows, error) {
	// sqlc cannot express: the scorer streams pgx.Rows, while generated :many methods buffer a slice.
	return q.Query(ctx, contributionColumns+` WHERE e.installation_id = $1 AND r.deleted_at IS NULL AND NOT r.private
		ORDER BY e.occurred_at, e.repository_id, e.event_id`, installationID)
}

const contributionColumns = `SELECT e.user_id, e.user_login, e.kind, r.full_name, e.occurred_at,
	e.metadata || jsonb_build_object('isBot', e.is_bot)
	FROM contribution_events e JOIN repositories r ON r.github_id = e.repository_id AND r.installation_id = e.installation_id`
