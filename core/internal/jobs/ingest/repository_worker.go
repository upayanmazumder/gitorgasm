package ingest

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	githubcontributions "github.com/upayanmazumder/gitorgasm/core/internal/github/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// RepositoryWorker collects short slices so one repository cannot hold the queue through a backfill.
type RepositoryWorker struct {
	river.WorkerDefaults[queue.IngestRepository]
	Pool   *pgxpool.Pool
	GitHub *github.Client
	Now    func() time.Time
}

const repositorySlice = 10 * time.Second

var errRepositorySliceSpent = errors.New("repository collection slice spent")

func (w *RepositoryWorker) Timeout(*river.Job[queue.IngestRepository]) time.Duration {
	return queue.IngestionTimeout
}

func (w *RepositoryWorker) Work(ctx context.Context, job *river.Job[queue.IngestRepository]) error {
	key := contributions.RepositoryCollectionKey{
		InstallationID: job.Args.InstallationID, RunID: job.Args.RunID, RepositoryID: job.Args.RepositoryID, JobID: job.ID,
	}
	return execution.WithRepositorySessionLock(ctx, w.Pool, LockKey, key.InstallationID, key.RepositoryID, func(conn *pgxpool.Conn) error {
		err := w.collect(ctx, conn, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // Revoked, moved, superseded, or never assigned to this job.
		}
		return err
	})
}

func (w *RepositoryWorker) collect(ctx context.Context, conn *pgxpool.Conn, key contributions.RepositoryCollectionKey) error {
	var name, fullName string
	var progress contributions.RunRepository
	err := execution.WithWorkerConn(ctx, conn, key.InstallationID, func(tx pgx.Tx) error {
		var err error
		name, fullName, progress, err = contributions.LoadRepositoryCollection(ctx, tx, key)
		return err
	})
	if err != nil {
		return err
	}
	if progress.Finished() {
		if progress.Cursor.Phase == models.PhaseDone {
			// A rescued job can find a durable final checkpoint without a publication.
			return w.publishCollected(ctx, conn, key)
		}
		return nil
	}
	owner, repo, ok := strings.Cut(fullName, "/")
	if !ok || owner == "" || repo != name {
		return skipRepository(ctx, conn, key)
	}
	deadline := time.Now().Add(repositorySlice)
	options := githubcontributions.Options{
		// Every slice reads by the stored name, which another repository may have taken since the last one.
		VerifyRepository: true,
		CommitDetail: func(ctx context.Context, sha string) (models.ContributionCommitDetail, bool, error) {
			var detail models.ContributionCommitDetail
			var found bool
			err := withRepositoryCollection(ctx, conn, key, func(tx pgx.Tx) error {
				var err error
				detail, found, err = contributions.CommitDetail(ctx, tx, key.InstallationID, key.RepositoryID, sha)
				return err
			})
			return detail, found, err
		},
	}
	if contributions.IssueInventoryDue(progress.Window, key.RepositoryID) {
		options.StoredIssues = func(ctx context.Context) ([]int64, error) {
			var numbers []int64
			err := withRepositoryCollection(ctx, conn, key, func(tx pgx.Tx) error {
				var err error
				numbers, err = contributions.StoredIssueNumbers(ctx, tx, key.InstallationID, key.RepositoryID, progress.Window)
				return err
			})
			return numbers, err
		}
	}
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	err = githubcontributions.Collect(ctx, w.GitHub.Installation(key.InstallationID), key.RepositoryID, owner, repo,
		progress.Window, progress.Cursor, options, func(page models.ContributionPage) error {
			if err := withRepositoryCollection(ctx, conn, key, func(tx pgx.Tx) error {
				if err := contributions.StageContributionPage(ctx, tx, key.RunID, key.RepositoryID, page); err != nil || len(page.KeptScopes) == 0 {
					return err
				}
				// The kept sources were just queued, so the drain is woken in the same transaction, as every producer does.
				return execution.EnsureIncrementalWake(ctx, tx, client, key.InstallationID, time.Time{})
			}); err != nil {
				return err
			}
			// Yield at a durable boundary rather than repeatedly cancelling a slow page.
			if page.Next.Phase != models.PhaseDone && time.Now().After(deadline) {
				return errRepositorySliceSpent
			}
			return nil
		})
	switch {
	case err == nil:
		return w.publishCollected(ctx, conn, key)
	case errors.Is(err, pgx.ErrNoRows):
		return err
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, errRepositorySliceSpent):
		return nil // The coordinator requeues this checkpoint behind unsliced repositories.
	}
	if execution.InstallationFailure(err) {
		// The token or the request budget failed, not this repository: it keeps its cursor for the next attempt.
		return deferRepository(ctx, conn, key, contributions.RepositoryFailureCooldown, installationFailureCode(err))
	}
	if _, ok := errors.AsType[*githubcontributions.RepositoryReassignedError](err); ok {
		// The stored name names another repository until the next metadata sync records the rename: nothing of this
		// slice was staged, the published events stay, and the repository retries like any status failure.
		return retryOrSkipRepository(ctx, conn, key, "repository_reassigned")
	}
	if repositoryDataFailure(err) {
		// A validation or constraint failure of this repository's own data repeats on every read.
		return skipRepository(ctx, conn, key)
	}
	if errors.Is(err, github.ErrInvalidLink) || errors.Is(err, github.ErrNullPage) {
		// A page that cannot be followed repeats from the same checkpoint: it retries in this run with its own
		// code and never blocks the coordinator, and the repository is skipped once it repeats for the window.
		return retryOrSkipRepository(ctx, conn, key, "invalid_pagination")
	}
	if apiErr, ok := errors.AsType[*github.APIError](err); ok {
		switch {
		case apiErr.Kind == github.KindRateLimited:
			return deferRepository(ctx, conn, key, max(time.Second, apiErr.RetryAfter), "")
		case apiErr.Kind == github.KindTransient || apiErr.Malformed:
			// A 5xx, a network error, or an undecodable body retries within the same run.
			return deferRepository(ctx, conn, key, contributions.RepositoryFailureCooldown, "")
		case apiErr.Kind == github.KindNotFound && repositoryListOperation(apiErr.Operation):
			return skipRepository(ctx, conn, key)
		case repositoryStatusFailure(apiErr):
			return retryOrSkipRepository(ctx, conn, key, execution.GitHubFailureCode(err))
		}
	}
	// Credentials, the installation token, and unclassified failures are not this repository's: it waits,
	// with its cursor, for another coordinator, so an installation-wide fault cannot skip every repository.
	code := execution.GitHubFailureCode(err)
	if execution.InfrastructureError(err) {
		code = "internal_error"
	}
	return deferRepository(ctx, conn, key, contributions.RepositoryFailureCooldown, code)
}

