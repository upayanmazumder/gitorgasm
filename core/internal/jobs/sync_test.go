package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestSyncMirrorsRepositoriesAndTombstonesRemoved(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	w := &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}

	if err := work(t, w); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
		t.Fatalf("active repos = %v", got)
	}
	var seen int
	var lastErr *string
	if err := pool.QueryRow(t.Context(), `SELECT repositories_seen, last_error FROM sync_state WHERE installation_id = $1`, instID).Scan(&seen, &lastErr); err != nil {
		t.Fatal(err)
	}
	if seen != 3 || lastErr != nil {
		t.Fatalf("sync_state seen=%d err=%v", seen, lastErr)
	}
	// "removed" was already known, so this is not a first sync: members hear about the change.
	if got := notifyJobs(t, pool, "org_repositories_changed"); len(got) != 1 {
		t.Fatalf("repository change notifications = %v, want one", got)
	} else {
		for key, body := range got {
			if !strings.HasPrefix(key, "repos:") || body != "3 repositories added, 1 removed." {
				t.Fatalf("repository change notification %q: %q", key, body)
			}
		}
	}

	// A second run is idempotent and reuses the cached installation token.
	mints := f.tokenMints.Load()
	if err := work(t, w); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if got := activeRepos(t, pool); len(got) != 3 {
		t.Fatalf("after second sync = %v", got)
	}
	if got := notifyJobs(t, pool, "org_repositories_changed"); len(got) != 1 {
		t.Fatalf("an unchanged pass notified again: %v", got)
	}
	if n := f.tokenMints.Load(); n != mints {
		t.Fatalf("token mints = %d, want the cached %d", n, mints)
	}
}

func TestSyncSnoozesOnRateLimitWithoutTombstoning(t *testing.T) {
	f := &fakeGitHub{rateLimitPage: 2}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now})

	var snooze *river.JobSnoozeError
	if !errors.As(err, &snooze) || snooze.Duration < time.Minute || snooze.Duration > 3*time.Minute {
		t.Fatalf("err = %v, want snooze until the rate-limit reset", err)
	}
	// A partial pass must not delete repositories it did not reach.
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,removed,web" {
		t.Fatalf("active repos = %v", got)
	}
	var lastErr *string
	if err := pool.QueryRow(t.Context(), `SELECT last_error FROM sync_state WHERE installation_id = $1`, instID).Scan(&lastErr); err != nil {
		t.Fatal(err)
	}
	if lastErr == nil || *lastErr != "github_rate_limited" {
		t.Fatalf("last_error = %v", lastErr)
	}
}

func TestSyncDropsPublicSnapshotWhenLaterPageFails(t *testing.T) {
	f := &fakeGitHub{rateLimitPage: 2}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	ctx := t.Context()
	// Repository 100 (api) is public here and private on the first GitHub page.
	if _, err := pool.Exec(ctx, `INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (100, $1, 100, 'api', 'acme/api', false, false, false, now() - interval '1 hour')`, instID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation, data_as_of, input_version)
		VALUES ($1, 1, 1, now(), 3)`, instID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES ($1, 1, 'public', '{"contributors":[],"repositories":[]}')`, instID); err != nil {
		t.Fatal(err)
	}
	w := &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}
	var snooze *river.JobSnoozeError
	if err := work(t, w); !errors.As(err, &snooze) {
		t.Fatalf("err = %v, want snooze from the failing second page", err)
	}
	var private bool
	var snapshots int
	if err := pool.QueryRow(ctx, `SELECT private FROM repositories WHERE github_id = 100`).Scan(&private); err != nil || !private {
		t.Fatalf("first page did not commit the private change: private=%v err=%v", private, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = $1 AND query_key = 'public'`, instID).Scan(&snapshots); err != nil || snapshots != 0 {
		t.Fatalf("public snapshots after failed pass = %d (%v), want 0", snapshots, err)
	}
	// A scoring job that read the repositories while public must not republish them.
	var generation int64
	if err := pool.QueryRow(ctx, `SELECT generation FROM scoring_state WHERE installation_id = $1`, instID).Scan(&generation); err != nil || generation <= 1 {
		t.Fatalf("scoring generation after failed pass = %d (%v), want it bumped past 1", generation, err)
	}
	err := store.WithWorker(ctx, testdb.Worker(t, pool), instID, func(tx pgx.Tx) error {
		return scores.StoreWorkerPublicSnapshot(ctx, tx, instID, 1, time.Now(), json.RawMessage(`{"contributors":[],"repositories":[]}`))
	})
	if !errors.Is(err, scores.ErrStaleGeneration) {
		t.Fatalf("stale public snapshot err = %v, want ErrStaleGeneration", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = $1 AND query_key = 'public'`, instID).Scan(&snapshots); err != nil || snapshots != 0 {
		t.Fatalf("public snapshots after stale write = %d (%v), want 0", snapshots, err)
	}
}

