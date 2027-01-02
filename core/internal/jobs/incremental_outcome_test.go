package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	}
}

// A 404 can come from a transfer or a missing permission, so it never removes published events.
func TestIncrementalAmbiguousNotFoundKeepsPublishedEvents(t *testing.T) {
	notFound := answer(http.StatusNotFound, `{"message":"Not Found"}`)
	for _, tc := range []struct {
		name  string
		scope string
		setup func(fx *failureFixture)
	}{
		{"issue answers 404", "issue:5", func(fx *failureFixture) { fx.issue5 = notFound }},
		{"timeline and issue answer 404", "issue:5", func(fx *failureFixture) {
			var reads atomic.Int32
			fx.issue5 = func(w http.ResponseWriter, r *http.Request) {
				if reads.Add(1) == 1 {
					_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
					return
				}
				notFound(w, r)
			}
			fx.timeline5 = notFound
		}},
		{"comment answers 404", "comment:123", func(fx *failureFixture) {
			fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
			}
			fx.routes["/repos/acme/api/issues/comments/123"] = notFound
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFailureFixture(t)
			tc.setup(fx)
			fx.markQueued(t)
			if tc.scope != "issue:5" {
				if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, tc.scope, time.Now().UTC(), false, false); err != nil {
					t.Fatal(err)
				}
			}
			fx.publishedEvent(t, "kept", tc.scope)
			if err := fx.work(t); err != nil {
				t.Fatalf("drain: %v", err)
			}
			s := fx.state(t, tc.scope)
			if !fx.hasEvent(t, "kept") || s == nil || s.RetryAt == nil || s.Quarantined || s.OpenRun {
				t.Fatalf("an unproven deletion removed events or the source: state %+v", s)
			}
			if !fx.published(t, "issue:8") {
				t.Fatal("the healthy source was not published")
			}
		})
	}
}

// A newer delivery that arrives while a deleted source waits to publish keeps its events until that revision is read.
func TestIncrementalRetirementChecksTheLiveRevision(t *testing.T) {
	fx := newFailureFixture(t)
	var reads atomic.Int32
	fx.issue5 = func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) == 1 {
			answer(http.StatusGone, `{"message":"This issue was deleted"}`)(w, r)
			return
		}
		answer(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)(w, r)
	}
	fx.markQueued(t)
	fx.publishedEvent(t, "kept", "issue:5")
	ctx := t.Context()
	// Publication takes the scoring input lock first; hold it to let a new delivery land in between.
	holder, err := fx.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.WithoutCancel(ctx)) }()
	if err := store.LockScoringInput(ctx, holder, instID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- fx.work(t) }()
	waitForAdvisoryWaiter(t, fx)
	if err := contributions.MarkDirtySource(ctx, fx.pool, instID, apiRepoID, "issue:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("drain: %v", err)
	}
	s := fx.state(t, "issue:5")
	if !fx.hasEvent(t, "kept") || s == nil || s.RetryAt == nil || s.OpenRun {
		t.Fatalf("publication of the old revision removed events that the newer revision still has to read: %+v", s)
	}
}

// waitForAdvisoryWaiter returns once a backend of the test database waits for an advisory lock.
func waitForAdvisoryWaiter(t *testing.T, fx *failureFixture) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		var waiting bool
		if err := fx.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("no backend waited for the scoring input lock")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// A GitHub 422 is not proof of a bad object: the source backs off and publishes on its retry without a new delivery.
