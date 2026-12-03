package jobs_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestIncrementalFailureCode(t *testing.T) {
	f := &fakeGitHub{contributions: true}
	pool, gh := setup(t, f)
	worker := testdb.Worker(t, pool)
	seedStale(t, pool)
	if err := work(t, &sync.Worker{Pool: worker, GitHub: gh}); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	const apiRepoID = 100 // acme/api from the first fake GitHub repository page
	if err := contributions.MarkDirtySource(ctx, pool, instID, apiRepoID, "commits", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	ingester := &incremental.Worker{Pool: worker, GitHub: gh, Now: time.Now}
	job := &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}}

	f.setRepoStatus("api", http.StatusBadGateway)
	assertTransientIngestionFailure(t, pool, ingester.Work(ctx, job))
	if state := scoringState(t, pool); state.Generation != 0 || !state.PendingWork || !state.IngestionFailed {
		t.Fatalf("failure must leave the source pending without publishing: %+v", state)
	}

	f.setRepoStatus("api", 0)
	if err := ingester.Work(ctx, job); err != nil {
		t.Fatalf("retry incremental ingestion: %v", err)
	}
	if state := scoringState(t, pool); state.Generation != 1 || state.PendingWork || state.LastIngestedAt != nil {
		t.Fatalf("retry must publish the source without advancing full coverage: %+v", state)
	}
	if got := eventCount(t, pool); got != 1 {
		t.Fatalf("published events = %d, want 1", got)
	}
}
