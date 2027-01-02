package ingest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

const publicationBatchSize = 25

// PublishReady publishes one bounded batch and books its score in the same transaction.
func PublishReady(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], runID, installationID int64, now func() time.Time) (int, error) {
	count, bucket, err := contributions.PublishContributionBatch(ctx, tx, runID, installationID,
		func() time.Time { return queue.ProvisionalScoreBucketEnd(now()) }, publicationBatchSize)
	if err != nil || bucket == nil {
		return count, err
	}
	_, err = client.InsertTx(ctx, tx, queue.ScoreProvisional{InstallationID: installationID, Bucket: *bucket}, nil)
	return count, err
}

func (w *Worker) ingest(ctx context.Context, conn *pgxpool.Conn, id, coordinatorID int64, blockedSince *time.Time) error {
	started := w.Now().UTC()
	var run *contributions.ContributionRun
	err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		if _, err := tenancy.WorkerInstallationLogin(ctx, tx, id); err != nil {
			return err
		}
		var err error
		run, err = contributions.OpenContributionRun(ctx, tx, id, started)
		if err != nil {
			return err
		}
		if run == nil {
			// One full pass per organization in any store.SyncGap, counted from the start of the last
			// finished pass, so no repository is collected twice inside it. Other organizations are unaffected.
			last, err := contributions.LastFullCollection(ctx, tx, id)
			if err != nil {
				return err
			}
			if contributions.CollectionWait(last, started) > 0 {
				// An early duplicate leaves a paused scoped attempt alone.
				return nil
			}
			if run, err = contributions.BeginContributionRun(ctx, tx, id, started); err != nil {
				return err
			}
		}
		// A due or open pass displaces a paused scoped attempt: nothing scoped runs under this exclusive lock,
		// its dirty revision stays pending, and no scoped cursor older than this pass resumes after it publishes.
		return contributions.AbandonScopedRuns(ctx, tx, id)
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("ingest: open run: %w", err)
	}
	if run == nil {
		return nil
	}

	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	publish := func() (int, error) {
		var published int
		err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			var err error
			published, err = PublishReady(ctx, tx, client, run.ID, id, w.Now)
			return err
		})
		return published, err
	}
	// Recover completed checkpoints before collecting more pages.
	for {
		if w.Now().Sub(started) > ingestBudget {
			return river.JobSnooze(time.Second)
		}
		n, err := publish()
		if err != nil {
			return fmt.Errorf("ingest: publish checkpoints: %w", err)
		}
		if n < publicationBatchSize {
			break
		}
	}

	var wait time.Duration
	err = execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var incomplete, blocked bool
		var err error
		wait, incomplete, blocked, err = DispatchRepositories(ctx, tx, client, run, coordinatorID)
		if err != nil || wait > 0 {
			return err
		}
		if blocked {
			return w.resumeLater(ctx, tx, client, run, blockedSince)
		}
		if incomplete {
			return nil
		}
		generation, err := contributions.PublishContributionRun(ctx, tx, run.ID, id)
		if err != nil {
			return err
		}
		if _, err := client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: generation}, nil); err != nil {
			return err
		}
		// Sources the pass asked to confirm one by one, and any that waited behind it, drain now.
		dirty, err := contributions.HasDirtySources(ctx, tx, id)
		if err != nil || !dirty {
			return err
		}
		return execution.EnsureIncrementalWake(ctx, tx, client, id, time.Time{})
	})
	if err != nil {
		return fmt.Errorf("ingest: dispatch repositories: %w", err)
	}
	if wait > 0 {
		return river.JobSnooze(wait)
	}
	return nil
}

// resumeWaitLimit is the longest wait before a blocked run is resumed.
const resumeWaitLimit = 6 * time.Hour

// resumeLater queues the coordinator that resumes repositories this one may no longer retry, unless one is
// already queued to start by then. A failure of one repository is skipped after its failure window, but an
// installation failure, such as a refused token, holds every repository until it clears. So the first resume
// waits for the repositories' cooldown, and each later one as long as the block has lasted, up to
// resumeWaitLimit: a short block resumes within minutes, and a lasting one a few times a day until the run's
// resume limit. blockedSince is when the coordinator that queued this one found the block, or nil. A
// repository checkpoint after it shows that the block cleared, so this block counts from now.
func (w *Worker) resumeLater(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], run *contributions.ContributionRun, blockedSince *time.Time) error {
	id := run.InstallationID
	now := w.Now()
	since := now
	if blockedSince != nil && blockedSince.Before(now) {
		progressed, err := contributions.RunProgressedSince(ctx, tx, run.ID, *blockedSince)
		if err != nil {
			return err
		}
		if !progressed {
			since = *blockedSince
		}
	}
	at := now.Add(min(max(contributions.RepositoryFailureCooldown, now.Sub(since)), resumeWaitLimit))
	full := queue.IngestContributions{InstallationID: id, BlockedSince: &since}
	queued, err := contributions.LockQueuedIngestionJobBy(ctx, tx, id, full.Kind(), queue.GitHub, at)
	if err != nil || queued {
		return err
	}
	_, err = client.InsertTx(ctx, tx, full, &river.InsertOpts{ScheduledAt: at})
	return err
}
