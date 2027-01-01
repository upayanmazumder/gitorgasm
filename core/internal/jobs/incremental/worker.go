package incremental

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	githubcontributions "github.com/upayanmazumder/gitorgasm/core/internal/github/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// Worker refreshes complete upstream sources without advancing installation coverage.
type Worker struct {
	river.WorkerDefaults[queue.IngestIncremental]
	Pool   *pgxpool.Pool
	GitHub *github.Client
	Now    func() time.Time
}

const attemptBudget = 40 * time.Minute

func (w *Worker) Timeout(*river.Job[queue.IngestIncremental]) time.Duration {
	return queue.IngestionTimeout
}

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.IngestIncremental]) error {
	id := job.Args.InstallationID
	return execution.WithSessionLock(ctx, w.Pool, ingest.LockKey, id, func(conn *pgxpool.Conn) error {
		err := w.ingest(ctx, conn, id)
		var snooze *river.JobSnoozeError
		if err == nil || errors.As(err, &snooze) || ctx.Err() != nil {
			return err
		}
		failureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if ferr := execution.WithWorkerConn(failureCtx, conn, id, func(tx pgx.Tx) error {
			return contributions.RecordIngestionFailure(failureCtx, tx, id, execution.GitHubFailureCode(err))
		}); ferr != nil {
			return errors.Join(err, ferr)
		}
		return err
	})
}

func (w *Worker) ingest(ctx context.Context, conn *pgxpool.Conn, id int64) error {
	err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		if _, err := tenancy.WorkerInstallationLogin(ctx, tx, id); err != nil {
			return err
		}
		kind, err := contributions.PendingRunKind(ctx, tx, id, w.Now().UTC())
		if err != nil {
			return err
		}
		if kind == "full" {
			return river.JobSnooze(time.Minute)
		}
		return nil
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	deadline := w.Now().UTC().Add(attemptBudget)
	for {
		if !w.Now().Before(deadline) {
			return river.JobSnooze(time.Second)
		}
		var source *contributions.DirtySource
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			var err error
			source, err = contributions.ClaimDirtySource(ctx, tx, id, w.Now().UTC())
			return err
		}); err != nil {
			return err
		}
		if source == nil {
			return nil
		}
		if err := w.collectSource(ctx, conn, source, deadline); err != nil {
			wrongKind, ok := errors.AsType[*githubcontributions.WrongKindError](err)
			if !ok {
				return err
			}
			// This running job drains the queued pull source, so no new wake is inserted.
			if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
				return contributions.ReclassifyDirtySource(ctx, tx, source, wrongKind.Equivalent)
			}); err != nil {
				return err
			}
			continue
		}
		client, err := execution.InsertClient(ctx, w.Pool)
		if err != nil {
			return err
		}
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			generation, err := contributions.PublishDirtySource(ctx, tx, source)
			if err != nil {
				return err
			}
			_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: generation}, nil)
			return err
		}); err != nil {
			return err
		}
		// A newer revision is left dirty by publication and gets its own fixed-window claim.
	}
}
