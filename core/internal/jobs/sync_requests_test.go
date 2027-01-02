package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	stdsync "sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/webhook"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// webhookDeliverer processes one stored delivery per call, as the webhook worker does.
func webhookDeliverer(t *testing.T, pool *pgxpool.Pool, gh *github.Client) func(id, event, payload string) {
	t.Helper()
	worker := testdb.Worker(t, pool)
	tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, &webhook.Worker{Pool: worker, Deliveries: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh})
	return func(id, event, payload string) {
		t.Helper()
		ctx := t.Context()
		if _, err := webhooks.InsertWebhookDelivery(ctx, pool, webhooks.WebhookDelivery{DeliveryID: id, Event: event, Payload: []byte(payload)}); err != nil {
			t.Fatal(err)
		}
		tx, err := worker.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if res, err := tw.Work(ctx, t, tx, queue.ProcessWebhook{DeliveryID: id}, nil); err != nil || res.EventKind != river.EventKindJobCompleted {
			t.Fatalf("work %s: %v %+v", id, err, res)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// jobIDs lists the jobs of kind for the installation, oldest first.
func jobIDs(t *testing.T, pool *pgxpool.Pool, kind string) []int64 {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT id FROM river_job WHERE kind = $1 AND (args->>'installation_id')::bigint = $2 ORDER BY id`, kind, instID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func setJobState(t *testing.T, pool *pgxpool.Pool, id int64, state string) {
	t.Helper()
	sql := `UPDATE river_job SET state = 'running', attempt = 1, attempted_at = now() WHERE id = $1`
	switch state {
	case "completed":
		sql = `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`
	case "lock_snoozed":
		// River resets the attempt when a job snoozes for the installation lock.
		sql = `UPDATE river_job SET state = 'scheduled', attempt = 0, attempted_at = now(), scheduled_at = now() + interval '30 seconds' WHERE id = $1`
	case "rate_snoozed":
		// A rate limit snoozes the job until the reset, also with the attempt reset.
		sql = `UPDATE river_job SET state = 'scheduled', attempt = 0, attempted_at = now(), scheduled_at = now() + interval '40 minutes' WHERE id = $1`
	case "retryable":
		sql = `UPDATE river_job SET state = 'retryable', attempt = 3, attempted_at = now(), scheduled_at = now() + interval '5 minutes' WHERE id = $1`
	case "retryable_last":
		// One attempt left: one more failure discards the job.
		sql = `UPDATE river_job SET state = 'retryable', attempt = max_attempts - 1, attempted_at = now(), scheduled_at = now() + interval '5 minutes' WHERE id = $1`
	}
	if _, err := pool.Exec(t.Context(), sql, id); err != nil {
		t.Fatal(err)
	}
}

func TestSyncEventDuringRunningPassQueuesSuccessor(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	deliver := webhookDeliverer(t, pool, gh)
	const event = `{"action":"renamed","installation":{"id":10}}`

	deliver("d1", "repository", event)
	first := jobIDs(t, pool, "sync_installation")
	if len(first) != 1 {
		t.Fatalf("sync jobs = %v, want one", first)
	}
	// The pass has started and may already have read the page the next event changes.
	setJobState(t, pool, first[0], "running")
	deliver("d2", "repository", event)
	queued := jobIDs(t, pool, "sync_installation")
	if len(queued) != 2 {
		t.Fatalf("sync jobs = %v, want a successor behind the running pass", queued)
	}
	// Later events join the waiting successor, also while it waits for the installation lock.
	deliver("d3", "repository", event)
	setJobState(t, pool, queued[1], "lock_snoozed")
	deliver("d4", "installation_repositories", `{"action":"added","installation":{"id":10}}`)
	if got := jobIDs(t, pool, "sync_installation"); len(got) != 2 {
		t.Fatalf("sync jobs = %v, want events to join the waiting pass", got)
	}
	setJobState(t, pool, first[0], "completed")
	setJobState(t, pool, queued[1], "running")
	deliver("d5", "repository", event)
	if got := jobIDs(t, pool, "sync_installation"); len(got) != 3 {
		t.Fatalf("sync jobs = %v, want a new pass behind the second one", got)
	}
}

func TestSyncEventsJoinSnoozedOrRetryingPass(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	deliver := webhookDeliverer(t, pool, gh)
	const event = `{"action":"renamed","installation":{"id":10}}`

	deliver("d1", "repository", event)
	ids := jobIDs(t, pool, "sync_installation")
	if len(ids) != 1 {
		t.Fatalf("sync jobs = %v, want one", ids)
	}
	// Each attempt restarts the listing, so a job waiting for a rate-limit reset or a retry covers later events.
	for i, state := range []string{"rate_snoozed", "retryable", "rate_snoozed"} {
		setJobState(t, pool, ids[0], state)
		deliver("e"+strconv.Itoa(i), "repository", event)
		if got := jobIDs(t, pool, "sync_installation"); len(got) != 1 {
			t.Fatalf("after an event while %s: sync jobs = %v, want one", state, got)
		}
	}
	// A job that one more failure would discard cannot carry the request.
	setJobState(t, pool, ids[0], "retryable_last")
	deliver("e9", "repository", event)
	if got := jobIDs(t, pool, "sync_installation"); len(got) != 2 {
		t.Fatalf("sync jobs = %v, want a new pass beside the job on its last attempt", got)
	}
}

func TestSyncEventDoesNotJoinWaitingRefresh(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	ctx := t.Context()
	worker := testdb.Worker(t, pool)
	client, err := queue.NewInsertClient(worker)
	if err != nil {
		t.Fatal(err)
	}
	enqueue := func(args queue.SyncInstallation) bool {
		t.Helper()
		var joined bool
		if err := store.WithWorker(ctx, worker, instID, func(tx pgx.Tx) error {
			var err error
			_, joined, err = tenancy.EnqueueSync(ctx, tx, client, args)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return joined
	}
	if enqueue(queue.SyncInstallation{InstallationID: instID, Refresh: true}) {
		t.Fatal("the first refresh joined nothing")
	}
	// A refresh skips itself when a recent sync covers it, so an event needs its own pass.
	webhookDeliverer(t, pool, gh)("d1", "repository", `{"action":"renamed","installation":{"id":10}}`)
	if got := jobIDs(t, pool, "sync_installation"); len(got) != 2 {
		t.Fatalf("sync jobs = %v, want the event queued apart from the refresh", got)
	}
	if !enqueue(queue.SyncInstallation{InstallationID: instID, Refresh: true}) {
		t.Fatal("a refresh did not join a waiting pass")
	}
}

func TestPeopleEventDuringRunningPassIsNotAbsorbed(t *testing.T) {
	pool, worker, f := setupPeople(t, "Organization")
	ctx := t.Context()
	// A pass stages the first pages and stops, leaving them to resume.
	f.fail.Store(502)
	if err := runPeople(t, worker); err == nil {
		t.Fatal("want the failing page to stop the pass")
	}
	f.fail.Store(0)
	client, err := queue.NewInsertClient(testdb.Worker(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	running, err := client.Insert(ctx, queue.SyncPeople{InstallationID: instID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	setJobState(t, pool, running.Job.ID, "running")

	deliver := webhookDeliverer(t, pool, worker.GitHub)
	deliver("d1", "membership", `{"action":"added","installation":{"id":10}}`)
	deliver("d2", "team", `{"action":"edited","installation":{"id":10}}`)
	ids := jobIDs(t, pool, "sync_people")
	if len(ids) != 2 {
		t.Fatalf("people jobs = %v, want one successor behind the running pass", ids)
	}
	var encoded []byte
	if err := pool.QueryRow(ctx, `SELECT args FROM river_job WHERE id = $1`, ids[1]).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	var args queue.SyncPeople
	if err := json.Unmarshal(encoded, &args); err != nil {
		t.Fatal(err)
	}
	// Once the running pass ends, the successor reads the directory again instead of resuming pages
	// staged before the event.
	setJobState(t, pool, running.Job.ID, "completed")
	before := f.count("/orgs/acme/teams::1")
	if err := worker.Work(ctx, &river.Job[queue.SyncPeople]{Args: args}); err != nil {
		t.Fatalf("successor: %v", err)
	}
	if got := f.count("/orgs/acme/teams::1"); got != before+1 {
		t.Fatalf("teams page reads = %d, want %d: the successor resumed pages staged before the event", got, before+1)
	}
}

func TestPeopleEventsJoinWaitingPassAndKeepItsPages(t *testing.T) {
	pool, worker, f := setupPeople(t, "Organization")
	ctx := t.Context()
	// A pass stages the first pages and stops, leaving them to resume.
	f.fail.Store(502)
	if err := runPeople(t, worker); err == nil {
		t.Fatal("want the failing page to stop the pass")
	}
	f.fail.Store(0)
	deliver := webhookDeliverer(t, pool, worker.GitHub)
	deliver("d1", "membership", `{"action":"added","installation":{"id":10}}`)
	ids := jobIDs(t, pool, "sync_people")
	if len(ids) != 1 {
		t.Fatalf("people jobs = %v, want one", ids)
	}
	for i, state := range []string{"rate_snoozed", "retryable"} {
		setJobState(t, pool, ids[0], state)
		deliver("e"+strconv.Itoa(i), "team", `{"action":"edited","installation":{"id":10}}`)
		if got := jobIDs(t, pool, "sync_people"); len(got) != 1 {
			t.Fatalf("after an event while %s: people jobs = %v, want one", state, got)
		}
	}
	jobArgs := func(id int64) queue.SyncPeople {
		t.Helper()
		var encoded []byte
		if err := pool.QueryRow(ctx, `SELECT args FROM river_job WHERE id = $1`, id).Scan(&encoded); err != nil {
			t.Fatal(err)
		}
		var args queue.SyncPeople
		if err := json.Unmarshal(encoded, &args); err != nil {
			t.Fatal(err)
		}
		return args
	}
	// The job's failed attempt stages a newer run. An event after it queues a second pass, because joining
	// the first would make it delete that run's pages.
	waiting := jobArgs(ids[0])
	f.fail.Store(502)
	if err := worker.Work(ctx, &river.Job[queue.SyncPeople]{Args: waiting}); err == nil {
		t.Fatal("want the failing page to stop the pass")
	}
	f.fail.Store(0)
	deliver("e8", "team", `{"action":"edited","installation":{"id":10}}`)
	got := jobIDs(t, pool, "sync_people")
	if len(got) != 2 || jobArgs(got[0]) != waiting {
		t.Fatalf("people jobs = %v, first %+v; want the waiting pass unchanged and a second one", got, jobArgs(got[0]))
	}
	// A later event joins the second pass, which has staged nothing yet.
	deliver("e9", "team", `{"action":"edited","installation":{"id":10}}`)
	if again := jobIDs(t, pool, "sync_people"); len(again) != 2 {
		t.Fatalf("people jobs = %v, want the event to join the second pass", again)
	}
	// The second pass is due first, but it waits while the first has pages to resume.
	before := f.count("/orgs/acme/teams::1")
	var snooze *river.JobSnoozeError
	if err := worker.Work(ctx, &river.Job[queue.SyncPeople]{Args: jobArgs(got[1])}); !errors.As(err, &snooze) {
		t.Fatalf("second pass before the first = %v; want it to wait", err)
	}
	// It also waits while the first pass's row still reads running, as it does between the end of an
	// attempt and River recording its snooze or failure.
	setJobState(t, pool, got[0], "running")
	if err := worker.Work(ctx, &river.Job[queue.SyncPeople]{Args: jobArgs(got[1])}); !errors.As(err, &snooze) {
		t.Fatalf("second pass while the first reads running = %v; want it to wait", err)
	}
	if reads := f.count("/orgs/acme/teams::1"); reads != before {
		t.Fatalf("teams page reads = %d, want %d: the second pass started before the first", reads, before)
	}
	// The first pass resumes its own pages; the second reads the directory again from the first page.
	if err := worker.Work(ctx, &river.Job[queue.SyncPeople]{Args: waiting}); err != nil {
		t.Fatalf("resumed pass: %v", err)
	}
	if reads := f.count("/orgs/acme/teams::1"); reads != before {
		t.Fatalf("teams page reads = %d, want %d: the waiting pass lost its staged pages", reads, before)
	}
	if err := worker.Work(ctx, &river.Job[queue.SyncPeople]{Args: jobArgs(got[1])}); err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if reads := f.count("/orgs/acme/teams::1"); reads != before+1 {
		t.Fatalf("teams page reads = %d, want %d: the second pass resumed pages staged before the event", reads, before+1)
	}
	setJobState(t, pool, got[1], "retryable_last")
	setJobState(t, pool, got[0], "completed")
	deliver("e10", "team", `{"action":"edited","installation":{"id":10}}`)
	if last := jobIDs(t, pool, "sync_people"); len(last) != 3 {
		t.Fatalf("people jobs = %v, want a new pass beside the job on its last attempt", last)
	}
}

// rivertest, used by webhookDeliverer, turns River's unique options off. Sync and people jobs use
// none, so that changes nothing for the tests above; these two insert through a regular client as
// sign-in and the sync worker do.
func TestSignInDuringRunningSyncQueuesSuccessor(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	client, err := queue.NewInsertClient(pool)
	if err != nil {
		t.Fatal(err)
	}
	system := identity.NewSystem(testdb.System(t, pool))
	inst := models.Installation{ID: instID, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	signIn := func(n int) {
		t.Helper()
		seal := func(int64) identity.NewSession {
			return identity.NewSession{IDHash: secure.Hash("session-" + strconv.Itoa(n)), KeyVersion: 1, TokenSealed: []byte{1}, ExpiresAt: time.Now().Add(time.Hour)}
		}
		if err := system.PublishOAuth(ctx, &models.User{ID: 7, Login: "alice"}, []models.Installation{inst}, nil, "request", client, seal); err != nil {
			t.Fatal(err)
		}
	}
	signIn(1)
	first := jobIDs(t, pool, "sync_installation")
	if len(first) != 1 {
		t.Fatalf("sync jobs = %v, want one", first)
	}
	setJobState(t, pool, first[0], "running")
	signIn(2)
	queued := jobIDs(t, pool, "sync_installation")
	if len(queued) != 2 {
		t.Fatalf("sync jobs = %v, want a successor behind the running pass", queued)
	}
	setJobState(t, pool, queued[1], "lock_snoozed")
	signIn(3)
	if got := jobIDs(t, pool, "sync_installation"); len(got) != 2 {
		t.Fatalf("sync jobs = %v, want the request to join the waiting pass", got)
	}
}

func TestSyncFollowUpDuringRunningPeoplePassQueuesSuccessor(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	w := syncWorker(t, pool, gh)
	if err := work(t, w); err != nil {
		t.Fatal(err)
	}
	first := jobIDs(t, pool, "sync_people")
	if len(first) != 1 {
		t.Fatalf("people jobs = %v, want one", first)
	}
	setJobState(t, pool, first[0], "running")
	if err := work(t, w); err != nil {
		t.Fatal(err)
	}
	if got := jobIDs(t, pool, "sync_people"); len(got) != 2 {
		t.Fatalf("people jobs = %v, want a successor behind the running pass", got)
	}
	if err := work(t, w); err != nil {
		t.Fatal(err)
	}
	if got := jobIDs(t, pool, "sync_people"); len(got) != 2 {
		t.Fatalf("people jobs = %v, want the request to join the waiting pass", got)
	}
}

// installationState reports whether the stored installation is suspended and whether it is removed.
func installationState(t *testing.T, pool *pgxpool.Pool) (suspended, deleted bool) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT suspended_at IS NOT NULL, deleted_at IS NOT NULL FROM installations WHERE github_id = $1`, instID).Scan(&suspended, &deleted); err != nil {
		t.Fatal(err)
	}
	return suspended, deleted
}

// liveQueue runs webhook and sync jobs on a started River client with the production insert options.
// The first sync job stays running after its pass until release is called.
type liveQueue struct {
	client  *river.Client[pgx.Tx]
	read    chan struct{}
	release func()
}

func startLiveQueue(t *testing.T, pool *pgxpool.Pool, gh *github.Client) *liveQueue {
	t.Helper()
	worker := testdb.Worker(t, pool)
	sw := syncWorker(t, pool, gh)
	workers := river.NewWorkers()
	river.AddWorker(workers, &webhook.Worker{Pool: worker, Deliveries: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh})
	q := &liveQueue{read: make(chan struct{})}
	hold := make(chan struct{})
	var once stdsync.Once
	q.release = func() { once.Do(func() { close(hold) }) }
	t.Cleanup(q.release)
	var runs atomic.Int32
	river.AddWorker(workers, river.WorkFunc(func(ctx context.Context, job *river.Job[queue.SyncInstallation]) error {
		err := sw.Work(ctx, job)
		if runs.Add(1) == 1 {
			close(q.read)
			select {
			case <-hold:
			case <-ctx.Done():
			}
		}
		return err
	}))
	client, err := river.NewClient(riverpgxv5.New(worker), &river.Config{
		// Follow-up jobs of other kinds stay queued; this client works webhooks and sync passes only.
		Workers: workers, SkipUnknownJobCheck: true, Logger: slog.New(slog.DiscardHandler), FetchCooldown: 10 * time.Millisecond, FetchPollInterval: 20 * time.Millisecond,
		Queues: map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 1}, queue.GitHub: {MaxWorkers: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		q.release()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 10*time.Second)
		defer cancel()
		_ = client.Stop(ctx)
	})
	q.client = client
	return q
}

