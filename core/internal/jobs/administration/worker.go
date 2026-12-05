// Package administration executes reviewed organization changes without replaying external writes.
package administration

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

// Worker revalidates the initiating session and live ownership for every target.
type Worker struct {
	river.WorkerDefaults[queue.AdministerOrganization]
	Pool             *pgxpool.Pool
	GitHub           *github.Client
	Keyring          *secure.Keyring
	TokenRefreshSkew time.Duration
	Now              func() time.Time
	Log              *slog.Logger
	WriteInterval    time.Duration
}

func (*Worker) Timeout(*river.Job[queue.AdministerOrganization]) time.Duration {
	return 15 * time.Minute
}

// One key per installation: writes for an installation are serialized across queues and replicas,
// while other installations proceed. Global pacing is the queue's single worker per process.
const administrationLockKey = `hashtextextended('gitorgasm:administration:' || $1::bigint::text, 0)`

var errExecution = errors.New("organization administration execution failed")

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.AdministerOrganization]) error {
	installationID := job.Args.InstallationID
	err := execution.WithSessionLock(ctx, w.Pool, administrationLockKey, installationID, func(conn *pgxpool.Conn) error {
		return w.execute(ctx, conn, installationID, job.Args.OperationID)
	})
	if err == nil {
		return nil
	}
	if snooze, ok := errors.AsType[*river.JobSnoozeError](err); ok {
		return snooze // No durable claim and no external request has occurred.
	}
	// Neither PostgreSQL nor upstream errors (which may contain credentials) enter River logs.
	return errExecution
}

