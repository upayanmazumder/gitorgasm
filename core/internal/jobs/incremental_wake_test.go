package jobs_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/webhook"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

type wakeFixture struct {
	pool *pgxpool.Pool
	tw   *rivertest.Worker[queue.ProcessWebhook, pgx.Tx]
}

func newWakeFixture(t *testing.T) *wakeFixture {
	t.Helper()
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	worker := testdb.Worker(t, pool)
	w := &webhook.Worker{Pool: worker, Deliveries: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh}
	return &wakeFixture{pool: pool, tw: rivertest.NewWorker(t, riverpgxv5.New(pool), &river.Config{}, w)}
}

// deliver stores a pull request webhook for number n and returns its delivery ID.
func (f *wakeFixture) deliver(t *testing.T, n int) string {
	t.Helper()
	id := fmt.Sprintf("d%d", n)
	payload := fmt.Sprintf(`{"action":"edited","installation":{"id":10},"repository":{"id":999},"pull_request":{"number":%d}}`, n)
	if _, err := webhooks.InsertWebhookDelivery(t.Context(), f.pool, webhooks.WebhookDelivery{DeliveryID: id, Event: "pull_request", Payload: []byte(payload)}); err != nil {
		t.Fatal(err)
	}
	return id
}

// process works one stored delivery in its own transaction; it reports errors instead of failing t,
// so goroutines can call it.
func (f *wakeFixture) process(ctx context.Context, t *testing.T, id string) error {
	t.Helper()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	res, err := f.tw.Work(ctx, t, tx, queue.ProcessWebhook{DeliveryID: id}, nil)
	if err != nil {
		return err
	}
	if res.EventKind != river.EventKindJobCompleted {
		return fmt.Errorf("delivery %s: %s", id, res.EventKind)
	}
	return tx.Commit(ctx)
}

// wakes counts incremental jobs of the test installation by state.
func (f *wakeFixture) wakes(t *testing.T) map[string]int {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT state::text, count(*) FROM river_job
		WHERE kind = 'ingest_incremental' AND args @> '{"installation_id":10}' GROUP BY state`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			t.Fatal(err)
		}
		out[state] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (f *wakeFixture) insertWake(t *testing.T, state string, scheduledAt time.Time) {
	t.Helper()
	attempt := 0
	if state == "running" {
		attempt = 1
	}
	f.insertWakeAttempt(t, state, scheduledAt, attempt)
}

func (f *wakeFixture) insertWakeAttempt(t *testing.T, state string, scheduledAt time.Time, attempt int) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO river_job (kind, queue, args, state, scheduled_at, max_attempts, attempt, attempted_at)
		VALUES ('ingest_incremental', 'github', '{"installation_id":10}', $1::river_job_state, $2, 8, $3::smallint,
			CASE WHEN $3::smallint > 0 THEN now() END)`, state, scheduledAt, attempt); err != nil {
		t.Fatal(err)
	}
}

// A burst of contribution webhooks records every source but queues one drain.
func TestContributionWebhookBurstQueuesOneIncrementalJob(t *testing.T) {
	f := newWakeFixture(t)
	for n := 1; n <= 20; n++ {
		if err := f.process(t.Context(), t, f.deliver(t, n)); err != nil {
			t.Fatal(err)
		}
	}
	var dirty int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_dirty_sources WHERE installation_id = 10`).Scan(&dirty); err != nil || dirty != 20 {
		t.Fatalf("dirty sources = %d (%v), want 20", dirty, err)
	}
	if got := f.wakes(t); len(got) != 1 || got["available"] != 1 {
		t.Fatalf("incremental jobs = %v, want one available", got)
	}
}

// Webhooks processed at once in separate transactions still queue one drain.
func TestConcurrentContributionWebhooksQueueOneIncrementalJob(t *testing.T) {
	f := newWakeFixture(t)
	const producers = 3 // the worker pool's connection limit
	ids := make([]string, producers)
	for i := range ids {
		ids[i] = f.deliver(t, i+1)
	}
	start := make(chan struct{})
	errs := make(chan error, producers)
	for _, id := range ids {
		go func() {
			<-start
			errs <- f.process(t.Context(), t, id)
		}()
	}
	close(start)
	for range producers {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if got := f.wakes(t); len(got) != 1 || got["available"] != 1 {
		t.Fatalf("incremental jobs = %v, want one available", got)
	}
}

// A drain that is already running may have made its last claim, so a webhook still queues the next one.
func TestContributionWebhookDuringRunningDrainQueuesAnotherJob(t *testing.T) {
	f := newWakeFixture(t)
	f.insertWake(t, "running", time.Now())
	for n := 1; n <= 3; n++ {
		if err := f.process(t.Context(), t, f.deliver(t, n)); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.wakes(t); len(got) != 2 || got["running"] != 1 || got["available"] != 1 {
		t.Fatalf("incremental jobs = %v, want the running one and one available", got)
	}
}

// A retry wake scheduled later does not delay a webhook, and the webhook's wake does not repeat.
func TestContributionWebhooksBesideScheduledRetryWakeQueueOneJob(t *testing.T) {
	f := newWakeFixture(t)
	f.insertWake(t, "scheduled", time.Now().Add(time.Hour))
	for n := 1; n <= 3; n++ {
		if err := f.process(t.Context(), t, f.deliver(t, n)); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.wakes(t); len(got) != 2 || got["scheduled"] != 1 || got["available"] != 1 {
		t.Fatalf("incremental jobs = %v, want the scheduled retry and one available", got)
	}
}

// A retry whose next attempt is its last is discarded by one more failure, so a webhook does not rely on it.
func TestContributionWebhookBesideLastAttemptRetryQueuesAnotherJob(t *testing.T) {
	f := newWakeFixture(t)
	f.insertWakeAttempt(t, "retryable", time.Now().Add(-time.Minute), 7)
	if err := f.process(t.Context(), t, f.deliver(t, 1)); err != nil {
		t.Fatal(err)
	}
	if got := f.wakes(t); len(got) != 2 || got["retryable"] != 1 || got["available"] != 1 {
		t.Fatalf("incremental jobs = %v, want the last-attempt retry and one new available", got)
	}
}
