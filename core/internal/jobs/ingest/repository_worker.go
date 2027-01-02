package ingest

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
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
		return deferRepository(ctx, conn, key, contributions.RepositoryFailureCooldown, "internal_error")
	}
	deadline := time.Now().Add(repositorySlice)
	options := githubcontributions.Options{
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
				return wakeKeptSources(ctx, tx, client, key.InstallationID, w.Now().UTC())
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
	if apiErr, ok := errors.AsType[*github.APIError](err); ok {
		if apiErr.Kind == github.KindRateLimited {
			return deferRepository(ctx, conn, key, max(time.Second, apiErr.RetryAfter), "")
		}
		// A Link header that cannot be read repeats for the same page, so it is a recorded repository failure:
		// this coordinator stops dispatching the repository, and a later pass retries it from its checkpoint.
		if errors.Is(err, github.ErrInvalidLink) {
			return deferRepository(ctx, conn, key, contributions.RepositoryFailureCooldown, "invalid_pagination")
		}
		// A transient failure retries within the same run instead of blocking this coordinator.
		if apiErr.Kind == github.KindTransient {
			return deferRepository(ctx, conn, key, contributions.RepositoryFailureCooldown, "")
		}
		if apiErr.Kind == github.KindNotFound && repositoryListOperation(apiErr.Operation) {
			return withRepositoryCollection(ctx, conn, key, func(tx pgx.Tx) error {
				return contributions.SkipRunRepository(ctx, tx, key.RunID, key.RepositoryID)
			})
		}
	}
	return deferRepository(ctx, conn, key, contributions.RepositoryFailureCooldown, execution.GitHubFailureCode(err))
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

// wakeKeptSources wakes the dirty-source drain for the sources that staging just queued, unless a job is queued.
func wakeKeptSources(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64, now time.Time) error {
	job := queue.IngestIncremental{InstallationID: installationID}
	queued, err := contributions.LockQueuedIngestionJobBy(ctx, tx, installationID, job.Kind(), queue.GitHub, now)
	if err != nil || queued {
		return err
	}
	_, err = client.InsertTx(ctx, tx, job, nil)
	return err
}

func withRepositoryCollection(ctx context.Context, conn *pgxpool.Conn, key contributions.RepositoryCollectionKey, fn func(pgx.Tx) error) error {
	return execution.WithWorkerConn(ctx, conn, key.InstallationID, func(tx pgx.Tx) error {
		if err := contributions.LockRepositoryCollection(ctx, tx, key); err != nil {
			return err
		}
		return fn(tx)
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
