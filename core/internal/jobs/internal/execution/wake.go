package execution

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// EnsureIncrementalWake queues the installation's incremental drain to start by at, unless a queued job
// already does. A zero at means now. Call it last in the transaction that records the dirty work, then commit:
// a locked due job also holds up River's scheduler. A running job, one queued to start after at, or one on its
// last attempt is not counted, because it may already have made its last claim or may be discarded.
func EnsureIncrementalWake(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64, at time.Time) error {
	return ensureIncrementalWake(ctx, tx, client, installationID, time.Time{}, at, at)
}

const (
	// deadlineSlack lets a wake that starts up to one second before a retry time count for it.
	deadlineSlack = time.Second
	// deadlineLate lets a wake that starts up to a minute after a retry time count for it.
	deadlineLate = time.Minute
)

// EnsureIncrementalWakeAt is EnsureIncrementalWake for a future deadline: a queued job counts only if it starts
// between one second before and one minute after it, since an earlier one may snooze past the deadline. After a job
// queued within the minute before, a new one starts a minute after that job, so a burst of retries queues one per minute.
func EnsureIncrementalWakeAt(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64, at time.Time) error {
	return ensureIncrementalWake(ctx, tx, client, installationID, at.Add(-deadlineSlack), at.Add(deadlineLate), at)
}

// EnsureIncrementalWakeNear is EnsureIncrementalWake for a future time that also counts a job starting up to a
// minute after it.
func EnsureIncrementalWakeNear(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64, at time.Time) error {
	return ensureIncrementalWake(ctx, tx, client, installationID, time.Time{}, at.Add(deadlineLate), at)
}

// ensureIncrementalWake locks a queued job that starts between from and by, or queues one to start at at, or a minute
// after the latest job queued between a minute before at and from, if that is later.
func ensureIncrementalWake(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64, from, by, at time.Time) error {
	job := queue.IngestIncremental{InstallationID: installationID}
	if err := contributions.LockIngestionWakes(ctx, tx, installationID, job.Kind()); err != nil {
		return err
	}
	// The queued job stays locked until commit, so River cannot start it before this transaction's work is visible.
	queued, err := contributions.LockQueuedIngestionJobBetween(ctx, tx, installationID, job.Kind(), queue.GitHub, from, by)
	if err != nil || queued {
		return err
	}
	if earlier := at.Add(-deadlineLate); from.After(earlier) {
		latest, err := contributions.LatestQueuedIngestionJobBetween(ctx, tx, installationID, job.Kind(), queue.GitHub, earlier, from)
		if err != nil {
			return err
		}
		if latest != nil && latest.Add(deadlineLate).After(at) {
			at = latest.Add(deadlineLate)
		}
	}
	opts := job.InsertOpts()
	opts.ScheduledAt = at
	_, err = client.InsertTx(ctx, tx, job, &opts)
	return err
}

// IncrementalRetry leaves, under the same lock as EnsureIncrementalWake, one drain of the installation that starts
// by the given time, so a job that cannot take the installation lock can end: a queued one that does, else this job
// snoozed when no other job of the installation runs, else one new job, so contenders that start together leave one.
func IncrementalRetry(ctx context.Context, conn *pgxpool.Conn, client *river.Client[pgx.Tx], installationID, self int64, by time.Time) error {
	job := queue.IngestIncremental{InstallationID: installationID}
	snooze := false
	err := WithWorkerConn(ctx, conn, installationID, func(tx pgx.Tx) error {
		if err := contributions.LockIngestionWakes(ctx, tx, installationID, job.Kind()); err != nil {
			return err
		}
		// A contender that starts with this one is running too, so it never reads this one as the only job left.
		other, err := contributions.OtherRunningIngestionJob(ctx, tx, installationID, job.Kind(), queue.GitHub, self)
		if err != nil {
			return err
		}
		if !other {
			queued, err := contributions.LockQueuedIngestionJobBy(ctx, tx, installationID, job.Kind(), queue.GitHub, by)
			snooze = err == nil && !queued
			return err
		}
		return EnsureIncrementalWake(ctx, tx, client, installationID, by)
	})
	if err != nil || !snooze {
		return err
	}
	// Snoozing the only contender keeps one waiting row instead of finishing one job per retry interval.
	return river.JobSnooze(max(time.Until(by), time.Second))
}
