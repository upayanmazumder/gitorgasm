// Package administration executes reviewed organization changes without replaying external writes.
package administration

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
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