// deliver stores a delivery, queues it like the webhook handler and waits until it is processed.
func (q *liveQueue) deliver(t *testing.T, pool *pgxpool.Pool, id, event, payload string) {
	t.Helper()
	ctx := t.Context()
	if _, err := webhooks.InsertWebhookDelivery(ctx, pool, webhooks.WebhookDelivery{DeliveryID: id, Event: event, Payload: []byte(payload)}); err != nil {
		t.Fatal(err)
	}
	res, err := q.client.Insert(ctx, queue.ProcessWebhook{DeliveryID: id}, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "delivery "+id+" processed", func() bool {
		var state string
		if err := pool.QueryRow(ctx, `SELECT state FROM river_job WHERE id = $1`, res.Job.ID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state == "completed"
	})
}

// waitFor polls cond until it holds and fails the test after a bounded time.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// An unsuspend that arrives while a pass that read the installation as suspended is still running gets its own pass.
func TestUnsuspendDuringPassThatReadSuspensionIsNotAbsorbed(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	q := startLiveQueue(t, pool, gh)

	f.suspended.Store(true)
	q.deliver(t, pool, "d-suspend", "installation", `{"action":"suspend",`+acmeInstallation+`,"suspended_at":"2026-01-02T00:00:00Z"}}`)
	<-q.read
	if suspended, _ := installationState(t, pool); !suspended {
		t.Fatal("the pass did not store the suspension it read")
	}
	// GitHub lifts the suspension while the pass's job is still running.
	f.suspended.Store(false)
	q.deliver(t, pool, "d-unsuspend", "installation", `{"action":"unsuspend",`+acmeInstallation+`}}`)
	q.release()
	waitFor(t, "the installation to be active again", func() bool {
		suspended, _ := installationState(t, pool)
		return !suspended
	})
}

// A sign-in right after a running pass recorded the installation as gone gets a pass that reads it again.
func TestSignInAfterPassRecordedNotFoundQueuesSync(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	ctx := t.Context()
	q := startLiveQueue(t, pool, gh)
	system := identity.NewSystem(testdb.System(t, pool))
	inst := models.Installation{ID: instID, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	signIn := func(n int) {
		t.Helper()
		seal := func(int64) identity.NewSession {
			return identity.NewSession{IDHash: secure.Hash("session-" + strconv.Itoa(n)), KeyVersion: 1, TokenSealed: []byte{1}, ExpiresAt: time.Now().Add(time.Hour)}
		}
		if err := system.PublishOAuth(ctx, &models.User{ID: 7, Login: "alice"}, []models.Installation{inst}, nil, "request", q.client, seal); err != nil {
			t.Fatal(err)
		}
	}

	f.missing.Store(true)
	signIn(1)
	<-q.read
	if _, deleted := installationState(t, pool); !deleted {
		t.Fatal("the pass did not record the 404")
	}
	// The installation is back on GitHub and its user signs in before the pass's job finishes.
	f.missing.Store(false)
	signIn(2)
	q.release()
	waitFor(t, "the installation to be live again", func() bool {
		suspended, deleted := installationState(t, pool)
		return !suspended && !deleted
	})
}