func TestIncrementalUnprocessableAnswerBacksOffAndRetries(t *testing.T) {
	fx := newFailureFixture(t)
	var reads atomic.Int32
	fx.issue5 = func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) == 1 {
			answer(http.StatusUnprocessableEntity, `{"message":"Validation Failed"}`)(w, r)
			return
		}
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
	}
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	s := fx.state(t, "issue:5")
	if s == nil || s.Quarantined || s.RetryAt == nil || time.Until(*s.RetryAt) > 90*time.Second {
		t.Fatalf("after a 422: %+v, want about one minute of backoff and no quarantine", s)
	}
	if wakes := fx.queuedWakes(t); len(wakes) != 1 {
		t.Fatalf("wakes = %v, want one for the retry", wakes)
	}
	if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET retry_at = now() - interval '1 second' WHERE source_scope = 'issue:5'`); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err != nil || fx.state(t, "issue:5") != nil || !fx.published(t, "issue:5") {
		t.Fatalf("the retry did not publish the source: err=%v state=%+v", err, fx.state(t, "issue:5"))
	}
}

// A failure to mint the installation token is the job's, never a source's.
func TestIncrementalTokenFailureLeavesEverySourceUntouched(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			fx := newFailureFixture(t)
			fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
			}
			fx.markQueued(t)
			fx.gh.ForgetInstallation(instID)
			var failing atomic.Bool
			failing.Store(true)
			fx.routes[fmt.Sprintf("/app/installations/%d/access_tokens", instID)] = func(w http.ResponseWriter, r *http.Request) {
				if failing.Load() {
					answer(status, `{"message":"refused"}`)(w, r)
					return
				}
				fx.base.ServeHTTP(w, r)
			}
			if err := fx.work(t); !github.IsKind(err, github.KindForbidden) && !github.IsKind(err, github.KindNotFound) && !github.IsKind(err, github.KindInvalid) {
				t.Fatalf("drain = %v, want the credential failure for River to retry", err)
			}
			for _, scope := range []string{"issue:5", "issue:8"} {
				if s := fx.state(t, scope); s == nil || s.Attempts != 0 || s.RetryAt != nil || s.Quarantined {
					t.Fatalf("%s state = %+v, want no failure recorded on the source", scope, s)
				}
			}
			failing.Store(false)
			if err := fx.work(t); err != nil || !fx.published(t, "issue:5") || !fx.published(t, "issue:8") {
				t.Fatalf("after the credential recovered: err=%v", err)
			}
		})
	}
}

// A comment's source is never probed as an issue of the same number, so an unrelated 404 cannot remove it.
func TestIncrementalCommentIsNotProbedAsAnIssue(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
	}
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "comment:123", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	fx.publishedEvent(t, "comment-123", "comment:123")
	fx.gh.ForgetInstallation(instID)
	var mints atomic.Int32
	fx.routes[fmt.Sprintf("/app/installations/%d/access_tokens", instID)] = func(w http.ResponseWriter, r *http.Request) {
		if mints.Add(1) == 1 {
			answer(http.StatusNotFound, `{"message":"Not Found"}`)(w, r)
			return
		}
		fx.base.ServeHTTP(w, r)
	}
	fx.routes["/repos/acme/api/issues/123"] = answer(http.StatusNotFound, `{"message":"Not Found"}`)
	fx.routes["/repos/acme/api/issues/comments/123"] = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":123,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"issue_url":"https://api.github.com/repos/acme/api/issues/5"}`,
			time.Now().Add(-time.Hour).UTC().Format(time.RFC3339))
	}
	_ = fx.work(t)
	if !fx.hasEvent(t, "comment-123") {
		t.Fatal("a failed token mint and an unrelated issue's 404 removed the comment")
	}
	if err := fx.work(t); err != nil || !fx.published(t, "comment:123") || fx.state(t, "comment:123") != nil {
		t.Fatalf("the comment did not publish after the credential recovered: %v", err)
	}
}

// lastAttempt runs the drain as River's final attempt of the job.
func (fx *failureFixture) lastAttempt(t *testing.T) error {
	t.Helper()
	ingester := &incremental.Worker{Pool: fx.worker, GitHub: fx.gh, Now: time.Now}
	return ingester.Work(t.Context(), &river.Job[queue.IngestIncremental]{
		JobRow: &rivertype.JobRow{Attempt: 8, MaxAttempts: 8}, Args: queue.IngestIncremental{InstallationID: instID}})
}

// On River's final attempt a transient failure backs the source off with a wake instead of discarding the job with its run open.
func TestIncrementalLastAttemptDoesNotStrandARun(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = answer(http.StatusBadGateway, `{"message":"Server Error"}`)
	fx.markQueued(t)
	if err := fx.lastAttempt(t); err != nil {
		t.Fatalf("final attempt = %v, want the source deferred and the job finished", err)
	}
	s := fx.state(t, "issue:5")
	if s == nil || s.OpenRun || s.RetryAt == nil || !fx.published(t, "issue:8") {
		t.Fatalf("after the final attempt: %+v, healthy published %v", s, fx.published(t, "issue:8"))
	}
	wakes := fx.queuedWakes(t)
	if len(wakes) == 0 || wakes[0].Sub(*s.RetryAt).Abs() > time.Second {
		t.Fatalf("wakes = %v, want one at the retry time %v", wakes, *s.RetryAt)
	}
}

