// Package publicreports stores reports built from public GitHub data for organizations without the app.
package publicreports

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports/publicreportsdb"
)

var queries = publicreportsdb.New()

// Report states. The data columns keep the last successful result across later runs.
const (
	StatusQueued     = "queued"
	StatusCollecting = "collecting"
	StatusReady      = "ready"
	StatusFailed     = "failed"
)

// Score board views a report carries; reports have no teams.
const (
	ViewContributors = "contributors"
	ViewRepositories = "repositories"
)

// Report is a stored report without its large repository and scoreboard documents.
type Report struct {
	LoginKey    string
	Login       string
	AccountID   *int64
	Status      string
	ErrorCode   *string
	RequestedAt time.Time
	StartedAt   *time.Time
	FinishedAt  *time.Time
	DataAsOf    *time.Time
	PeriodStart *time.Time
	PeriodEnd   *time.Time
	Overview    json.RawMessage
}

// HasData reports whether a run has ever finished successfully.
func (r Report) HasData() bool { return r.DataAsOf != nil && len(r.Overview) != 0 }

// Get reads one report by lower-cased login, or store.ErrNotFound.
func Get(ctx context.Context, q store.DBTX, loginKey string) (Report, error) {
	row, err := queries.GetPublicReport(ctx, q, loginKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return Report{}, store.ErrNotFound
	}
	return Report(row), err
}

// LockForRequest serializes report requests for one login, also while it has no row, and reads the row under
// that lock. It returns store.ErrNotFound when no row exists; the lock lasts until tx ends.
func LockForRequest(ctx context.Context, tx pgx.Tx, loginKey string) (Report, error) {
	// sqlc cannot express: pg_advisory_xact_lock is a function call with no table to type.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:public_report:' || $1::text, 0))`, loginKey); err != nil {
		return Report{}, err
	}
	row, err := queries.LockPublicReport(ctx, tx, loginKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return Report{}, store.ErrNotFound
	}
	return Report(row), err
}

// ClearExpiredData drops the documents of a successful run collected before expiredBefore.
func ClearExpiredData(ctx context.Context, q store.DBTX, loginKey string, expiredBefore time.Time) error {
	return queries.ClearExpiredPublicReportData(ctx, q, publicreportsdb.ClearExpiredPublicReportDataParams{LoginKey: loginKey, ExpiredBefore: expiredBefore})
}

// Request queues a report, keeping the data of an earlier successful run.
func Request(ctx context.Context, q store.DBTX, loginKey, login string) (Report, error) {
	row, err := queries.RequestPublicReport(ctx, q, publicreportsdb.RequestPublicReportParams{LoginKey: loginKey, Login: login})
	return Report(row), err
}

// Start marks a queued report as collecting.
func Start(ctx context.Context, q store.DBTX, loginKey string) error {
	return found(queries.StartPublicReport(ctx, q, loginKey))
}

// Fail marks the run failed with a fixed error code; earlier data stays readable.
func Fail(ctx context.Context, q store.DBTX, loginKey, errorCode string) error {
	return found(queries.FailPublicReport(ctx, q, publicreportsdb.FailPublicReportParams{LoginKey: loginKey, ErrorCode: errorCode}))
}

// Result is the outcome of a successful run.
type Result struct {
	Login        string
	AccountID    int64
	DataAsOf     time.Time
	PeriodStart  time.Time
	PeriodEnd    time.Time
	Overview     json.RawMessage
	Repositories json.RawMessage
	Scoreboards  json.RawMessage
}

// Finish stores a successful run and marks the report ready.
func Finish(ctx context.Context, q store.DBTX, loginKey string, r Result) error {
	return found(queries.FinishPublicReport(ctx, q, publicreportsdb.FinishPublicReportParams{
		LoginKey: loginKey, Login: r.Login, AccountID: r.AccountID, DataAsOf: r.DataAsOf,
		PeriodStart: r.PeriodStart, PeriodEnd: r.PeriodEnd,
		Overview: r.Overview, Repositories: r.Repositories, Scoreboards: r.Scoreboards,
	}))
}

func found(rows int64, err error) error {
	if err != nil {
		return err
	}
	if rows == 0 {
		return store.ErrNotFound
	}
	return nil
}

// BoardCounts are the sizes of the unfiltered boards.
type BoardCounts struct {
	Contributors int64
	Repositories int64
}

// LoadScoresPage returns one page of a stored board ordered by sort (rank, name, commits, pull_requests,
// reviews, issues or lines), filtered by a literal case-insensitive substring of its identity. found is
// false when the report has no scoreboards.
func LoadScoresPage(ctx context.Context, q store.DBTX, loginKey, view, search, sort string, descending bool, offset, limit int,
) (rows json.RawMessage, total int64, counts BoardCounts, found bool, err error) {
	if view != ViewContributors && view != ViewRepositories {
		return nil, 0, BoardCounts{}, false, errors.New("invalid score board view")
	}
	if offset < 0 || limit < 1 || limit > store.MaxPageLimit {
		return nil, 0, BoardCounts{}, false, store.ErrInvalidPage
	}
	row, err := queries.LoadPublicReportScoresPage(ctx, q, publicreportsdb.LoadPublicReportScoresPageParams{
		LoginKey: loginKey, View: view, Search: store.LikePattern(search), Sort: sort, Descending: descending,
		PageOffset: int64(offset), PageLimit: int64(limit)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, BoardCounts{}, false, nil
	}
	if err != nil {
		return nil, 0, BoardCounts{}, false, err
	}
	return row.BoardRows, row.Total, BoardCounts{Contributors: row.Contributors, Repositories: row.Repositories}, true, nil
}

// ListRepositories returns one page of the stored public repositories as a JSON array, ordered by sort
// (name, pushed or stars), filtered by kind (all, source, fork, archived) and a case-insensitive
// substring of the full name, with the total matching count.
func ListRepositories(ctx context.Context, q store.DBTX, loginKey, search, sort string, descending bool, kind string, offset, limit int,
) (rows json.RawMessage, total int64, err error) {
	if offset < 0 || limit < 1 || limit > store.MaxPageLimit {
		return nil, 0, store.ErrInvalidPage
	}
	row, err := queries.ListPublicReportRepositories(ctx, q, publicreportsdb.ListPublicReportRepositoriesParams{
		LoginKey: loginKey, Search: store.LikePattern(search), Sort: sort, Descending: descending, Kind: kind,
		PageOffset: int64(offset), PageLimit: int64(limit)})
	if err != nil {
		return nil, 0, err
	}
	return row.RepositoryRows, row.Total, nil
}
