package sync

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// Worker mirrors an installation and its repositories from GitHub.
type Worker struct {
	river.WorkerDefaults[queue.SyncInstallation]
	Pool        *pgxpool.Pool
	GitHub      *github.Client
	Revocations interface {
		RevokeInstallation(context.Context, int64) error
	}
	Now func() time.Time
}

func (w *Worker) Timeout(*river.Job[queue.SyncInstallation]) time.Duration { return 15 * time.Minute }

// syncLockKey namespaces per-installation advisory locks away from goose and River.
const syncLockKey = `hashtextextended('gitorgasm:sync_installation:' || $1::bigint::text, 0)`

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.SyncInstallation]) error {
	// One connection holds the session lock for the full pass to prevent out-of-order tombstones.
	return execution.WithSessionLock(ctx, w.Pool, syncLockKey, job.Args.InstallationID, func(conn *pgxpool.Conn) error {
		return w.sync(ctx, conn, job.Args.InstallationID)
	})
}

func (w *Worker) sync(ctx context.Context, conn *pgxpool.Conn, id int64) (result error) {
	started := time.Now().UTC()
	if w.Now != nil {
		started = w.Now().UTC()
	}
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		return tenancy.SyncStarted(ctx, tx, id, started)
	}); err != nil {
		return err
	}
	seen, finished := 0, false
	code := ""
	defer func() {
		if finished {
			return
		}
		if code == "" {
			code = syncErrorCode(result)
		}
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		result = errors.Join(result, execution.WithWorkerConn(finishCtx, conn, id, func(tx pgx.Tx) error {
			return tenancy.SyncFinished(finishCtx, tx, id, seen, code)
		}))
	}()
	inst, err := w.GitHub.GetInstallation(ctx, id)
	if github.IsKind(err, github.KindNotFound) {
		code = "installation_not_found"
		w.GitHub.ForgetInstallation(id)
		if w.Revocations == nil {
			return errors.New("installation revocation store is required")
		}
		return w.Revocations.RevokeInstallation(ctx, id)
	}
	if err != nil {
		code = syncErrorCode(err)
		return execution.RetryDecision(err)
	}
	if inst.ID != id || inst.Account == nil {
		code = "github_invalid"
		return errors.New("GitHub returned a different installation identity")
	}
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		return tenancy.UpsertInstallation(ctx, tx, inst)
	}); err != nil {
		return err
	}
	if inst.SuspendedAt != nil {
		code = "installation_suspended"
		return nil
	}
	err = w.GitHub.ListInstallationRepositories(ctx, id, func(page []models.Repository) error {
		seen += len(page)
		return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			return tenancy.UpsertRepositories(ctx, tx, id, page, started)
		})
	})
	if err != nil {
		code = syncErrorCode(err)
		return execution.RetryDecision(err)
	}
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	result = execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		if _, err := tenancy.TombstoneUnseenRepositories(ctx, tx, id, started); err != nil {
			return err
		}
		if err := tenancy.SyncFinished(ctx, tx, id, seen, ""); err != nil {
			return err
		}
		if _, err := client.InsertTx(ctx, tx, queue.IngestContributions{InstallationID: id}, nil); err != nil {
			return err
		}
		if _, err := client.InsertTx(ctx, tx, queue.SyncPeople{InstallationID: id}, nil); err != nil {
			return err
		}
		_, err := client.InsertTx(ctx, tx, queue.IngestIncremental{InstallationID: id}, nil)
		return err
	})
	finished = result == nil
	return result
}

func syncErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var api *github.APIError
	if errors.As(err, &api) {
		switch api.Kind {
		case github.KindRateLimited:
			return "github_rate_limited"
		case github.KindTransient:
			return "github_unavailable"
		case github.KindUnauthorized, github.KindForbidden:
			return "github_forbidden"
		case github.KindNotFound:
			return "installation_not_found"
		default:
			return "github_invalid"
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "interrupted"
	}
	return "internal_error"
}