// A retry time is written with its wake, so a job that then ends another way still leaves the source a wake.
func TestIncrementalBackoffBooksItsWakeInTheSameTransaction(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = answer(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
	fx.routes["/repos/acme/web/issues/8"] = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
	}
	fx.markQueued(t)
	if _, ok := errors.AsType[*river.JobSnoozeError](fx.work(t)); !ok {
		t.Fatal("the rate-limited source did not snooze the job")
	}
	s := fx.state(t, "issue:5")
	if s == nil || s.RetryAt == nil {
		t.Fatalf("inaccessible source state = %+v", s)
	}
	wakes := fx.queuedWakes(t)
	if len(wakes) != 1 || wakes[0].Sub(*s.RetryAt).Abs() > time.Second {
		t.Fatalf("wakes = %v, want one at %v although the job snoozed for an hour", wakes, *s.RetryAt)
	}
}

// countingBudget admits every request and fails to settle the first one, as a storage timeout would.
type countingBudget struct{ observed atomic.Int32 }

func (*countingBudget) Reserve(context.Context, int64, github.RateResource) (int64, time.Duration, error) {
	return 1, 0, nil
}

func (b *countingBudget) Observe(context.Context, int64, github.RateResource, int64, github.BudgetObservation) error {
	if b.observed.Add(1) == 1 {
		return context.DeadlineExceeded
	}
	return nil
}

// A storage timeout while settling the request budget retries the job and leaves the source's state and run alone.
func TestIncrementalBudgetStorageFailureLeavesTheSourceAlone(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
	}
	fx.markQueued(t)
	fx.gh.SetInstallationRequestBudget(&countingBudget{})
	if err := fx.work(t); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain = %v, want the budget failure for River to retry", err)
	}
	if s := fx.state(t, "issue:5"); s == nil || s.RetryAt != nil || s.Attempts != 0 || !s.OpenRun {
		t.Fatalf("source state = %+v, want no failure recorded and its run kept", s)
	}
	if err := fx.work(t); err != nil || !fx.published(t, "issue:5") {
		t.Fatalf("retry: %v", err)
	}
}