func TestConcurrentSyncOfSameInstallationIsDeferred(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	ctx := t.Context()
	holder, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended('gitorgasm:sync_installation:' || $1::bigint::text, 0))`, instID); err != nil {
		t.Fatal(err)
	}
	err = work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now})
	if _, ok := errors.AsType[*river.JobSnoozeError](err); !ok {
		t.Fatalf("err = %v, want snooze while another pass holds the lock", err)
	}
	if f.tokenMints.Load() != 0 {
		t.Fatal("the deferred pass called GitHub")
	}
}

func TestSyncMarksUninstalledInstallationDeleted(t *testing.T) {
	f := &fakeGitHub{gone: true}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	if _, err := pool.Exec(t.Context(), `WITH added AS (
		INSERT INTO users (github_id, login) VALUES (1, 'first'), (2, 'second') RETURNING id)
		INSERT INTO user_installations (user_id, installation_id) SELECT id, $1 FROM added`, instID); err != nil {
		t.Fatal(err)
	}
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var active int
	err := pool.QueryRow(t.Context(), `SELECT count(*) FROM installations WHERE deleted_at IS NULL AND suspended_at IS NULL`).Scan(&active)
	if err != nil || active != 0 {
		t.Fatalf("active installations = %d (%v), want none", active, err)
	}
	var grants int
	var finished *time.Time
	var code *string
	if err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM user_installations WHERE installation_id = $1),
		last_finished_at, last_error_code FROM sync_state WHERE installation_id = $1`, instID).Scan(&grants, &finished, &code); err != nil {
		t.Fatal(err)
	}
	if grants != 0 || finished == nil || code == nil || *code != "installation_not_found" {
		t.Fatalf("uninstall grants=%d finished=%v code=%v", grants, finished, code)
	}
	// A permanent failure notifies at once, keyed by code and day.
	if got := notifyJobs(t, pool, "org_sync_failed"); len(got) != 1 {
		t.Fatalf("sync failure notifications = %v, want one", got)
	} else {
		for key := range got {
			if !strings.HasPrefix(key, "sync_failed:"+strconv.FormatInt(instID, 10)+":installation_not_found:") {
				t.Fatalf("sync failure dedupe key = %q", key)
			}
		}
	}
}

func TestSyncInitialFetchFailureFinishesAttemptAndPreservesSuccess(t *testing.T) {
	f := &fakeGitHub{installationStatus: 500}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	ctx := t.Context()
	previous := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	if _, err := pool.Exec(ctx, `INSERT INTO sync_state (installation_id,last_succeeded_at,last_finished_at)
		VALUES ($1,$2,$2)`, instID, previous); err != nil {
		t.Fatal(err)
	}
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}); err == nil {
		t.Fatal("initial GitHub failure was accepted")
	}
	var started, finished, succeeded *time.Time
	var code, text *string
	if err := pool.QueryRow(ctx, `SELECT last_started_at,last_finished_at,last_succeeded_at,last_error_code,last_error
		FROM sync_state WHERE installation_id=$1`, instID).Scan(&started, &finished, &succeeded, &code, &text); err != nil {
		t.Fatal(err)
	}
	if started == nil || finished == nil || finished.Before(*started) || succeeded == nil || !succeeded.Equal(previous) ||
		code == nil || *code != "github_unavailable" || text == nil || *text != "github_unavailable" {
		t.Fatalf("attempt started=%v finished=%v success=%v code=%v text=%v", started, finished, succeeded, code, text)
	}
	if got := activeRepos(t, pool); len(got) != 1 || got[0] != "removed" {
		t.Fatalf("failed initial fetch changed repositories: %v", got)
	}
	if f.tokenMints.Load() != 0 {
		t.Fatal("initial fetch failure continued into repository collection")
	}
	// A transient failure that River will retry does not notify yet.
	if got := notifyJobs(t, pool, "org_sync_failed"); len(got) != 0 {
		t.Fatalf("retryable failure notified: %v", got)
	}
}

