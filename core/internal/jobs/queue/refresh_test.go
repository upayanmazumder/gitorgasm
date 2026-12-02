package queue_test

import (
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestRefreshAfterCompletedPassCreatesNewWork(t *testing.T) {
	t.Parallel()
	for _, args := range []river.JobArgs{queue.SyncInstallation{InstallationID: 10}, queue.SyncPeople{InstallationID: 10}} {
		t.Run(args.Kind(), func(t *testing.T) {
			t.Parallel()
			pool := testdb.New(t)
			client, err := queue.NewInsertClient(pool)
			if err != nil {
				t.Fatal(err)
			}
			// Explicit scheduling keeps both requests in the same deduplication period.
			opts := &river.InsertOpts{ScheduledAt: time.Date(2031, time.January, 1, 12, 0, 1, 0, time.UTC)}
			first, err := client.Insert(t.Context(), args, opts)
			if err != nil {
				t.Fatal(err)
			}
			for _, state := range []string{"scheduled", "running"} {
				if _, err := pool.Exec(t.Context(), `UPDATE river_job SET state=$2::river_job_state,
					attempt=1,attempted_at=now() WHERE id=$1`, first.Job.ID, state); err != nil {
					t.Fatal(err)
				}
				duplicate, err := client.Insert(t.Context(), args, opts)
				if err != nil {
					t.Fatal(err)
				}
				if !duplicate.UniqueSkippedAsDuplicate || duplicate.Job.ID != first.Job.ID {
					t.Fatalf("%s refresh did not coalesce with live work", state)
				}
			}
			if _, err := pool.Exec(t.Context(), `UPDATE river_job SET state='completed',finalized_at=now() WHERE id=$1`, first.Job.ID); err != nil {
				t.Fatal(err)
			}
			next, err := client.Insert(t.Context(), args, opts)
			if err != nil {
				t.Fatal(err)
			}
			if next.UniqueSkippedAsDuplicate || next.Job.ID == first.Job.ID {
				t.Fatal("completed refresh swallowed a later request")
			}
		})
	}
}
