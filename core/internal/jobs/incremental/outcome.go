package incremental

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	githubcontributions "github.com/upayanmazumder/gitorgasm/core/internal/github/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// transientAttempts bounds how many job retries keep one source's run for resumption.
const transientAttempts = 8

// dispose settles one source that did not collect. A nil result means the drain goes on with the next source;
// an error ends this job attempt and leaves retry policy to River. last reports River's final attempt.
func (w *Worker) dispose(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, err error, last bool) error {
	if wrongKind, ok := errors.AsType[*githubcontributions.WrongKindError](err); ok {
		// This running job drains the queued pull source.
		return w.settle(ctx, conn, source, func(tx pgx.Tx) (*time.Time, error) {
			return nil, contributions.ReclassifyDirtySource(ctx, tx, source, wrongKind.Equivalent)
		})
	}
	if errors.Is(err, errSourceDeferred) {
		return nil
	}
	if _, ok := errors.AsType[*river.JobSnoozeError](err); ok || ctx.Err() != nil {
		return err
	}
	if github.IsKind(err, github.KindRateLimited) {
		return execution.RetryDecision(err)
	}
	if jobFailure(err) {
		// No request for the object was answered, so the source and its run stay as they are.
		return err
	}
	if _, ok := errors.AsType[*githubcontributions.InvalidObjectError](err); ok {
		return w.fail(ctx, conn, source, "invalid_object", true)
	}
	if _, ok := errors.AsType[*githubcontributions.UnverifiedRedirectError](err); ok {
		// Keep the published facts until GitHub's answer shows where the issue is.
		return w.fail(ctx, conn, source, "unverified_redirect", false)
	}
	if _, ok := errors.AsType[*githubcontributions.RedirectTargetUnavailableError](err); ok {
		// Not proof that the issue is gone: keep its facts; the source is parked and read weekly after 14 failures.
		return w.fail(ctx, conn, source, "redirect_target_unavailable", false)
	}
	if _, ok := errors.AsType[*githubcontributions.RepositoryReassignedError](err); ok {
		// The stored name names another repository until the metadata sync records the rename; keep the facts.
		return w.fail(ctx, conn, source, "repository_reassigned", false)
	}
	if _, ok := errors.AsType[*githubcontributions.CheckpointError](err); ok {
		return w.fail(ctx, conn, source, "invalid_checkpoint", false)
	}
	apiErr, ok := errors.AsType[*github.APIError](err)
	switch {
	case ok && apiErr.Kind == github.KindTransient:
		return w.retryJob(ctx, conn, source, err, execution.GitHubFailureCode(err), last)
	case !ok && infrastructureError(err):
		return w.retryJob(ctx, conn, source, err, "internal_error", last)
	case ok:
		// A status alone never proves a bad object: 400, 409 and 422 back off like any other refusal.
		return w.fail(ctx, conn, source, execution.GitHubFailureCode(err), false)
	default:
		return w.fail(ctx, conn, source, "internal_error", false)
	}
}

// jobFailure reports a failure of the installation's credential or of the request budget's storage.
func jobFailure(err error) bool {
	if _, ok := errors.AsType[*github.CredentialError](err); ok {
		return true
	}
	_, ok := errors.AsType[*github.BudgetError](err)
	return ok
}

// retryJob backs off the job while GitHub or the database fails as a whole, and keeps the source's run
// for resumption until the source has failed transientAttempts times or River has no attempt left.
func (w *Worker) retryJob(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, err error, code string, last bool) error {
	keep := false
	if serr := w.settle(ctx, conn, source, func(tx pgx.Tx) (*time.Time, error) {
		attempts, nerr := contributions.NoteDirtySourceAttempt(ctx, tx, source, code)
		switch {
		case nerr != nil:
			return nil, nerr
		case attempts == 0:
			// A newer revision replaced the claimed one, or the run is gone; a newer run starts clean.
			return nil, contributions.DropDirtyRun(ctx, tx, source)
		case attempts < transientAttempts && !last:
			keep = true
			return nil, nil
		default:
			return contributions.BackOffDirtySource(ctx, tx, source, code)
		}
	}); serr != nil {
		return errors.Join(err, serr)
	}
	if keep {
		return err
	}
	return nil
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
	return w.settle(ctx, conn, source, func(tx pgx.Tx) (*time.Time, error) {
		return contributions.FailDirtySource(ctx, tx, source, code, quarantine)
	})
}

// settle applies one disposition and, in the same transaction, makes sure a job wakes at the retry time it wrote
// and for the earliest retry; a due or earlier job cannot stand in for the written time, since it may snooze past it.
func (w *Worker) settle(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, fn func(pgx.Tx) (*time.Time, error)) error {
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	return execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
		written, err := fn(tx)
		if err != nil {
			return err
		}
		if err := w.wakeForRetryTx(ctx, client, tx, source.InstallationID, source.ClaimedAt, false); err != nil || written == nil {
			return err
		}
		return w.wakeAt(ctx, client, tx, source.InstallationID, *written)
	})
}

// wakeForRetry queues one job for the earliest backed-off or future-hinted source unless a queued job
// already runs by then. Quarantined sources wait for a new revision, which queues its own job.
func (w *Worker) wakeForRetry(ctx context.Context, conn *pgxpool.Conn, id int64, claimedAt time.Time) error {
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		return w.wakeForRetryTx(ctx, client, tx, id, claimedAt, true)
	})
}

// wakeForRetryTx books the earliest retry, a future one within a minute after it; mid-drain (due false) a due retry is the running job's, covered on a crash by River's retry or the last-attempt continuation.
// A hint counts from claimedAt, the last claim's window end, since one that fell due after it was not claimed.
func (w *Worker) wakeForRetryTx(ctx context.Context, client *river.Client[pgx.Tx], tx pgx.Tx, id int64, claimedAt time.Time, due bool) error {
	next, err := contributions.NextDirtyRetry(ctx, tx, id, claimedAt)
	if err != nil || next == nil {
		return err
	}
	if !next.After(w.Now().UTC()) {
		if !due {
			return nil
		}
		return w.wakeBy(ctx, client, tx, id, *next)
	}
	return execution.EnsureIncrementalWakeNear(ctx, tx, client, id, *next)
}

// wakeBy queues a job for at, or now if at has passed, unless a queued job (not the running one) runs by then.
func (w *Worker) wakeBy(ctx context.Context, client *river.Client[pgx.Tx], tx pgx.Tx, id int64, at time.Time) error {
	if now := w.Now().UTC(); at.Before(now) {
		at = now
	}
	return execution.EnsureIncrementalWake(ctx, tx, client, id, at)
}

// wakeAt keeps a job at a written retry time; a time that has passed is left to wakeBy.
func (w *Worker) wakeAt(ctx context.Context, client *river.Client[pgx.Tx], tx pgx.Tx, id int64, at time.Time) error {
	if !at.After(w.Now().UTC()) {
		return w.wakeBy(ctx, client, tx, id, at)
	}
	return execution.EnsureIncrementalWakeAt(ctx, tx, client, id, at)
}
