package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestSyncCoalescesOnlyQueuedFullIngestion(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	worker := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	client, err := queue.NewInsertClient(pool)
	if err != nil {
		t.Fatal(err)
	}
	args := queue.IngestContributions{InstallationID: instID}

	for _, tc := range []struct {
		state       string
		wantNewJobs int
	}{
		{state: "available", wantNewJobs: 0},
		{state: "scheduled", wantNewJobs: 0},
		{state: "retryable", wantNewJobs: 0},
		{state: "pending", wantNewJobs: 1},
		{state: "running", wantNewJobs: 1},
		{state: "completed", wantNewJobs: 1},
	} {
		t.Run(tc.state, func(t *testing.T) {
			ctx := t.Context()
			if _, err := pool.Exec(ctx, `DELETE FROM river_job WHERE kind = $1`, args.Kind()); err != nil {
				t.Fatal(err)
			}
			// The old minute bucket must not prevent matching an earlier queued job.
			first, err := client.Insert(ctx, args, &river.InsertOpts{ScheduledAt: time.Now().Add(-time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `UPDATE river_job SET state = $2::river_job_state,
				attempted_at = CASE WHEN $2 IN ('scheduled', 'retryable', 'running', 'completed') THEN now() END,
				finalized_at = CASE WHEN $2 = 'completed' THEN now() END WHERE id = $1`, first.Job.ID, tc.state); err != nil {
				t.Fatal(err)
			}
			if err := work(t, worker); err != nil {
				t.Fatal(err)
			}
			var added int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1 AND id <> $2`, args.Kind(), first.Job.ID).Scan(&added); err != nil {
				t.Fatal(err)
			}
			if added != tc.wantNewJobs {
				t.Fatalf("new full ingestion jobs = %d, want %d", added, tc.wantNewJobs)
			}
		})
	}
}

func TestSyncSchedulesFullIngestionWhilePriorJobIsClaimed(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	worker := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	ctx := t.Context()
	if err := work(t, worker); err != nil {
		t.Fatal(err)
	}
	claim, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = claim.Rollback(context.Background()) }()
	args := queue.IngestContributions{InstallationID: instID}
	var runningID int64
	// Mirror River's fetch transition and leave it uncommitted: another snapshot still sees available.
	if err := claim.QueryRow(ctx, `UPDATE river_job SET state = 'running', attempt = 1, attempted_at = now()
		WHERE kind = $1 AND state = 'available' RETURNING id`, args.Kind()).Scan(&runningID); err != nil {
		t.Fatal(err)
	}
	if err := worker.Work(ctx, &river.Job[queue.SyncInstallation]{Args: queue.SyncInstallation{InstallationID: instID}}); err != nil {
		t.Fatalf("sync during a River claim: %v", err)
	}
	if err := claim.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var followups int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1 AND state = 'available' AND id <> $2`,
		args.Kind(), runningID).Scan(&followups); err != nil || followups != 1 {
		t.Fatalf("new runnable full ingestion jobs = %d, %v", followups, err)
	}
}

func TestSyncRecoversUnpublishedScoresWithoutDuplicatingActiveWork(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	ctx := t.Context()
	client, err := queue.NewInsertClient(pool)
	if err != nil {
		t.Fatal(err)
	}
	args := queue.ScoreOrganization{InstallationID: instID, Generation: 2}
	failed, err := client.Insert(ctx, args, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE river_job SET state = 'discarded', finalized_at = now() WHERE id = $1`, failed.Job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation) VALUES ($1, 2, 1)`, instID); err != nil {
		t.Fatal(err)
	}
	worker := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	for range 2 {
		if err := work(t, worker); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job
		WHERE kind = $1 AND state = 'available' AND args->>'installation_id' = $2::bigint::text AND args->>'generation' = '2'`,
		args.Kind(), instID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("runnable retry jobs for the unpublished generation = %d, %v", count, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE scoring_state SET generation = 3, scored_generation = 3 WHERE installation_id = $1`, instID); err != nil {
		t.Fatal(err)
	}
	if err := work(t, worker); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1 AND state = 'available'`,
		args.Kind()).Scan(&count); err != nil || count != 1 {
		t.Fatalf("runnable jobs after latest generation was published = %d, %v", count, err)
	}
}
