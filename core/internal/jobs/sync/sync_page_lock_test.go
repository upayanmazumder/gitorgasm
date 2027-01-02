package sync

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A page that changes a default branch and a scored name takes scoring_state before the wake lock, in the same
// order as a publication, so a publication that holds scoring_state and then waits for the wake lock gets it.
func TestSyncPageTakesTheWakeLockAfterScoringState(t *testing.T) {
	owner := testdb.New(t)
	worker := testdb.Worker(t, owner)
	ctx := t.Context()
	if _, err := owner.Exec(ctx, `INSERT INTO accounts (github_id, login, type) VALUES (1, 'org', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, default_branch, synced_at)
		VALUES (30, 11, 1, 'old', 'org/old', false, false, false, 'main', now());
		INSERT INTO scoring_state (installation_id, generation) VALUES (11, 1)`); err != nil {
		t.Fatal(err)
	}
	client, err := queue.NewInsertClient(worker)
	if err != nil {
		t.Fatal(err)
	}
	publication, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = publication.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := publication.Exec(ctx, `UPDATE scoring_state SET generation = generation WHERE installation_id = 11`); err != nil {
		t.Fatal(err)
	}
	conn, err := worker.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	page := []models.Repository{{ID: 30, Name: "new", FullName: "org/new", Owner: models.Owner{ID: 1, Login: "org"}, DefaultBranch: "trunk"}}
	done := make(chan error, 1)
	go func() {
		var seen int
		var delta tenancy.RepositorySyncDelta
		done <- (&Worker{Pool: worker, Now: time.Now}).persistPage(ctx, conn, 11, client, time.Now(), &seen, &delta, newMoveChecks(1), page)
	}()
	waitBlockedBy(t, owner, publication)
	// The publication's next step takes the wake lock; the page must not hold it while it waits for scoring_state.
	if _, err := publication.Exec(ctx, `SET LOCAL lock_timeout = '3s'`); err != nil {
		t.Fatal(err)
	}
	if err := contributions.LockIngestionWakes(ctx, publication, 11, queue.IngestIncremental{}.Kind()); err != nil {
		t.Fatalf("publication waiting for the wake lock after scoring_state: %v", err)
	}
	if err := publication.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("page: %v", err)
	}
	var dirty, wakes int
	if err := owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM contribution_dirty_sources WHERE installation_id = 11 AND full_history),
		(SELECT count(*) FROM river_job WHERE kind = 'ingest_incremental')`).Scan(&dirty, &wakes); err != nil || dirty != 1 || wakes != 1 {
		t.Fatalf("full-history sources = %d, drain wakes = %d, %v; want the page to book one of each", dirty, wakes, err)
	}
}

// waitBlockedBy waits until another backend waits for a lock that tx holds.
func waitBlockedBy(t *testing.T, pool interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, tx pgx.Tx) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var blocked bool
		if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database()
			AND $1 = ANY(pg_blocking_pids(pid)))`, int64(tx.Conn().PgConn().PID())).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no backend waited for the held lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
