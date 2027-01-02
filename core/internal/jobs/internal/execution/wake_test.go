package execution_test

import (
	"context"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func wakeClient(t *testing.T, pool *pgxpool.Pool) *river.Client[pgx.Tx] {
	t.Helper()
	client, err := queue.NewInsertClient(pool)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func ensureWake(ctx context.Context, pool *pgxpool.Pool, client *river.Client[pgx.Tx], id int64, at time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return execution.EnsureIncrementalWake(ctx, tx, client, id, at)
	})
}

// wakeStates lists the states of the installation's incremental jobs in scheduled order.
func wakeStates(t *testing.T, pool *pgxpool.Pool, id int64) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT state::text FROM river_job
		WHERE kind = 'ingest_incremental' AND args @> jsonb_build_object('installation_id', $1::bigint)
		ORDER BY scheduled_at, id`, id)
	if err != nil {
		t.Fatal(err)
	}
	states, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return states
}

func insertWakeJob(t *testing.T, pool *pgxpool.Pool, id int64, state string, scheduledAt time.Time) {
	t.Helper()
	attempt := 0
	if state == "running" {
		attempt = 1
	}
	insertWakeJobAttempt(t, pool, id, state, scheduledAt, attempt)
}

func insertWakeJobAttempt(t *testing.T, pool *pgxpool.Pool, id int64, state string, scheduledAt time.Time, attempt int) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `INSERT INTO river_job (kind, queue, args, state, scheduled_at, max_attempts, attempt, attempted_at)
		VALUES ('ingest_incremental', 'github', jsonb_build_object('installation_id', $1::bigint), $2::river_job_state, $3, 8,
			$4::smallint, CASE WHEN $4::smallint > 0 THEN now() END)`, id, state, scheduledAt, attempt); err != nil {
		t.Fatal(err)
	}
}

// holdWake runs the helper in a transaction left open for the caller, with a longer idle limit for the test.
func holdWake(t *testing.T, pool *pgxpool.Pool, client *river.Client[pgx.Tx], id int64) pgx.Tx {
	t.Helper()
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(ctx)) })
	if err := execution.EnsureIncrementalWake(ctx, tx, client, id, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SET LOCAL idle_in_transaction_session_timeout = '30s'`); err != nil {
		t.Fatal(err)
	}
	return tx
}

func fetchAvailable(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	res, err := riverpgxv5.New(pool).GetExecutor().JobGetAvailable(t.Context(), &riverdriver.JobGetAvailableParams{
		ClientID: "test", Kind: []string{"ingest_incremental"}, MaxAttemptedBy: 10, MaxToLock: 10, Queue: queue.GitHub,
	})
	if err != nil {
		t.Fatal(err)
	}
	return len(res.Jobs)
}

