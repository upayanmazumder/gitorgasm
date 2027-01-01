package incremental

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	githubcontributions "github.com/upayanmazumder/gitorgasm/core/internal/github/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// transientAttempts bounds how many job retries keep one source's run for resumption.
const transientAttempts = 8

// dispose settles one source that did not collect. A nil result means the drain goes on with the next source;
// an error ends this job attempt and leaves retry policy to River.
func (w *Worker) dispose(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, err error) error {
	if wrongKind, ok := errors.AsType[*githubcontributions.WrongKindError](err); ok {
		// This running job drains the queued pull source, so no new wake is inserted.
		return w.settle(ctx, conn, source, func(tx pgx.Tx) error {
			return contributions.ReclassifyDirtySource(ctx, tx, source, wrongKind.Equivalent)
		})
	}
	if errors.Is(err, errSourceDeferred) {
		return nil
	}
	if _, ok := errors.AsType[*river.JobSnoozeError](err); ok || ctx.Err() != nil {
		return err
	}
	if _, ok := errors.AsType[*githubcontributions.InvalidObjectError](err); ok {
		return w.fail(ctx, conn, source, "invalid_object", true)
	}
	if _, ok := errors.AsType[*githubcontributions.CheckpointError](err); ok {
		return w.fail(ctx, conn, source, "invalid_checkpoint", false)
	}
	apiErr, ok := errors.AsType[*github.APIError](err)
	switch {
	case ok && apiErr.Kind == github.KindRateLimited:
		return execution.RetryDecision(err)
	case ok && apiErr.Kind == github.KindInvalid && deterministicStatus(apiErr.Status):
		return w.fail(ctx, conn, source, execution.GitHubFailureCode(err), true)
	case ok && apiErr.Kind == github.KindTransient:
		return w.retryJob(ctx, conn, source, err, execution.GitHubFailureCode(err))
	case !ok && infrastructureError(err):
		return w.retryJob(ctx, conn, source, err, "internal_error")
	case ok:
		return w.fail(ctx, conn, source, execution.GitHubFailureCode(err), false)
	default:
		return w.fail(ctx, conn, source, "internal_error", false)
	}
}

// retryJob backs off the job while GitHub or the database fails as a whole, and keeps the source's run
// for resumption until the source has failed transientAttempts times.
func (w *Worker) retryJob(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, err error, code string) error {
	var attempts int32
	if serr := w.settle(ctx, conn, source, func(tx pgx.Tx) error {
		var nerr error
		attempts, nerr = contributions.NoteDirtySourceAttempt(ctx, tx, source, code)
		if nerr == nil && attempts == 0 {
			// A newer revision replaced the claimed one; its own run starts clean.
			return contributions.DropDirtyRun(ctx, tx, source)
		}
		return nerr
	}); serr != nil {
		return errors.Join(err, serr)
	}
	switch {
	case attempts == 0:
		return nil
	case attempts < transientAttempts:
		return err
	default:
		return w.settle(ctx, conn, source, func(tx pgx.Tx) error {
			return contributions.BackOffDirtySource(ctx, tx, source, code)
		})
	}
}

// deterministicStatus reports a GitHub refusal that repeats for the same request.
func deterministicStatus(status int) bool {
	return status == http.StatusBadRequest || status == http.StatusConflict || status == http.StatusUnprocessableEntity
}

// infrastructureError reports a database or network failure rather than a property of the source.
func infrastructureError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		// Data and constraint errors come from one object's rows and repeat on every attempt.
		return !strings.HasPrefix(pgErr.Code, "22") && !strings.HasPrefix(pgErr.Code, "23")
	}
	_, ok := errors.AsType[net.Error](err)
	return ok || pgconn.Timeout(err)
}

func (w *Worker) fail(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, code string, quarantine bool) error {
	return w.settle(ctx, conn, source, func(tx pgx.Tx) error {
		return contributions.FailDirtySource(ctx, tx, source, code, quarantine)
	})
}

func (w *Worker) settle(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, fn func(pgx.Tx) error) error {
	return execution.WithWorkerConn(ctx, conn, source.InstallationID, fn)
}

// wakeForRetry queues one job for the earliest backed-off source unless a queued job already runs by then.
// Quarantined sources wait for a new revision, which queues its own job.
func (w *Worker) wakeForRetry(ctx context.Context, conn *pgxpool.Conn, id int64) error {
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		next, err := contributions.NextDirtyRetry(ctx, tx, id)
		if err != nil || next == nil {
			return err
		}
		at := *next
		if now := w.Now().UTC(); at.Before(now) {
			at = now
		}
		job := queue.IngestIncremental{InstallationID: id}
		queued, err := contributions.LockQueuedIngestionJobBy(ctx, tx, id, job.Kind(), queue.GitHub, at)
		if err != nil || queued {
			return err
		}
		opts := job.InsertOpts()
		opts.ScheduledAt = at
		_, err = client.InsertTx(ctx, tx, job, &opts)
		return err
	})
}
