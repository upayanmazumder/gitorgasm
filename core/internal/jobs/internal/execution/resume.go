package execution

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// RequestFullPass makes sure a full pass of the installation is queued to start by startAt, with opts for a new
// one. A queued pass absorbs the request as LockQueuedFullPass says, including a coordinator snoozed between the
// rounds of an open run. A resume coordinator queued hours ahead to retry a blocked run neither absorbs it nor
// outlives it: the pass that covers the request resumes that run, so the resume coordinator is cancelled.
// cleared reports that the installation's access just worked, as after a successful sync: a coordinator that
// absorbs the request then counts any later block from now, so it resumes within minutes.
func RequestFullPass(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], id int64, startAt time.Time, opts *river.InsertOpts, cleared bool) error {
	full := queue.IngestContributions{InstallationID: id}
	queued, err := contributions.LockQueuedFullPass(ctx, tx, id, full.Kind(), queue.GitHub, startAt)
	if err != nil {
		return err
	}
	if !queued {
		if _, err := client.InsertTx(ctx, tx, full, opts); err != nil {
			return err
		}
	}
	resumes, err := contributions.LockPendingResumeJobs(ctx, tx, id, full.Kind(), queue.GitHub, startAt)
	if err != nil {
		return err
	}
	for _, job := range resumes {
		if _, err := client.JobCancelTx(ctx, tx, job); err != nil {
			return err
		}
	}
	if !cleared {
		return nil
	}
	return contributions.ForgetBlockedSince(ctx, tx, id, full.Kind(), queue.GitHub)
}
