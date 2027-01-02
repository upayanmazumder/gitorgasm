package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// Installation 10 (account 100, acme) runs the pass; 20 (account 200, target) and 30 (account 300, third)
// are the other installations a repository can move between.
var moveAccounts = map[int64]struct {
	account int64
	login   string
}{20: {200, "target"}, 30: {300, "third"}}

// seedMoveTenants stores installation 10 with its own repositories and the two other installations.
func seedMoveTenants(t *testing.T, pool *pgxpool.Pool, own ...listedRepo) {
	t.Helper()
	seedLive(t, pool, own...)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO accounts (github_id, login, type) VALUES (200, 'target', 'Organization'), (300, 'third', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (20, 200, 'all'), (30, 300, 'all');`); err != nil {
		t.Fatal(err)
	}
}

// otherPage is a page of installation inst's listing with the repository under its account.
func otherPage(inst, id int64, name string) []models.Repository {
	a := moveAccounts[inst]
	return []models.Repository{{ID: id, Name: name, FullName: a.login + "/" + name, Owner: models.Owner{ID: a.account}}}
}

// writeAs writes a page for inst through the worker role, releasing the given rows first.
func writeAs(t *testing.T, worker *pgxpool.Pool, inst int64, page []models.Repository, release ...tenancy.HeldRepository) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	if err := store.WithWorker(ctx, worker, inst, func(tx pgx.Tx) error {
		_, err := tenancy.SyncRepositoriesPage(ctx, tx, inst, page, time.Now().UTC(), release)
		return err
	}); err != nil {
		t.Errorf("write for installation %d: %v", inst, err)
	}
}

func addEvent(t *testing.T, pool *pgxpool.Pool, inst, repo int64) {
	t.Helper()
	if _, err := pool.Exec(context.WithoutCancel(t.Context()), `INSERT INTO contribution_events
		(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES ($1::bigint, $2::bigint, $1::bigint::text || ':commit:' || $2::bigint::text, 7, 'alice', 'commit', now() - interval '1 day', false, 'commits')`, inst, repo); err != nil {
		t.Errorf("event for %d in %d: %v", repo, inst, err)
	}
}

// holderOf returns the installation that stores the repository, or 0.
func holderOf(t *testing.T, pool *pgxpool.Pool, id int64) int64 {
	t.Helper()
	var inst int64
	err := pool.QueryRow(t.Context(), `SELECT installation_id FROM repositories WHERE github_id = $1`, id).Scan(&inst)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func eventsOf(t *testing.T, pool *pgxpool.Pool, inst, repo int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_events WHERE installation_id = $1 AND repository_id = $2`,
		inst, repo).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// repoBody is GitHub's answer for a repository with this ID under the given owner.
func repoBody(id, owner int64, fullName string) (int, string) {
	name := fullName[strings.IndexByte(fullName, '/')+1:]
	return http.StatusOK, fmt.Sprintf(`{"id":%d,"name":%q,"full_name":%q,"owner":{"id":%d,"login":"x"},"private":true}`, id, name, fullName, owner)
}

func notFound() (int, string) { return http.StatusNotFound, `{"message":"Not Found"}` }

// retryable reports an error that River retries rather than cancels.
func retryable(err error) bool {
	var cancel *river.JobCancelError
	return err != nil && !errors.As(err, &cancel)
}

// A page listed before a repository moved leaves the new owner's row and contributions alone, whether
// the new owner wrote the row before this pass began or while it ran.
func TestSyncStalePageLeavesMovedRepositoryWithNewOwner(t *testing.T) {
	for _, during := range []bool{false, true} {
		t.Run(map[bool]string{false: "written_before_the_pass", true: "written_during_the_pass"}[during], func(t *testing.T) {
			moved, own := listedRepo{500, "moved"}, listedRepo{501, "own"}
			f := &fakeGitHub{}
			pool, gh := setup(t, f)
			worker := testdb.Worker(t, pool)
			f.repoAnswer = func(fullName string) (int, string) {
				if during {
					// GitHub now reports the repository under its new owner.
					return repoBody(500, 200, "target/moved")
				}
				return notFound()
			}
			var moves atomic.Int32
			f.listing = func(call int32, _ int) (string, bool) {
				if during && moves.Add(1) == 1 {
					writeAs(t, worker, 20, otherPage(20, 500, "moved"), tenancy.HeldRepository{RepositoryID: 500, Holder: instID})
					addEvent(t, pool, 20, 500)
				}
				return repoPage(t, 2, moved, own), false
			}
			if during {
				seedMoveTenants(t, pool, moved, own)
			} else {
				seedMoveTenants(t, pool, own)
				writeAs(t, worker, 20, otherPage(20, 500, "moved"))
				addEvent(t, pool, 20, 500)
			}
			if err := workAttempt(t, syncWorker(t, pool, gh), 1); err != nil {
				t.Fatalf("stale pass: %v", err)
			}
			if got := holderOf(t, pool, 500); got != 20 {
				t.Fatalf("moved repository belongs to %d, want the new owner 20", got)
			}
			if n := eventsOf(t, pool, 20, 500); n != 1 {
				t.Fatalf("new owner's contributions = %d, want 1", n)
			}
			if got := holderOf(t, pool, 501); got != instID {
				t.Fatalf("own repository belongs to %d, want %d", got, instID)
			}
			if n := f.repoGets.Load(); n != 1 {
				t.Fatalf("repository lookups = %d, want 1", n)
			}
		})
	}
}

// A new repository under the old name does not confirm a move: GitHub answers with another ID.
func TestSyncNameReuseDoesNotReleaseMovedRepository(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	worker := testdb.Worker(t, pool)
	seedMoveTenants(t, pool)
	writeAs(t, worker, 20, otherPage(20, 500, "moved"))
	addEvent(t, pool, 20, 500)
	// The listing still names 500 under the old name, which now belongs to the new repository 600.
	f.listing = func(int32, int) (string, bool) {
		return repoPage(t, 2, listedRepo{500, "moved"}, listedRepo{600, "moved"}), false
	}
	f.repoAnswer = func(string) (int, string) { return repoBody(600, 100, "acme/moved") }
	if err := workAttempt(t, syncWorker(t, pool, gh), 1); err != nil {
		t.Fatalf("pass: %v", err)
	}
	if got, n := holderOf(t, pool, 500), eventsOf(t, pool, 20, 500); got != 20 || n != 1 {
		t.Fatalf("moved repository = installation %d with %d contributions, want 20 with 1", got, n)
	}
	if got := holderOf(t, pool, 600); got != instID {
		t.Fatalf("new repository belongs to %d, want %d", got, instID)
	}
}

// A repository GitHub confirms under this installation's account moves in the first pass, also when the old
// owner's page wrote the row after this pass began.
func TestSyncConfirmedMoveSucceedsAtOnce(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(map[bool]string{false: "old_owner_wrote_before", true: "old_owner_wrote_after_the_pass_began"}[late], func(t *testing.T) {
			f := &fakeGitHub{}
			pool, gh := setup(t, f)
			worker := testdb.Worker(t, pool)
			seedMoveTenants(t, pool)
			oldOwnerPage := func() {
				writeAs(t, worker, 20, otherPage(20, 500, "moved"))
				addEvent(t, pool, 20, 500)
			}
			if !late {
				oldOwnerPage()
			}
			passStart := time.Now().UTC()
			var calls atomic.Int32
			var writtenAfterStart atomic.Bool
			f.listing = func(int32, int) (string, bool) {
				if late && calls.Add(1) == 1 {
					// The old owner's page writes the row while this pass is already listing.
					oldOwnerPage()
					var syncedAt time.Time
					if err := pool.QueryRow(context.WithoutCancel(t.Context()), `SELECT synced_at FROM repositories
						WHERE github_id = 500 AND installation_id = 20`).Scan(&syncedAt); err != nil {
						t.Errorf("old owner's row: %v", err)
					}
					writtenAfterStart.Store(syncedAt.After(passStart))
				}
				return repoPage(t, 1, listedRepo{500, "moved"}), false
			}
			f.repoAnswer = func(string) (int, string) { return repoBody(500, 100, "acme/moved") }
			if err := workAttempt(t, syncWorker(t, pool, gh), 1); err != nil {
				t.Fatalf("pass: %v", err)
			}
			if late && !writtenAfterStart.Load() {
				t.Fatal("the old owner's row was not written after the pass began")
			}
			// The old owner's row and its contributions are released and the page's row is written in this pass.
			var inst, owner int64
			var fullName string
			if err := pool.QueryRow(t.Context(), `SELECT installation_id, owner_id, full_name FROM repositories
				WHERE github_id = 500`).Scan(&inst, &owner, &fullName); err != nil {
				t.Fatalf("moved repository: %v", err)
			}
			if inst != instID || owner != 100 || fullName != "acme/moved" {
				t.Fatalf("moved repository = installation %d owner %d %q, want %d owner 100 %q", inst, owner, fullName,
					instID, "acme/moved")
			}
			if n := eventsOf(t, pool, 20, 500); n != 0 {
				t.Fatalf("old owner's contributions = %d, want 0 after the release", n)
			}
			if n := f.repoGets.Load(); n != 1 {
				t.Fatalf("repository lookups = %d, want 1", n)
			}
		})
	}
}

// When the holder changes after GitHub answered, the release removes nothing, the write fails under RLS
// and rolls back, and the retry asks GitHub again before it moves the repository.
func TestSyncHolderChangeAfterAnswerIsRetried(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	worker := testdb.Worker(t, pool)
	seedMoveTenants(t, pool)
	writeAs(t, worker, 20, otherPage(20, 500, "moved"))
	f.listing = func(int32, int) (string, bool) { return repoPage(t, 1, listedRepo{500, "moved"}), false }
	f.repoAnswer = func(string) (int, string) {
		if f.repoGets.Load() == 1 {
			// Installation 30 takes the repository over between this answer and the page's write.
			writeAs(t, worker, 30, otherPage(30, 500, "moved"), tenancy.HeldRepository{RepositoryID: 500, Holder: 20})
			addEvent(t, pool, 30, 500)
		}
		return repoBody(500, 100, "acme/moved")
	}
	w := syncWorker(t, pool, gh)
	err := workAttempt(t, w, 1)
	if !errors.Is(err, tenancy.ErrRepositoryHeldElsewhere) || !retryable(err) {
		t.Fatalf("first attempt: err = %v, want a retryable ErrRepositoryHeldElsewhere", err)
	}
	if got, n := holderOf(t, pool, 500), eventsOf(t, pool, 30, 500); got != 30 || n != 1 {
		t.Fatalf("after the first attempt repository = installation %d with %d contributions, want 30 with 1", got, n)
	}
	if err := workAttempt(t, w, 2); err != nil {
		t.Fatalf("second attempt: %v", err)
	}
	if n := f.repoGets.Load(); n != 2 {
		t.Fatalf("repository lookups = %d, want a new one on the retry", n)
	}
	if got := holderOf(t, pool, 500); got != instID {
		t.Fatalf("after the retry repository belongs to %d, want %d", got, instID)
	}
}

// A repository that had no row when the page read its holders, and that another installation stores
// before the write, is not released; the retry sees the holder and asks GitHub about it.
func TestSyncRepositoryStoredElsewhereBeforeWriteIsRetried(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	worker := testdb.Worker(t, pool)
	seedMoveTenants(t, pool)
	writeAs(t, worker, 20, otherPage(20, 501, "other"))
	f.listing = func(int32, int) (string, bool) {
		return repoPage(t, 2, listedRepo{500, "fresh"}, listedRepo{501, "other"}), false
	}
	var stored atomic.Bool
	f.repoAnswer = func(fullName string) (int, string) {
		if fullName == "acme/fresh" {
			// GitHub does not show this installation the repository installation 30 stored.
			return notFound()
		}
		if !stored.Swap(true) {
			writeAs(t, worker, 30, otherPage(30, 500, "fresh"))
			addEvent(t, pool, 30, 500)
		}
		return repoBody(501, 100, "acme/other")
	}
	w := syncWorker(t, pool, gh)
	err := workAttempt(t, w, 1)
	if !errors.Is(err, tenancy.ErrRepositoryHeldElsewhere) || !retryable(err) {
		t.Fatalf("first attempt: err = %v, want a retryable ErrRepositoryHeldElsewhere", err)
	}
	if got, n := holderOf(t, pool, 500), eventsOf(t, pool, 30, 500); got != 30 || n != 1 {
		t.Fatalf("stored repository = installation %d with %d contributions, want 30 with 1", got, n)
	}
	if got := holderOf(t, pool, 501); got != 20 {
		t.Fatalf("the failed page released 501 to %d, want it rolled back to 20", got)
	}
	if err := workAttempt(t, w, 2); err != nil {
		t.Fatalf("second attempt: %v", err)
	}
	if got, n := holderOf(t, pool, 500), eventsOf(t, pool, 30, 500); got != 30 || n != 1 {
		t.Fatalf("after the retry repository 500 = installation %d with %d contributions, want 30 with 1", got, n)
	}
	if got := holderOf(t, pool, 501); got != instID {
		t.Fatalf("after the retry repository 501 belongs to %d, want %d", got, instID)
	}
}

// A lookup that keeps failing fails the early attempts; from removalSettleAttempt on the row stays with its
// holder and the rest of the page is written.
func TestSyncFailingMoveLookupSettlesLater(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	worker := testdb.Worker(t, pool)
	seedMoveTenants(t, pool)
	writeAs(t, worker, 20, otherPage(20, 500, "moved"))
	f.listing = func(int32, int) (string, bool) {
		return repoPage(t, 2, listedRepo{500, "moved"}, listedRepo{502, "fresh"}), false
	}
	f.repoAnswer = func(string) (int, string) { return http.StatusBadGateway, `{"message":"lookup failure"}` }
	w := syncWorker(t, pool, gh)
	w.LookupTimeout = 2 * time.Second
	for attempt := 1; attempt <= 3; attempt++ {
		if err := workAttempt(t, w, attempt); !retryable(err) {
			t.Fatalf("attempt %d: err = %v, want a retryable failure", attempt, err)
		}
		if got, fresh := holderOf(t, pool, 500), holderOf(t, pool, 502); got != 20 || fresh != 0 {
			t.Fatalf("attempt %d: 500 in %d and 502 in %d, want 20 and none", attempt, got, fresh)
		}
	}
	if err := workAttempt(t, w, 4); err != nil {
		t.Fatalf("settling attempt: %v", err)
	}
	if got, fresh := holderOf(t, pool, 500), holderOf(t, pool, 502); got != 20 || fresh != instID {
		t.Fatalf("settling attempt: 500 in %d and 502 in %d, want 20 and %d", got, fresh, instID)
	}
}

// A page whose repositories no other installation holds asks GitHub nothing more.
func TestSyncWithoutHeldRepositoriesMakesNoLookup(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if n := f.repoGets.Load(); n != 0 {
		t.Fatalf("repository lookups = %d, want none", n)
	}
}

// The release checks the holder under the row lock: a row whose holder changes while the release waits stays.
func TestReleaseConfirmedTransfersRechecksHolderUnderLock(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	ctx := t.Context()
	worker := testdb.Worker(t, pool)
	seedMoveTenants(t, pool)
	writeAs(t, worker, 20, otherPage(20, 500, "moved"))
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE repositories SET installation_id = 30, owner_id = 300 WHERE github_id = 500`); err != nil {
		t.Fatal(err)
	}
	released := make(chan error, 1)
	go func() {
		released <- store.WithWorker(ctx, worker, instID, func(tx pgx.Tx) error {
			_, err := tenancy.SyncRepositoriesPage(ctx, tx, instID, pageOf(500), time.Now().UTC(),
				[]tenancy.HeldRepository{{RepositoryID: 500, Holder: 20}})
			return err
		})
	}()
	if err := waitUntilBlocking(ctx, pool, tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-released; !errors.Is(err, tenancy.ErrRepositoryHeldElsewhere) {
		t.Fatalf("release after the holder changed: err = %v, want ErrRepositoryHeldElsewhere", err)
	}
	if got := holderOf(t, pool, 500); got != 30 {
		t.Fatalf("repository belongs to %d, want 30", got)
	}
}

// Both new functions refuse a worker without this installation's tenant context.
func TestTransferGuardFunctionsRefuseOtherTenants(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	ctx := t.Context()
	worker := testdb.Worker(t, pool)
	seedMoveTenants(t, pool)
	writeAs(t, worker, 20, otherPage(20, 500, "moved"))
	for _, call := range []string{
		`SELECT count(*) FROM public.app_transferred_repository_holders(10, ARRAY[500]::bigint[])`,
		`SELECT count(*) FROM unnest(public.app_release_confirmed_transfers(10, ARRAY[500]::bigint[], ARRAY[20]::bigint[]))`,
	} {
		var n int
		err := worker.QueryRow(ctx, call).Scan(&n)
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "42501" {
			t.Fatalf("%s without tenant context: err = %v, want SQLSTATE 42501", call, err)
		}
		err = store.WithWorker(ctx, worker, 30, func(tx pgx.Tx) error { return tx.QueryRow(ctx, call).Scan(&n) })
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "42501" {
			t.Fatalf("%s as another tenant: err = %v, want SQLSTATE 42501", call, err)
		}
	}
	if got := holderOf(t, pool, 500); got != 20 {
		t.Fatalf("repository belongs to %d, want 20", got)
	}
}

func pageOf(ids ...int64) []models.Repository {
	page := make([]models.Repository, len(ids))
	for i, id := range ids {
		page[i] = models.Repository{ID: id, Name: "listed", FullName: "acme/listed", Owner: models.Owner{ID: 100}}
	}
	return page
}

// waitUntilBlocking returns once another backend waits on tx's locks.
func waitUntilBlocking(ctx context.Context, pool *pgxpool.Pool, tx pgx.Tx) error {
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		if err := pool.QueryRow(waitCtx, `SELECT EXISTS (
			SELECT FROM pg_stat_activity WHERE datname = current_database()
			AND $1 = ANY(pg_blocking_pids(pid)))`, int64(tx.Conn().PgConn().PID())).Scan(&blocked); err != nil {
			return err
		}
		if blocked {
			return nil
		}
		select {
		case <-waitCtx.Done():
			return waitCtx.Err()
		case <-ticker.C:
		}
	}
}
