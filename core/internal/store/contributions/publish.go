package contributions

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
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

// insertStaged returns the rollup buckets of the events it inserted or changed, before and after the change.
func insertStaged(ctx context.Context, tx pgx.Tx, runID, installationID int64, repositoryIDs ...int64) ([]analytics.Bucket, error) {
	rows, err := queries.InsertStagedEvents(ctx, tx, contributionsdb.InsertStagedEventsParams{
		InstallationID: installationID, RunID: runID, RepositoryIds: repositoryIDs})
	return buckets(rows), err
}

// buckets converts the rollup keys a publication statement returned.
func buckets[T contributionsdb.DeleteReplacedEventsRow | contributionsdb.DeleteSourceEventsRow | contributionsdb.InsertStagedEventsRow](rows []T) []analytics.Bucket {
	out := make([]analytics.Bucket, len(rows))
	for i, row := range rows {
		out[i] = analytics.Bucket(row)
	}
	return out
}

// refreshRollups checks every bucket of the repositories after a full-history pass, which replaced all their events, and
// otherwise only the changed ones; changed buckets of other repositories are recomputed either way.
func refreshRollups(ctx context.Context, tx pgx.Tx, installationID int64, repositoryIDs []int64, fullHistory bool, changed []analytics.Bucket) error {
	if !fullHistory {
		return analytics.RecomputeBuckets(ctx, tx, installationID, changed)
	}
	if err := analytics.ReconcileRepositories(ctx, tx, installationID, repositoryIDs); err != nil {
		return err
	}
	outside := slices.DeleteFunc(changed, func(b analytics.Bucket) bool { return slices.Contains(repositoryIDs, b.RepositoryID) })
	return analytics.RecomputeBuckets(ctx, tx, installationID, outside)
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

// incrementalFailure marks a failure code as an incremental drain's; full pass codes never contain a colon.
const incrementalFailure = "incremental:"

// RecordIncrementalFailure records an incremental drain's failure so that its next successful drain can clear it;
// a full pass failure already recorded is kept.
func RecordIncrementalFailure(ctx context.Context, q store.DBTX, installationID int64, code string) error {
	return queries.RecordIncrementalFailure(ctx, q, contributionsdb.RecordIncrementalFailureParams{
		InstallationID: installationID, Code: incrementalFailure + code, MaxLength: store.MaxErrorText, Prefix: incrementalFailure})
}

// ClearIncrementalFailure clears the installation's failure if an incremental drain recorded it.
func ClearIncrementalFailure(ctx context.Context, q store.DBTX, installationID int64) error {
	return queries.ClearIncrementalFailure(ctx, q, contributionsdb.ClearIncrementalFailureParams{
		InstallationID: installationID, Prefix: incrementalFailure})
}

// ContributionRows is an API-authorized deterministic stream within window; workers use WorkerContributionRows.
func ContributionRows(ctx context.Context, q store.DBTX, installationID, userID int64, window ScoreInputWindow) (pgx.Rows, error) {
	// sqlc cannot express: the scorer streams pgx.Rows, while generated :many methods buffer a slice.
	return windowedContributionRows(ctx, q, contributionColumns+` JOIN session_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = $2
		WHERE e.installation_id = $1 AND r.deleted_at IS NULL`, window, installationID, userID)
}

// ScoreInputWindow is a padded, half-open prefilter; its zero value is unbounded.
type ScoreInputWindow struct {
	start, end *time.Time
}

// NewScoreInputWindow widens each supplied score bound by one day without changing the scorer's period.
func NewScoreInputWindow(start, end *time.Time) ScoreInputWindow {
	var window ScoreInputWindow
	if start != nil {
		at := scoreInputMicrosecond(start.UTC().AddDate(0, 0, -1))
		window.start = &at
	}
	if end != nil {
		at := scoreInputMicrosecond(end.UTC().AddDate(0, 0, 1))
		window.end = &at
	}
	return window
}

func scoreInputMicrosecond(at time.Time) time.Time {
	// For a microsecond row timestamp, both >= start and < end are unchanged by ceiling the bound.
	floor := at.Truncate(time.Microsecond)
	if floor.Before(at) {
		return floor.Add(time.Microsecond)
	}
	return floor
}

// WorkerContributionRows is explicitly tenant-bound and never accepts a user-ID bypass.
func WorkerContributionRows(ctx context.Context, q store.DBTX, installationID int64, window ScoreInputWindow) (pgx.Rows, error) {
	return workerContributionRows(ctx, q, installationID, window, false)
}

// WorkerPublicContributionRows is WorkerContributionRows limited to public repositories.
func WorkerPublicContributionRows(ctx context.Context, q store.DBTX, installationID int64, window ScoreInputWindow) (pgx.Rows, error) {
	return workerContributionRows(ctx, q, installationID, window, true)
}

func workerContributionRows(ctx context.Context, q store.DBTX, installationID int64, window ScoreInputWindow, public bool) (pgx.Rows, error) {
	// sqlc cannot express: the scorer streams pgx.Rows, while generated :many methods buffer a slice.
	query := contributionColumns + ` WHERE e.installation_id = $1 AND r.deleted_at IS NULL`
	if public {
		query += ` AND NOT r.private`
	}
	return windowedContributionRows(ctx, q, query, window, installationID)
}

// windowedContributionRows adds window's bounds after args and the stream's deterministic order.
func windowedContributionRows(ctx context.Context, q store.DBTX, query string, window ScoreInputWindow, args ...any) (pgx.Rows, error) {
	if window.start != nil {
		args = append(args, window.start)
		query += ` AND e.occurred_at >= $` + strconv.Itoa(len(args))
	}
	if window.end != nil {
		args = append(args, window.end)
		query += ` AND e.occurred_at < $` + strconv.Itoa(len(args))
	}
	return q.Query(ctx, query+` ORDER BY e.occurred_at, e.repository_id, e.event_id`, args...)
}

const contributionColumns = `SELECT e.user_id, e.user_login, e.kind, r.full_name, e.occurred_at,
	e.metadata || jsonb_build_object('isBot', e.is_bot)
	FROM contribution_events e JOIN repositories r ON r.github_id = e.repository_id AND r.installation_id = e.installation_id`