func (w *Worker) execute(ctx context.Context, conn *pgxpool.Conn, installationID int64, id string) (resultErr error) {
	withWorker := func(fn func(pgx.Tx) error) error {
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if err := store.BindWorker(ctx, tx, installationID); err != nil {
				return err
			}
			return fn(tx)
		})
	}
	var op adminstore.Execution
	err := withWorker(func(tx pgx.Tx) error {
		var err error
		op, err = adminstore.LoadExecution(ctx, tx, id)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil // A deleted/missing receipt cannot authorize any work.
	}
	if err != nil {
		return errExecution
	}
	if op.Status == "ready" || op.Status == "completed" || op.Status == "interrupted" {
		return nil
	}
	remainingCode := "interrupted"
	finalized := false
	// This also covers cancellation while a write is in flight and failed durable acknowledgments.
	// It intentionally does not reuse the cancelled job context or a possibly broken lock connection.
	defer func() {
		if finalized {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := store.WithWorker(cleanup, w.Pool, installationID, func(tx pgx.Tx) error {
			return adminstore.FinalizeOperation(cleanup, tx, id, "interrupted", remainingCode)
		}); err != nil {
			resultErr = errExecution
		}
	}()
	var claimed bool
	err = withWorker(func(tx pgx.Tx) error {
		var err error
		claimed, err = adminstore.ClaimOperation(ctx, tx, id)
		return err
	})
	if err != nil {
		return errExecution
	}
	if !claimed {
		// The exclusive lock excludes a live executor. A previous claim means interruption,
		// not permission to replay an item whose write may already have reached GitHub.
		return nil
	}
	authorizer := administration.Authorizer{Pool: w.Pool, InstallationID: installationID, GitHub: w.GitHub, Keyring: w.Keyring, TokenRefreshSkew: w.TokenRefreshSkew, Now: w.Now}
	interval := w.WriteInterval
	if interval <= 0 {
		interval = time.Second
	}
	checkAccess := func() (*administration.Access, bool) {
		access, err := authorizer.Check(ctx, op.ActorUserID, op.SessionHash, op.Organization)
		if err != nil {
			remainingCode = accessFailureCode(err)
			return nil, false
		}
		if !access.CanManage {
			if access.Reason != nil {
				remainingCode = allowedAccessCode(*access.Reason)
			}
			return nil, false
		}
		if access.InstallationID != op.InstallationID || access.AccountID != op.AccountID {
			remainingCode = "organization_not_found"
			return nil, false
		}
		return access, true
	}
	cancelled := func() (bool, error) {
		var requested bool
		err := withWorker(func(tx pgx.Tx) error {
			var err error
			requested, err = adminstore.CancellationRequested(ctx, tx, id)
			return err
		})
		if requested {
			remainingCode = "cancelled"
		}
		return requested, err
	}
	for position, target := range op.Results {
		if stop, err := cancelled(); err != nil {
			return errExecution
		} else if stop {
			return nil
		}
		access, ok := checkAccess()
		if !ok || ctx.Err() != nil {
			return nil
		}
		prepared, outcome, err := w.precheck(ctx, &op, access, target)
		if err != nil {
			return errExecution
		}
		if ctx.Err() != nil {
			return nil
		}
		if op.Mode == administration.ModePlan {
			prediction := outcome
			if prediction.status == "" && !prediction.stop {
				prediction = prepared.prediction
			}
			if prediction.status != "" {
				if err := withWorker(func(tx pgx.Tx) error {
					return adminstore.SetPrediction(ctx, tx, id, position, prediction.status, prediction.code)
				}); err != nil {
					return errExecution
				}
			}
		} else {
			if outcome.status == "" && !outcome.stop {
				// Pace only writes, then recheck the exact current session, grant, live
				// installation and Owner AFTER every potentially slow precondition.
				if err := wait(ctx, interval); err != nil {
					return nil
				}
				if stop, err := cancelled(); err != nil {
					return errExecution
				} else if stop {
					return nil
				}
				access, ok = checkAccess()
				if !ok || ctx.Err() != nil {
					return nil
				}
				if err := withWorker(func(tx pgx.Tx) error {
					return adminstore.StartTarget(ctx, tx, id, position)
				}); err != nil {
					if stop, checkErr := cancelled(); checkErr == nil && stop {
						return nil
					}
					return errExecution
				}
				outcome = w.writeTarget(ctx, &op, access, prepared)
			}
			if ctx.Err() != nil {
				return nil
			}
			if outcome.status != "" {
				err := withWorker(func(tx pgx.Tx) error {
					if err := adminstore.FinishTarget(ctx, tx, id, position, outcome.status, outcome.code, outcome.resultID, outcome.resultSlug); err != nil {
						return err
					}
					if outcome.status != "succeeded" && outcome.status != "invited" {
						return nil
					}
					client, err := execution.InsertClient(ctx, w.Pool)
					if err != nil {
						return err
					}
					_, err = client.InsertTx(ctx, tx, queue.SyncPeople{InstallationID: op.InstallationID}, nil)
					return err
				})
				if err != nil {
					return errExecution
				}
			}
		}
		if outcome.stop {
			remainingCode = outcome.code
			if outcome.remainingCode != "" {
				remainingCode = outcome.remainingCode
			}
			return nil
		}
	}
	if op.Mode == administration.ModePlan {
		if err := withWorker(func(tx pgx.Tx) error {
			return adminstore.MarkPlanReady(ctx, tx, id)
		}); err != nil {
			if stop, checkErr := cancelled(); checkErr == nil && stop {
				return nil
			}
			return errExecution
		}
		finalized = true
		return nil
	}
	if err := withWorker(func(tx pgx.Tx) error {
		return adminstore.FinalizeOperation(ctx, tx, id, "completed", "")
	}); err != nil {
		return errExecution
	}
	finalized = true
	return nil
}

func wait(ctx context.Context, interval time.Duration) error {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func accessFailureCode(err error) string {
	if accessErr, ok := errors.AsType[*administration.AccessError](err); ok {
		return allowedAccessCode(accessErr.Code)
	}
	return "github_unavailable"
}

func allowedAccessCode(code string) string {
	switch code {
	case "session_expired", "organization_not_found", "github_reauthentication_required", "not_owner",
		"members_permission_required", "unsupported_account", "installation_suspended", "github_rate_limited", "github_unavailable", "github_forbidden":
		return code
	default:
		return "github_unavailable"
	}
}