// Issues/get also answers 410 while issues are turned off, which an owner can undo: without has_issues the events stay.
func TestIncrementalGoneIssueWithIssuesOffKeepsItsEvents(t *testing.T) {
	for _, repo := range []string{`"has_issues":false`, `"private":false`} {
		t.Run(repo, func(t *testing.T) {
			fx := newFailureFixture(t)
			fx.issue5 = answer(http.StatusGone, `{"message":"Issues are disabled for this repo"}`)
			fx.routes["/repos/acme/api"] = func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"id":%d,"name":"api","full_name":"acme/api",%s}`, apiRepoID, repo)
			}
			fx.markQueued(t)
			fx.publishedEvent(t, "kept", "issue:5")
			if err := fx.work(t); err != nil {
				t.Fatalf("drain = %v, want the source deferred", err)
			}
			s := fx.state(t, "issue:5")
			if s == nil || s.Quarantined || s.RetryAt == nil || s.Code == nil || *s.Code != "issues_disabled" {
				t.Fatalf("source state = %+v, want a backoff", s)
			}
			if !fx.hasEvent(t, "kept") || !fx.published(t, "issue:8") {
				t.Fatalf("events kept %v, healthy published %v", fx.hasEvent(t, "kept"), fx.published(t, "issue:8"))
			}
		})
	}
}

// Settling sources while a due retry waits for this drain books no wake for it, even after River picked up an earlier one.
func TestIncrementalDueRetryDuringADrainQueuesNoDuplicates(t *testing.T) {
	fx := newFailureFixture(t)
	// A due wake that River fetches waits on the installation lock, so it no longer counts as queued.
	fetch := func() {
		if _, err := fx.pool.Exec(t.Context(), `UPDATE river_job SET state = 'running', attempt = 1, attempted_at = now()
			WHERE kind = 'ingest_incremental' AND state IN ('available', 'scheduled') AND scheduled_at <= now()`); err != nil {
			t.Error(err)
		}
	}
	refuse := func(w http.ResponseWriter, r *http.Request) {
		fetch()
		answer(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)(w, r)
	}
	fx.issue5 = refuse
	fx.routes["/repos/acme/api/issues/6"] = refuse
	fx.routes["/repos/acme/api/issues/7"] = refuse
	fx.markQueued(t)
	for _, scope := range []string{"issue:6", "issue:7"} {
		if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, scope, time.Now().UTC(), false, false); err != nil {
			t.Fatal(err)
		}
	}
	// issue:8 failed before and is due again; it is claimed last.
	if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET requested_at = now() - interval '2 hours' WHERE source_scope IN ('issue:6', 'issue:7');
		UPDATE contribution_dirty_sources SET attempts = 1, last_error_code = 'github_forbidden', retry_at = now() - interval '1 second' WHERE source_scope = 'issue:8'`); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err != nil {
		t.Fatalf("drain = %v", err)
	}
	if !fx.published(t, "issue:8") {
		t.Fatal("the due source was not collected by the running drain")
	}
	var jobs int
	if err := fx.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'ingest_incremental'`).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs > 1 {
		t.Fatalf("the drain queued %d wakes, want at most one", jobs)
	}
	if wakes := fx.queuedWakes(t); len(wakes) != 1 || !wakes[0].After(time.Now()) {
		t.Fatalf("wakes = %v, want only the one for the new backoffs", wakes)
	}
}

// A final attempt books its continuation only while runnable sources remain.
func TestIncrementalLastAttemptWithNoWorkBooksNoContinuation(t *testing.T) {
	for _, quarantined := range []bool{false, true} {
		t.Run(fmt.Sprintf("quarantined=%v", quarantined), func(t *testing.T) {
			fx := newFailureFixture(t)
			if quarantined {
				if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:5", time.Now().UTC(), false, false); err != nil {
					t.Fatal(err)
				}
				if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET last_error_code = 'invalid_object', quarantined_at = now()`); err != nil {
					t.Fatal(err)
				}
			}
			if err := fx.lastAttempt(t); err != nil {
				t.Fatalf("final attempt = %v", err)
			}
			if wakes := fx.queuedWakes(t); len(wakes) != 0 {
				t.Fatalf("wakes = %v, want none without work", wakes)
			}
		})
	}
}

