package ingest

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

const repositoryDispatchLimit = 2

// DispatchRepositories fills one installation's queue window. The caller holds LockKey exclusively.
// Commit before snoozing. A zero wait with incomplete set preserves the run for another coordinator; blocked
// reports that the only repositories left wait for another coordinator after this one's failed attempts.
func DispatchRepositories(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], run *contributions.ContributionRun, coordinatorID int64) (wait time.Duration, incomplete, blocked bool, err error) {
	window, err := contributions.PlanRepositoryDispatch(ctx, tx, run, coordinatorID, repositoryDispatchLimit,
		queue.IngestRepository{}.Kind(), queue.RepositoryIngestion)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, true, false, nil
	}
	if err != nil {
		return 0, false, false, err
	}
	for _, repositoryID := range window.Repositories {
		job, err := client.InsertTx(ctx, tx, queue.IngestRepository{
			InstallationID: run.InstallationID, RunID: run.ID, RepositoryID: repositoryID,
		}, nil)
		if err != nil {
			return 0, false, false, err
		}
		if err := contributions.AssignRepositoryDispatch(ctx, tx, run, repositoryID, coordinatorID, job.Job.ID); err != nil {
			return 0, false, false, err
		}
	}
	if len(window.Repositories) > 0 {
		return 2 * time.Second, true, false, nil
	}
	if window.LiveAt != nil {
		wait := max(2*time.Second, time.Until(*window.LiveAt))
		if window.Live < repositoryDispatchLimit && window.Deferred != nil {
			wait = min(wait, max(time.Second, time.Until(*window.Deferred)))
		}
		return wait, true, false, nil
	}
	if window.Deferred != nil {
		return max(time.Second, time.Until(*window.Deferred)), true, false, nil
	}
	return 0, window.Incomplete, window.Incomplete, nil
}