func TestSyncPublishesWithSingleWorkerConnection(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	cfg := testdb.Worker(t, pool).Config()
	cfg.MaxConns = 1
	workerPool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(workerPool.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	worker := &sync.Worker{Pool: workerPool, Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}
	if err := worker.Work(ctx, &river.Job[queue.SyncInstallation]{Args: queue.SyncInstallation{InstallationID: instID}}); err != nil {
		t.Fatalf("sync holding the only worker connection: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
		t.Fatalf("single-connection publication repositories = %v", got)
	}
	var full, people, incremental int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind = 'ingest_contributions'),
		count(*) FILTER (WHERE kind = 'sync_people'), count(*) FILTER (WHERE kind = 'ingest_incremental')
		FROM river_job WHERE args->>'installation_id' = $1::bigint::text`, instID).Scan(&full, &people, &incremental); err != nil {
		t.Fatal(err)
	}
	if full != 1 || people != 1 || incremental != 0 {
		t.Fatalf("followups without dirty work: full=%d people=%d incremental=%d", full, people, incremental)
	}

	const apiRepoID = 100 // acme/api from the first fake GitHub repository page
	// Recover durable work even when there is no queued incremental job.
	if err := contributions.MarkDirtySource(ctx, pool, instID, apiRepoID, "commits", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if err := worker.Work(ctx, &river.Job[queue.SyncInstallation]{Args: queue.SyncInstallation{InstallationID: instID}}); err != nil {
		t.Fatalf("sync with dirty work: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'ingest_incremental'
		AND args->>'installation_id' = $1::bigint::text`, instID).Scan(&incremental); err != nil || incremental != 1 {
		t.Fatalf("incremental jobs for durable work = %d, %v", incremental, err)
	}
}

func TestReleaseTransferredRepositoriesRefusesWorkerWithoutTenantContext(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization'), (200, 'target', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all'), (20, 200, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (500, 10, 100, 'moved', 'acme/moved', false, false, false, now())`); err != nil {
		t.Fatal(err)
	}
	_, err := testdb.Worker(t, pool).Exec(ctx, `SELECT public.app_release_transferred_repositories(20, ARRAY[500]::bigint[])`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("worker without app.installation_id: err = %v, want SQLSTATE 42501", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM repositories WHERE github_id = 500`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("repository survived = %d (%v), want 1", n, err)
	}
}