// A source that fails while another retry is already due still gets a wake at its own retry time.
func TestIncrementalBackoffBehindADueRetryBooksItsOwnWake(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = answer(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
	fx.routes["/repos/acme/web/issues/8"] = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
	}
	fx.markQueued(t)
	// issue:8 failed before and is due again when issue:5 fails; its read then snoozes the job for an hour.
	if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET attempts = 1, last_error_code = 'github_forbidden',
		retry_at = now() - interval '1 second' WHERE source_scope = 'issue:8'`); err != nil {
		t.Fatal(err)
	}
	if _, ok := errors.AsType[*river.JobSnoozeError](fx.work(t)); !ok {
		t.Fatal("the rate-limited source did not snooze the job")
	}
	s := fx.state(t, "issue:5")
	if s == nil || s.RetryAt == nil || !s.RetryAt.After(time.Now()) {
		t.Fatalf("inaccessible source state = %+v", s)
	}
	wakes := fx.queuedWakes(t)
	if len(wakes) != 1 || wakes[0].Sub(*s.RetryAt).Abs() > time.Second {
		t.Fatalf("wakes = %v, want one at %v", wakes, *s.RetryAt)
	}
}

// Issues/get answers 410 while issues are off too, so a deletion needs has_issues on both before and after a second 410.
func TestIncrementalGoneIssueNeedsIssuesOnAroundItsAnswer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		answers []bool // has_issues of each repos/get
		retired bool
	}{{"issues on throughout", []bool{true, true}, true}, {"issues turned off meanwhile", []bool{true, false}, false}} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFailureFixture(t)
			fx.issue5 = answer(http.StatusGone, `{"message":"This issue was deleted"}`)
			var reads atomic.Int32
			fx.routes["/repos/acme/api"] = func(w http.ResponseWriter, _ *http.Request) {
				n := int(reads.Add(1)) - 1
				on := tc.answers[min(n, len(tc.answers)-1)]
				_, _ = fmt.Fprintf(w, `{"id":%d,"name":"api","full_name":"acme/api","has_issues":%v}`, apiRepoID, on)
			}
			fx.markQueued(t)
			fx.holdGone(t, "issue:5", "61 minutes")
			fx.publishedEvent(t, "kept", "issue:5")
			if err := fx.work(t); err != nil {
				t.Fatalf("drain = %v", err)
			}
			if fx.hasEvent(t, "kept") == tc.retired {
				t.Fatalf("events kept = %v after has_issues %v, want retired %v", fx.hasEvent(t, "kept"), tc.answers, tc.retired)
			}
		})
	}
}

// A queued job that starts before a written retry time may snooze past it, so the retry time keeps a wake of its own,
// at most a minute late.
func TestIncrementalBackoffBesideAnEarlierQueuedJobKeepsAWakeAtItsDeadline(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = answer(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
	fx.markQueued(t)
	if _, err := fx.pool.Exec(t.Context(), `INSERT INTO river_job (kind, queue, args, state, scheduled_at, max_attempts)
		VALUES ('ingest_incremental', 'github', jsonb_build_object('installation_id', $1::bigint), 'scheduled', now() + interval '10 seconds', 8)`, instID); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err != nil {
		t.Fatalf("drain = %v", err)
	}
	s := fx.state(t, "issue:5")
	if s == nil || s.RetryAt == nil || !s.RetryAt.After(time.Now().Add(10*time.Second)) {
		t.Fatalf("inaccessible source state = %+v", s)
	}
	// The earlier job is within a minute before, so the new one starts a minute after it, still within a minute of the deadline.
	wakes := fx.queuedWakes(t)
	if len(wakes) != 2 || wakes[1].Before(s.RetryAt.Add(-time.Second)) || wakes[1].After(s.RetryAt.Add(time.Minute)) {
		t.Fatalf("wakes = %v, want the earlier job and one within a minute after %v", wakes, *s.RetryAt)
	}
}

// flaggedBudget admits every request and fails to settle the one answered while fail is set.
type flaggedBudget struct{ fail atomic.Bool }

func (*flaggedBudget) Reserve(context.Context, int64, github.RateResource) (int64, time.Duration, error) {
	return 1, 0, nil
}

func (b *flaggedBudget) Observe(context.Context, int64, github.RateResource, int64, github.BudgetObservation) error {
	if b.fail.Swap(false) {
		return context.DeadlineExceeded
	}
	return nil
}

// A second 410 whose budget could not be recorded is the job's failure: it neither confirms the deletion nor backs the source off.
func TestIncrementalGoneIssueWithAFailedBudgetWriteKeepsItsEvents(t *testing.T) {
	fx := newFailureFixture(t)
	budget := &flaggedBudget{}
	var reads atomic.Int32
	gone := answer(http.StatusGone, `{"message":"This issue was deleted"}`)
	fx.issue5 = func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) == 2 {
			budget.fail.Store(true)
		}
		gone(w, r)
	}
	fx.markQueued(t)
	fx.holdGone(t, "issue:5", "61 minutes")
	fx.publishedEvent(t, "kept", "issue:5")
	fx.gh.SetInstallationRequestBudget(budget)
	if err := fx.work(t); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain = %v, want the budget failure for River to retry", err)
	}
	if reads.Load() != 2 {
		t.Fatalf("issues/get read %d times, want 2", reads.Load())
	}
	if !fx.hasEvent(t, "kept") {
		t.Fatal("the issue's events were removed on an answer whose budget was not recorded")
	}
	if s := fx.state(t, "issue:5"); s == nil || s.Attempts != 1 || s.Code == nil || *s.Code != "gone_pending" {
		t.Fatalf("source state = %+v, want the earlier 410 kept and no failure recorded", s)
	}
}

// holdGone records that the source's current revision got a confirmed 410 ago, and makes it due again.
func (fx *failureFixture) holdGone(t *testing.T, scope, ago string) {
	t.Helper()
	if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET attempts = 1, last_error_code = 'gone_pending',
		last_attempt_at = now() - $1::interval, retry_at = now() - interval '1 second' WHERE source_scope = $2`, ago, scope); err != nil {
		t.Fatal(err)
	}
}