// installationFailureCode records a budget storage failure as internal and a credential failure by its cause.
func installationFailureCode(err error) string {
	if _, ok := errors.AsType[*github.BudgetError](err); ok || execution.InfrastructureError(err) {
		return "internal_error"
	}
	return execution.GitHubFailureCode(err)
}

// repositoryFailureWindow is how long status failures must repeat without cursor progress, counted from the
// first of them, before the repository is skipped for this run. Shorter outages retry with a doubling delay.
const repositoryFailureWindow = time.Hour

// repositoryDataFailure reports a typed failure of an object read from this repository.
func repositoryDataFailure(err error) bool {
	if _, ok := errors.AsType[*githubcontributions.InvalidObjectError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*githubcontributions.CheckpointError](err); ok {
		return true
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23")
	}
	return false
}

// repositoryStatusFailure reports a 403, 404 or other 4xx on a request about this repository.
// A 401 and any installation-level request, such as minting the installation token, are excluded.
func repositoryStatusFailure(apiErr *github.APIError) bool {
	if strings.HasPrefix(apiErr.Operation, "apps/") {
		return false
	}
	switch apiErr.Kind {
	case github.KindForbidden, github.KindNotFound, github.KindInvalid:
		return true
	default:
		return false
	}
}

// retryOrSkipRepository retries a status failure with a doubling delay in the same run, and skips the
// repository only once failures have repeated without progress for repositoryFailureWindow. Time spent
// waiting before the first failure, such as behind a rate limit, does not count.
func retryOrSkipRepository(ctx context.Context, conn *pgxpool.Conn, key contributions.RepositoryCollectionKey, code string) error {
	return withRepositoryCollection(ctx, conn, key, func(tx pgx.Tx) error {
		failing, err := contributions.MarkRepositoryStatusFailure(ctx, tx, key)
		if err != nil {
			return err
		}
		if failing >= repositoryFailureWindow {
			return contributions.SkipRunRepository(ctx, tx, key.RunID, key.RepositoryID)
		}
		if err := contributions.DeferRepositoryCollection(ctx, tx, key, max(contributions.RepositoryFailureCooldown, failing), ""); err != nil {
			return err
		}
		return contributions.RecordIngestionFailure(ctx, tx, key.InstallationID, code)
	})
}

func (w *RepositoryWorker) publishCollected(ctx context.Context, conn *pgxpool.Conn, key contributions.RepositoryCollectionKey) error {
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	return withRepositoryCollection(ctx, conn, key, func(tx pgx.Tx) error {
		_, err := PublishReady(ctx, tx, client, key.RunID, key.InstallationID, w.Now)
		return err
	})
}

func withRepositoryCollection(ctx context.Context, conn *pgxpool.Conn, key contributions.RepositoryCollectionKey, fn func(pgx.Tx) error) error {
	return execution.WithWorkerConn(ctx, conn, key.InstallationID, func(tx pgx.Tx) error {
		if err := contributions.LockRepositoryCollection(ctx, tx, key); err != nil {
			return err
		}
		return fn(tx)
	})
}

// skipRepository discards the repository's unpublished staging and ends it in this run without advancing
// its watermark; published events and other repositories are kept. Finalizing the run records the gap.
func skipRepository(ctx context.Context, conn *pgxpool.Conn, key contributions.RepositoryCollectionKey) error {
	return withRepositoryCollection(ctx, conn, key, func(tx pgx.Tx) error {
		return contributions.SkipRunRepository(ctx, tx, key.RunID, key.RepositoryID)
	})
}

func deferRepository(ctx context.Context, conn *pgxpool.Conn, key contributions.RepositoryCollectionKey, delay time.Duration, code string) error {
	return withRepositoryCollection(ctx, conn, key, func(tx pgx.Tx) error {
		return contributions.DeferRepositoryCollection(ctx, tx, key, delay, code)
	})
}

func repositoryListOperation(operation string) bool {
	switch operation {
	case "repos/list-commits", "pulls/list", "issues/list-for-repo", "issues/list-comments-for-repo", "pulls/list-review-comments-for-repo":
		return true
	default:
		return false
	}
}