func TestSyncTransfersRepositoryAcrossTenantsUnderRLS(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	ctx := t.Context()
	if err := tenancy.UpsertInstallation(ctx, pool, &models.Installation{
		ID: instID, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (200, 'target', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (20, 200, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (500, 10, 100, 'moved', 'acme/moved', false, false, false, now());
		INSERT INTO scoring_state (installation_id, generation, scored_generation, data_as_of, input_version)
		VALUES (10, 1, 1, now(), 3);
		INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES (10, 1, 'public', '{"contributors":[],"repositories":[]}');
	`); err != nil {
		t.Fatal(err)
	}
	worker := testdb.Worker(t, pool)
	transferErr := make(chan error, 1)
	if err := store.WithWorker(ctx, worker, 10, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM scoring_state WHERE installation_id = 10 FOR UPDATE`); err != nil {
			return err
		}
		go func() {
			transferErr <- store.WithWorker(ctx, worker, 20, func(tx pgx.Tx) error {
				_, err := tenancy.SyncRepositoriesPage(ctx, tx, 20, []models.Repository{{
					ID: 500, Name: "moved", FullName: "target/moved", Owner: models.Owner{ID: 200},
				}}, time.Now().UTC(), []tenancy.HeldRepository{{RepositoryID: 500, Holder: 10}})
				return err
			})
		}()

		waitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			var blocked bool
			if err := pool.QueryRow(waitCtx, `SELECT EXISTS (
				SELECT FROM pg_stat_activity WHERE datname = current_database()
				AND $1 = ANY(pg_blocking_pids(pid))
			)`, int64(tx.Conn().PgConn().PID())).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				break
			}
			select {
			case <-waitCtx.Done():
				return waitCtx.Err()
			case <-ticker.C:
			}
		}
		// The transfer must not lock the public snapshot while it waits for scoring.
		var snapshot int
		return tx.QueryRow(ctx, `SELECT 1 FROM score_snapshots
			WHERE installation_id = 10 AND query_key = 'public' FOR UPDATE NOWAIT`).Scan(&snapshot)
	}); err != nil {
		t.Fatalf("transfer must wait for scoring before locking the public snapshot: %v", err)
	}
	if err := <-transferErr; err != nil {
		t.Fatalf("transfer upsert under RLS: %v", err)
	}
	var inst int64
	var pubCount int
	if err := pool.QueryRow(ctx, `SELECT installation_id FROM repositories WHERE github_id = 500`).Scan(&inst); err != nil || inst != 20 {
		t.Fatalf("transferred installation_id = %d (%v), want 20", inst, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = 10 AND query_key = 'public'`).Scan(&pubCount); err != nil || pubCount != 0 {
		t.Fatalf("old installation public snapshot count = %d (%v), want 0", pubCount, err)
	}
	var generation int64
	if err := pool.QueryRow(ctx, `SELECT generation FROM scoring_state WHERE installation_id = 10`).Scan(&generation); err != nil || generation <= 1 {
		t.Fatalf("old installation scoring generation = %d (%v), want it bumped past 1", generation, err)
	}
	err := store.WithWorker(ctx, worker, 10, func(tx pgx.Tx) error {
		return scores.StoreWorkerPublicSnapshot(ctx, tx, 10, 1, time.Now(), json.RawMessage(`{"contributors":[],"repositories":[]}`))
	})
	if !errors.Is(err, scores.ErrStaleGeneration) {
		t.Fatalf("stale public snapshot err = %v, want ErrStaleGeneration", err)
	}
}

func TestSyncBooksProvisionalScoreAfterFinishedBucket(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	ctx := t.Context()
	finished := queue.ProvisionalScoreBucketEnd(time.Now()).Add(-10 * time.Minute)
	if _, err := pool.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation, data_as_of, input_version, input_provisional, provisional_bucket)
		VALUES ($1, 2, 2, $2, $3, true, $2)`, instID, finished, contributions.InputVersion); err != nil {
		t.Fatal(err)
	}
	client, err := queue.NewInsertClient(pool)
	if err != nil {
		t.Fatal(err)
	}
	// The job of the stored bucket already scored generation 2.
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := client.InsertTx(ctx, tx, queue.ScoreProvisional{InstallationID: instID, Bucket: finished}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE river_job SET state = 'completed', attempted_at = now(), finalized_at = now() WHERE kind = $1`,
		queue.ScoreProvisional{}.Kind()); err != nil {
		t.Fatal(err)
	}
	// Removing a repository changes the scored input and bumps the generation.
	w := &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}
	if err := work(t, w); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var generation int64
	var stored time.Time
	var pending int
	if err := pool.QueryRow(ctx, `SELECT s.generation, s.provisional_bucket, (SELECT count(*) FROM river_job j WHERE j.kind = $2
			AND j.state <> 'completed' AND (j.args->>'bucket')::timestamptz = s.provisional_bucket)
		FROM scoring_state s WHERE s.installation_id = $1`, instID, queue.ScoreProvisional{}.Kind()).Scan(&generation, &stored, &pending); err != nil {
		t.Fatal(err)
	}
	if generation != 3 || !stored.After(finished) || pending != 1 {
		t.Fatalf("changed generation %d has no provisional score waiting: bucket=%s pending=%d", generation, stored, pending)
	}
}

// An uninstall recorded while the sync's installation read is in flight outlives the read.
func TestSyncKeepsRemovalRecordedDuringRead(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	revocations := webhooks.NewSystem(testdb.System(t, pool))
	f.duringRead = func() {
		if err := revocations.RevokeInstallation(t.Context(), instID); err != nil {
			t.Error(err)
		}
	}
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: revocations, GitHub: gh, Now: time.Now}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var deleted bool
	if err := pool.QueryRow(t.Context(), `SELECT deleted_at IS NOT NULL FROM installations WHERE github_id = $1`, instID).Scan(&deleted); err != nil {
		t.Fatal(err)
	}
	if !deleted || f.repositoryLists.Load() != 0 {
		t.Fatalf("deleted=%v repository lists=%d, want the removal kept and no listing", deleted, f.repositoryLists.Load())
	}
}

// A suspension recorded while the sync's installation read is in flight outlives the read.
func TestSyncKeepsSuspensionRecordedDuringRead(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	f.duringRead = func() {
		if err := tenancy.SuspendInstallation(t.Context(), pool, instID, time.Now()); err != nil {
			t.Error(err)
		}
	}
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var suspended bool
	if err := pool.QueryRow(t.Context(), `SELECT suspended_at IS NOT NULL FROM installations WHERE github_id = $1`, instID).Scan(&suspended); err != nil {
		t.Fatal(err)
	}
	if !suspended || f.repositoryLists.Load() != 0 {
		t.Fatalf("suspended=%v repository lists=%d, want the suspension kept and no listing", suspended, f.repositoryLists.Load())
	}
}

// A removal and suspension recorded before the read are lifted when GitHub shows the installation live.
func TestSyncLiftsRestrictionSeenBeforeRead(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	if _, err := pool.Exec(t.Context(), `UPDATE installations SET deleted_at = now() - interval '1 hour',
		suspended_at = now() - interval '1 hour' WHERE github_id = $1`, instID); err != nil {
		t.Fatal(err)
	}
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var restricted bool
	if err := pool.QueryRow(t.Context(), `SELECT deleted_at IS NOT NULL OR suspended_at IS NOT NULL FROM installations WHERE github_id = $1`, instID).Scan(&restricted); err != nil {
		t.Fatal(err)
	}
	if restricted || f.repositoryLists.Load() == 0 {
		t.Fatalf("restricted=%v repository lists=%d, want the installation live and listed", restricted, f.repositoryLists.Load())
	}
}

// A newer suspension recorded during the read outlives a sync that started from an older one.
func TestSyncKeepsNewerSuspensionRecordedDuringRead(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	first := time.Now().Add(-time.Hour).UTC().Truncate(time.Microsecond)
	second := first.Add(30 * time.Minute)
	// The first suspension stays recorded: the unsuspend webhook that follows only enqueues this sync.
	if err := tenancy.SuspendInstallation(t.Context(), pool, instID, first); err != nil {
		t.Fatal(err)
	}
	f.duringRead = func() {
		if err := tenancy.SuspendInstallation(t.Context(), pool, instID, second); err != nil {
			t.Error(err)
		}
	}
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var suspendedAt *time.Time
	if err := pool.QueryRow(t.Context(), `SELECT suspended_at FROM installations WHERE github_id = $1`, instID).Scan(&suspendedAt); err != nil {
		t.Fatal(err)
	}
	if suspendedAt == nil || !suspendedAt.Equal(second) || f.repositoryLists.Load() != 0 {
		t.Fatalf("suspended_at=%v repository lists=%d, want %v kept and no listing", suspendedAt, f.repositoryLists.Load(), second)
	}
}

// A suspension records the newest time it is given and never moves back to an older one.
func TestSuspendInstallationKeepsNewestTime(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	first := time.Now().Add(-time.Hour).UTC().Truncate(time.Microsecond)
	for _, at := range []time.Time{first, first.Add(time.Minute), first} {
		if err := tenancy.SuspendInstallation(t.Context(), pool, instID, at); err != nil {
			t.Fatal(err)
		}
	}
	var suspendedAt time.Time
	if err := pool.QueryRow(t.Context(), `SELECT suspended_at FROM installations WHERE github_id = $1`, instID).Scan(&suspendedAt); err != nil {
		t.Fatal(err)
	}
	if !suspendedAt.Equal(first.Add(time.Minute)) {
		t.Fatalf("suspended_at=%v, want %v", suspendedAt, first.Add(time.Minute))
	}
}

// When a suspension recorded during the read is kept over GitHub's live answer, a later pass re-reads it.
func TestSyncSchedulesRecheckAfterKeepingSuspension(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	f.duringRead = func() {
		if err := tenancy.SuspendInstallation(t.Context(), pool, instID, time.Now()); err != nil {
			t.Error(err)
		}
	}
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var scheduled bool
	if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM river_job WHERE kind = 'sync_installation'
		AND (args->>'installation_id')::bigint = $1 AND state = 'scheduled' AND scheduled_at > now())`, instID).Scan(&scheduled); err != nil {
		t.Fatal(err)
	}
	if !scheduled {
		t.Fatal("no later sync was scheduled to re-read the kept suspension")
	}
}