// differedGone records what the previous release writes when a 410 was followed by a differing answer: its usual
// 2-minute backoff, long since due.
func (fx *failureFixture) differedGone(t *testing.T, scope, ago string) {
	t.Helper()
	if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET attempts = 1, last_error_code = 'gone_unconfirmed',
		last_attempt_at = now() - $1::interval, retry_at = now() - $1::interval + interval '2 minutes' WHERE source_scope = $2`, ago, scope); err != nil {
		t.Fatal(err)
	}
}

// A daily pass reads only recent activity, so an issue is retired only when two attempts at least an hour apart each
// read a 410 while the repository reports issues on; any other answer keeps its events.
func TestIncrementalGoneIssueRetiresOnlyAfterTwoAttemptsAnHourApart(t *testing.T) {
	gone := answer(http.StatusGone, `{"message":"This issue was deleted"}`)
	for _, tc := range []struct {
		name    string
		held    string // age of an earlier confirmed 410, empty for none
		legacy  bool   // the earlier attempt is the previous release's differing answer, not a confirmed 410
		issues  bool   // has_issues of every repos/get
		second  http.HandlerFunc
		retired bool
		code    string
	}{
		{"first 410", "", false, true, gone, false, "gone_pending"},
		{"second 410 an hour later", "61 minutes", false, true, gone, true, ""},
		{"second 410 within the hour", "30 minutes", false, true, gone, false, "gone_pending"},
		{"second 410 with issues off", "61 minutes", false, false, gone, false, "issues_disabled"},
		{"second attempt finds the issue", "61 minutes", false, true, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
		}, false, "gone_unconfirmed"},
		{"410 an hour after the previous release's differing answer", "61 minutes", true, true, gone, false, "gone_pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFailureFixture(t)
			var reads atomic.Int32
			fx.issue5 = func(w http.ResponseWriter, r *http.Request) {
				if reads.Add(1) == 1 {
					gone(w, r)
					return
				}
				tc.second(w, r)
			}
			fx.routes["/repos/acme/api"] = func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"id":%d,"name":"api","full_name":"acme/api","has_issues":%v}`, apiRepoID, tc.issues)
			}
			fx.markQueued(t)
			switch {
			case tc.legacy:
				fx.differedGone(t, "issue:5", tc.held)
			case tc.held != "":
				fx.holdGone(t, "issue:5", tc.held)
			}
			fx.publishedEvent(t, "kept", "issue:5")
			if err := fx.work(t); err != nil {
				t.Fatalf("drain = %v", err)
			}
			if fx.hasEvent(t, "kept") == tc.retired || !fx.published(t, "issue:8") {
				t.Fatalf("events kept = %v, want retired %v; healthy published %v", fx.hasEvent(t, "kept"), tc.retired, fx.published(t, "issue:8"))
			}
			s := fx.state(t, "issue:5")
			if tc.retired {
				if s != nil {
					t.Fatalf("source state = %+v, want it acknowledged", s)
				}
				return
			}
			if s == nil || s.Quarantined || s.RetryAt == nil || s.Code == nil || *s.Code != tc.code {
				t.Fatalf("source state = %+v, want a backoff with %s", s, tc.code)
			}
			if tc.code == "gone_pending" {
				// The repeat read must come an hour later, not after the daily backoff of a source that failed often.
				if wait := time.Until(*s.RetryAt); wait < 59*time.Minute || wait > 61*time.Minute {
					t.Fatalf("retry in %v, want one hour", wait)
				}
				if wakes := fx.queuedWakes(t); len(wakes) != 1 || wakes[0].Sub(*s.RetryAt).Abs() > time.Second {
					t.Fatalf("wakes = %v, want one at %v", wakes, *s.RetryAt)
				}
			}
		})
	}
}
