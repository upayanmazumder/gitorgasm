package jobs_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A changed default branch recollects the repository's whole commit history, so a commit reachable only
// from the old branch and older than the ordinary lookback stops counting.
func TestSyncRecollectsCommitHistoryWhenTheDefaultBranchChanges(t *testing.T) {
	f := &fakeGitHub{contributions: true}
	pool, gh := setup(t, f)
	worker := testdb.Worker(t, pool)
	ctx := t.Context()
	seedStale(t, pool)
	w := &sync.Worker{Pool: worker, Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}
	if err := work(t, w); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM river_job`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES ($1, $2, '100:commit:old-branch', 7, 'alice', 'commit', now() - interval '60 days', false, 'commits')`, instID, apiRepoID); err != nil {
		t.Fatal(err)
	}
	if err := work(t, w); err != nil {
		t.Fatalf("unchanged sync: %v", err)
	}
	if n := dirtyCount(t, pool); n != 0 {
		t.Fatalf("an unchanged branch queued %d sources", n)
	}
	wakes := func() (all, due int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE state = 'available' AND scheduled_at <= now())
			FROM river_job WHERE kind = 'ingest_incremental'`).Scan(&all, &due); err != nil {
			t.Fatal(err)
		}
		return all, due
	}
	if all, _ := wakes(); all != 0 {
		t.Fatalf("incremental wakes before the branch change = %d, want none", all)
	}
	f.defaultBranch.Store("trunk")
	// The second page is rate limited, so the sync stops before its follow-ups: the page itself books the drain.
	f.limitPage.Store(2)
	_ = work(t, w)
	if all, due := wakes(); all != 1 || due != 1 {
		t.Fatalf("incremental wakes = %d, due %d; want the recollection to book one due drain", all, due)
	}
	f.limitPage.Store(0)
	if _, err := pool.Exec(ctx, `DELETE FROM river_job WHERE kind <> 'ingest_incremental'`); err != nil {
		t.Fatal(err)
	}
	if err := work(t, w); err != nil {
		t.Fatalf("sync after the branch change: %v", err)
	}
	// A drain already queued serves a second recollection, which books no second one.
	f.defaultBranch.Store("release")
	if err := work(t, w); err != nil {
		t.Fatalf("sync after the second branch change: %v", err)
	}
	if all, due := wakes(); all != 1 || due != 1 {
		t.Fatalf("incremental wakes = %d, due %d; want the queued drain to serve the recollection", all, due)
	}
	rows, err := pool.Query(ctx, `SELECT repository_id FROM contribution_dirty_sources WHERE installation_id = $1 AND source_scope = 'commits' AND full_history ORDER BY 1`, instID)
	if err != nil {
		t.Fatal(err)
	}
	repos, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || !slices.Equal(repos, []int64{100, 101, 200}) {
		t.Fatalf("full-history commit sources = %v, %v; want every repository whose branch changed", repos, err)
	}
	drain := &incremental.Worker{Pool: worker, GitHub: gh, Now: time.Now}
	if err := drain.Work(ctx, &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}}); err != nil {
		t.Fatalf("drain: %v", err)
	}
	var old, current int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE event_id = '100:commit:old-branch'), count(*) FILTER (WHERE event_id = '100:commit:api-sha')
		FROM contribution_events WHERE installation_id = $1`, instID).Scan(&old, &current); err != nil {
		t.Fatal(err)
	}
	if old != 0 || current != 1 || dirtyCount(t, pool) != 0 {
		t.Fatalf("after the drain: old-branch commit %d, new-branch commit %d, dirty %d", old, current, dirtyCount(t, pool))
	}
}

func dirtyCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_dirty_sources WHERE installation_id = $1`, instID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
