package incremental

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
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
	Log    *slog.Logger // optional
}

const attemptBudget = 40 * time.Minute

func (w *Worker) Timeout(*river.Job[queue.IngestIncremental]) time.Duration {
	return queue.IngestionTimeout
}

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.IngestIncremental]) error {
	id := job.Args.InstallationID
	last := job.JobRow != nil && job.Attempt >= job.MaxAttempts
	var self int64
	if job.JobRow != nil {
		self = job.ID
	}
	handOff := func(conn *pgxpool.Conn, by time.Time) error {
		client, err := execution.InsertClient(ctx, w.Pool)
		if err != nil {
			return err
		}
		return execution.IncrementalRetry(ctx, conn, client, id, self, by)
	}
	return execution.WithSessionLockOrHandOff(ctx, w.Pool, ingest.LockKey, id, handOff, func(conn *pgxpool.Conn) error {
		err := w.ingest(ctx, conn, id, last)
		if err == nil {
			// The drain finished, so a failure that an earlier drain recorded no longer holds.
			return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
				return contributions.ClearIncrementalFailure(ctx, tx, id)
			})
		}
		var snooze *river.JobSnoozeError
		if errors.As(err, &snooze) || ctx.Err() != nil {
			return err
		}
		failureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if ferr := execution.WithWorkerConn(failureCtx, conn, id, func(tx pgx.Tx) error {
			return contributions.RecordIncrementalFailure(failureCtx, tx, id, execution.GitHubFailureCode(err))
		}); ferr != nil {
			return errors.Join(err, ferr)
		}
		return err
	})
}

// ingest drains due sources; last is River's final attempt, after which an error discards the job.
func (w *Worker) ingest(ctx context.Context, conn *pgxpool.Conn, id int64, last bool) error {
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	err = execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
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
		if !last {
			return nil
		}
		// If this attempt fails or dies, the run it keeps resumes in a job queued after its timeout; with no work left none is booked.
		pending, err := contributions.HasDirtySources(ctx, tx, id)
		if err != nil || !pending {
			return err
		}
		return w.wakeBy(ctx, client, tx, id, w.Now().UTC().Add(queue.IngestionTimeout))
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
		claimedAt := w.Now().UTC()
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			var err error
			source, err = contributions.ClaimDirtySource(ctx, tx, id, claimedAt)
			return err
		}); err != nil {
			return err
		}
		if source == nil {
			return w.wakeForRetry(ctx, conn, id, claimedAt)
		}
		if source.HintLead > 0 && w.Log != nil {
			// Logged once per claimed revision: the source is collected now rather than woken again.
			w.Log.WarnContext(ctx, "contribution hint is far ahead of the worker clock", "installation_id", id,
				"repository_id", source.RepositoryID, "lead", source.HintLead.String())
		}
		retire, err := w.collectSource(ctx, conn, source, deadline)
		if err != nil {
			if err := w.dispose(ctx, conn, source, err, last); err != nil {
				return err
			}
			continue
		}
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			var generation int64
			var err error
			published := true
			if retire != nil {
				generation, published, err = contributions.RetireDirtySource(ctx, tx, source)
			} else {
				generation, err = contributions.PublishDirtySource(ctx, tx, source)
			}
			if err == nil && retire != nil && retire.destinationScope != "" {
				// The transferred issue's new source is queued with the retirement, so a crash cannot lose it.
				err = w.queueDestination(ctx, client, tx, id, retire)
			}
			if err != nil || !published {
				return err
			}
			_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: generation}, nil)
			return err
		}); errors.Is(err, pgx.ErrNoRows) {
			// The run no longer matches a finished checkpoint of its source; start that source over later.
			if err := w.fail(ctx, conn, source, "publish_conflict", false); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		// A newer revision is left dirty by publication and gets its own fixed-window claim.
	}
}