func equalStates(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// A producer waits for another's uncommitted wake and then sees it, instead of queuing a second job.
func TestEnsureIncrementalWakeSerializesProducers(t *testing.T) {
	owner := testdb.New(t)
	pool := testdb.Worker(t, owner)
	client := wakeClient(t, pool)
	ctx := t.Context()
	first, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(ctx) }()
	if err := execution.EnsureIncrementalWake(ctx, first, client, 7, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Exec(ctx, `SET LOCAL idle_in_transaction_session_timeout = '30s'`); err != nil {
		t.Fatal(err)
	}
	second := make(chan error, 1)
	go func() { second <- ensureWake(ctx, pool, client, 7, time.Time{}) }()

	// Wait until the second producer blocks behind the first, or fails the test by finishing first.
	waitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for blocked := false; !blocked; {
		if err := owner.QueryRow(waitCtx, `SELECT EXISTS (
			SELECT FROM pg_stat_activity WHERE datname = current_database() AND $1 = ANY(pg_blocking_pids(pid))
		)`, int64(first.Conn().PgConn().PID())).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err := <-second:
			t.Fatalf("second producer finished while the first was uncommitted: %v", err)
		case <-waitCtx.Done():
			t.Fatal(waitCtx.Err())
		case <-ticker.C:
		}
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if got := wakeStates(t, owner, 7); !equalStates(got, []string{"available"}) {
		t.Fatalf("incremental jobs = %v, want one available", got)
	}
}

// Only a queued job of the same installation that starts by the requested time covers a request.
func TestEnsureIncrementalWakeCountsOnlyJobsDueInTime(t *testing.T) {
	owner := testdb.New(t)
	pool := testdb.Worker(t, owner)
	client := wakeClient(t, pool)
	ctx := t.Context()
	now := time.Now().UTC()
	retryAt := now.Add(time.Hour)

	// A scheduled retry wake covers every later request, but not an immediate one.
	insertWakeJob(t, owner, 7, "scheduled", retryAt)
	for _, at := range []time.Time{retryAt, retryAt.Add(time.Minute), retryAt.Add(time.Hour)} {
		if err := ensureWake(ctx, pool, client, 7, at); err != nil {
			t.Fatal(err)
		}
	}
	if got := wakeStates(t, owner, 7); !equalStates(got, []string{"scheduled"}) {
		t.Fatalf("after later requests: %v, want only the retry wake", got)
	}
	if err := ensureWake(ctx, pool, client, 7, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := wakeStates(t, owner, 7); !equalStates(got, []string{"available", "scheduled"}) {
		t.Fatalf("after an immediate request: %v, want a new available job before the retry wake", got)
	}
	// The immediate job now covers a retry wake too.
	if err := ensureWake(ctx, pool, client, 7, retryAt); err != nil {
		t.Fatal(err)
	}
	if got := wakeStates(t, owner, 7); !equalStates(got, []string{"available", "scheduled"}) {
		t.Fatalf("after a second retry request: %v, want no new job", got)
	}

	// A running job may have made its last claim; a retryable one that is due still runs.
	insertWakeJob(t, owner, 8, "running", now.Add(-time.Minute))
	if err := ensureWake(ctx, pool, client, 8, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := wakeStates(t, owner, 8); !equalStates(got, []string{"running", "available"}) {
		t.Fatalf("beside a running job: %v, want a new available job", got)
	}
	insertWakeJob(t, owner, 9, "retryable", now.Add(-time.Minute))
	if err := ensureWake(ctx, pool, client, 9, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := wakeStates(t, owner, 9); !equalStates(got, []string{"retryable"}) {
		t.Fatalf("beside a due retryable job: %v, want no new job", got)
	}

	// Another installation's queued job never covers this one.
	if err := ensureWake(ctx, pool, client, 11, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := wakeStates(t, owner, 11); !equalStates(got, []string{"available"}) {
		t.Fatalf("other installation: %v, want its own available job", got)
	}
}

// A retry whose next attempt is its last may be discarded by one more failure, so it does not cover a request.
func TestEnsureIncrementalWakeSkipsLastAttemptRetry(t *testing.T) {
	owner := testdb.New(t)
	pool := testdb.Worker(t, owner)
	client := wakeClient(t, pool)
	ctx := t.Context()
	due := time.Now().UTC().Add(-time.Minute)

	insertWakeJobAttempt(t, owner, 7, "retryable", due, 6)
	if err := ensureWake(ctx, pool, client, 7, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := wakeStates(t, owner, 7); !equalStates(got, []string{"retryable"}) {
		t.Fatalf("beside a retry with two attempts left: %v, want no new job", got)
	}
	insertWakeJobAttempt(t, owner, 8, "retryable", due, 7)
	if err := ensureWake(ctx, pool, client, 8, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := wakeStates(t, owner, 8); !equalStates(got, []string{"retryable", "available"}) {
		t.Fatalf("beside a retry with one attempt left: %v, want a new available job", got)
	}
}

// River cannot start the queued job a producer relies on until the producer commits.
func TestEnsureIncrementalWakeHoldsJobUntilCommit(t *testing.T) {
	owner := testdb.New(t)
	pool := testdb.Worker(t, owner)
	client := wakeClient(t, pool)
	ctx := t.Context()
	if err := ensureWake(ctx, pool, client, 7, time.Time{}); err != nil {
		t.Fatal(err)
	}
	tx := holdWake(t, pool, client, 7)
	if got := wakeStates(t, owner, 7); !equalStates(got, []string{"available"}) {
		t.Fatalf("incremental jobs = %v, want the one queued job", got)
	}
	if n := fetchAvailable(t, owner); n != 0 {
		t.Fatalf("River fetched %d jobs while the producer was uncommitted, want 0", n)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := fetchAvailable(t, owner); n != 1 {
		t.Fatalf("River fetched %d jobs after commit, want 1", n)
	}
}

// With an available job to rely on, a producer leaves a due retry free for River's scheduler.
func TestEnsureIncrementalWakeLeavesDueRetryToScheduler(t *testing.T) {
	owner := testdb.New(t)
	pool := testdb.Worker(t, owner)
	client := wakeClient(t, pool)
	ctx := t.Context()
	now := time.Now().UTC()
	insertWakeJob(t, owner, 7, "retryable", now.Add(-time.Minute))
	insertWakeJob(t, owner, 7, "available", now)
	tx := holdWake(t, pool, client, 7)

	var moved int
	if err := pgx.BeginFunc(ctx, owner, func(stx pgx.Tx) error {
		if _, err := stx.Exec(ctx, `SET LOCAL lock_timeout = '500ms'`); err != nil {
			return err
		}
		res, err := riverpgxv5.New(nil).UnwrapExecutor(stx).JobSchedule(ctx, &riverdriver.JobScheduleParams{Max: 10})
		moved = len(res)
		return err
	}); err != nil {
		t.Fatalf("scheduler waited on the producer's lock: %v", err)
	}
	if moved != 1 {
		t.Fatalf("scheduler moved %d jobs, want the due retry", moved)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// A producer that stalls before commit is ended soon, so its job lock does not stall River for long.
func TestEnsureIncrementalWakeBoundsIdleTransaction(t *testing.T) {
	owner := testdb.New(t)
	pool := testdb.Worker(t, owner)
	client := wakeClient(t, pool)
	ctx := t.Context()
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := execution.EnsureIncrementalWake(ctx, tx, client, 7, time.Time{}); err != nil {
			return err
		}
		var limit string
		if err := tx.QueryRow(ctx, `SHOW idle_in_transaction_session_timeout`).Scan(&limit); err != nil {
			return err
		}
		if limit != "2s" {
			t.Errorf("idle_in_transaction_session_timeout = %q, want 2s", limit)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A burst of sources that fail within seconds writes retry times seconds apart; they share a few wakes, and each
// retry time keeps one that starts no earlier than a second before it and no later than a minute after it.
func TestEnsureIncrementalWakeAtSharesWakesForABurstOfRetries(t *testing.T) {
	owner := testdb.New(t)
	pool := testdb.Worker(t, owner)
	client := wakeClient(t, pool)
	ctx := t.Context()
	base := time.Now().Add(2 * time.Minute)
	retries := make([]time.Time, 100)
	for i := range retries {
		retries[i] = base.Add(time.Duration(i) * 50 * time.Millisecond)
	}
	rand.New(rand.NewPCG(1, 2)).Shuffle(len(retries), func(i, j int) { retries[i], retries[j] = retries[j], retries[i] })
	for _, at := range retries {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return execution.EnsureIncrementalWakeAt(ctx, tx, client, 42, at)
		}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := pool.Query(ctx, `SELECT scheduled_at FROM river_job WHERE kind = 'ingest_incremental'
		AND args @> jsonb_build_object('installation_id', 42::bigint) ORDER BY scheduled_at`)
	if err != nil {
		t.Fatal(err)
	}
	wakes, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		t.Fatal(err)
	}
	if len(wakes) > 2 {
		t.Fatalf("%d queued drains for 100 retry times within 5 seconds, want at most 2: %v", len(wakes), wakes)
	}
	for _, at := range retries {
		if !slices.ContainsFunc(wakes, func(w time.Time) bool {
			return !w.Before(at.Add(-time.Second)) && !w.After(at.Add(time.Minute))
		}) {
			t.Fatalf("retry at %v has no wake within a minute after it: %v", at, wakes)
		}
	}
}
