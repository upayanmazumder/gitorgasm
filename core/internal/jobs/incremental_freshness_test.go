package jobs_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

type freshnessView struct {
	backlog    maintenance.DirtySourceBacklog
	state      scores.ScoringState
	processing scores.ProcessingStatus
}

// freshness reads what an operator and a member see: the backlog gauges and the member's status reads.
func (fx *failureFixture) freshness(t *testing.T, userID int64) freshnessView {
	t.Helper()
	ctx := t.Context()
	var out freshnessView
	snapshot, err := maintenance.NewSystem(testdb.System(t, fx.pool)).JobMetrics(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	out.backlog = snapshot.DirtySources
	if err := store.WithInstallation(ctx, testdb.API(t, fx.pool), testdb.Session(t, fx.pool, userID, instID), instID, func(tx pgx.Tx) error {
		if out.state, err = scores.GetScoringState(ctx, tx, instID, userID); err != nil {
			return err
		}
		out.processing, err = scores.GetProcessingStatus(ctx, tx, instID, userID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// age is what the backlog alert reads: the older of the pending and backed-off ages.
func (v freshnessView) age() time.Duration {
	var age time.Duration
	for _, at := range []*time.Time{v.backlog.OldestPending, v.backlog.OldestBackoff} {
		if at != nil {
			age = max(age, time.Since(*at))
		}
	}
	return age
}

// An old source that keeps failing stays visible: its age survives retries, a new delivery, backoff and
// a worker restart until it is quarantined or published, and the status reads say the data is incomplete.
func TestIncrementalFailingSourceKeepsBacklogAgeAndReportsIncompleteData(t *testing.T) {
	fx := newFailureFixture(t)
	ctx := t.Context()
	var userID int64
	if err := fx.pool.QueryRow(ctx, `WITH added AS (INSERT INTO users (github_id, login) VALUES (7, 'alice') RETURNING id)
		INSERT INTO user_installations (user_id, installation_id) SELECT id, $1 FROM added RETURNING user_id`, instID).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	fx.markQueued(t)
	if _, err := fx.pool.Exec(ctx, `UPDATE contribution_dirty_sources SET first_requested_at = now() - interval '2 days' WHERE source_scope = 'issue:5'`); err != nil {
		t.Fatal(err)
	}
	const old = 47 * time.Hour
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprint(w, `{"message":"Server Error"}`)
	}
	// Short retries: each job attempt fails and keeps the run.
	for range 2 {
		if err := fx.work(t); err == nil {
			t.Fatal("drain succeeded while GitHub failed")
		}
		if v := fx.freshness(t, userID); v.age() < old || v.backlog.Pending != 2 || !v.state.PendingWork {
			t.Fatalf("during retries: age %s, backlog %+v, state %+v", v.age(), v.backlog, v.state)
		}
	}
	// A new delivery moves requested_at but not the first request.
	if err := contributions.MarkDirtySource(ctx, fx.pool, instID, apiRepoID, "issue:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if v := fx.freshness(t, userID); v.age() < old {
		t.Fatalf("a new delivery reset the backlog age to %s", v.age())
	}
	// After the bound the source backs off and the rest of the queue drains.
	if _, err := fx.pool.Exec(ctx, `UPDATE contribution_dirty_sources SET attempts = 7 WHERE source_scope = 'issue:5'`); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err != nil {
		t.Fatal(err)
	}
	// From here only the dirty sources may report a failure; the job attempts above recorded their own.
	if _, err := fx.pool.Exec(ctx, `UPDATE scoring_state SET last_failed_at = NULL`); err != nil {
		t.Fatal(err)
	}
	retry := fx.state(t, "issue:5")
	if retry == nil || retry.RetryAt == nil || !fx.published(t, "issue:8") {
		t.Fatalf("source state = %+v, want a backoff", retry)
	}
	v := fx.freshness(t, userID)
	if v.age() < old || v.backlog.Backoff != 1 || v.backlog.Pending != 0 {
		t.Fatalf("during backoff: age %s, backlog %+v", v.age(), v.backlog)
	}
	if !v.state.PendingWork || v.state.IngestionFailed || v.state.DeferredSources != 1 || v.state.QuarantinedSources != 0 ||
		v.state.NextRetryAt == nil || !v.state.NextRetryAt.Equal(retry.RetryAt.UTC()) {
		t.Fatalf("scoring state during backoff = %+v, want pending with the retry time", v.state)
	}
	if got := v.processing.Ingestion; got.State != "retrying" || got.RetryAt == nil || got.RetryAt.Sub(*retry.RetryAt).Abs() > time.Second {
		t.Fatalf("ingestion during backoff = %+v, want retrying at %v", got, *retry.RetryAt)
	}
	// A worker restart reads the same durable state; the retry falls due, its wake runs and the object is now malformed.
	if _, err := fx.pool.Exec(ctx, `UPDATE contribution_dirty_sources SET retry_at = now() - interval '1 second' WHERE source_scope = 'issue:5';
		DELETE FROM river_job WHERE kind = 'ingest_incremental'`); err != nil {
		t.Fatal(err)
	}
	if v := fx.freshness(t, userID); v.age() < old || v.backlog.Pending != 1 {
		t.Fatalf("after restart: age %s, backlog %+v", v.age(), v.backlog)
	}
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"id":5005,"number":5,"state":"open"}`)
	}
	if err := fx.work(t); err != nil {
		t.Fatal(err)
	}
	if s := fx.state(t, "issue:5"); s == nil || !s.Quarantined {
		t.Fatalf("source state = %+v, want quarantined", s)
	}
	v = fx.freshness(t, userID)
	if v.age() != 0 || v.backlog.Pending+v.backlog.Backoff != 0 || v.backlog.Quarantined["invalid_object"] != 1 {
		t.Fatalf("after quarantine: age %s, backlog %+v", v.age(), v.backlog)
	}
	if v.state.PendingWork || !v.state.IngestionFailed || v.state.QuarantinedSources != 1 || v.state.DeferredSources != 0 || v.state.NextRetryAt != nil {
		t.Fatalf("scoring state after quarantine = %+v, want incomplete data with no pending work", v.state)
	}
	if v.processing.Ingestion.State != "failed" {
		t.Fatalf("ingestion after quarantine = %+v, want failed", v.processing.Ingestion)
	}
	// A new delivery reopens the source at its first request; publishing it clears the backlog.
	if err := contributions.MarkDirtySource(ctx, fx.pool, instID, apiRepoID, "issue:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if v := fx.freshness(t, userID); v.age() < old || v.state.IngestionFailed || v.state.QuarantinedSources != 0 {
		t.Fatalf("reopened source: age %s, state %+v", v.age(), v.state)
	}
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
	}
	if err := fx.work(t); err != nil {
		t.Fatal(err)
	}
	v = fx.freshness(t, userID)
	if v.age() != 0 || v.backlog.Pending+v.backlog.Backoff != 0 || len(v.backlog.Quarantined) != 0 || v.state.PendingWork || v.state.IngestionFailed {
		t.Fatalf("after publication: age %s, backlog %+v, state %+v", v.age(), v.backlog, v.state)
	}
}

// A drain that succeeds after its own transient failure clears that failure, but never one that a full pass recorded.
func TestIncrementalSuccessfulRetryClearsOnlyItsOwnFailure(t *testing.T) {
	fx := newFailureFixture(t)
	ctx := t.Context()
	var userID int64
	if err := fx.pool.QueryRow(ctx, `WITH added AS (INSERT INTO users (github_id, login) VALUES (7, 'alice') RETURNING id)
		INSERT INTO user_installations (user_id, installation_id) SELECT id, $1 FROM added RETURNING user_id`, instID).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	fx.markQueued(t)
	fx.issue5 = answer(http.StatusBadGateway, `{"message":"Server Error"}`)
	if err := fx.work(t); err == nil {
		t.Fatal("drain succeeded while GitHub failed")
	}
	if v := fx.freshness(t, userID); !v.state.IngestionFailed {
		t.Fatalf("after the failed attempt: %+v", v.state)
	}
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
	}
	if err := fx.work(t); err != nil {
		t.Fatal(err)
	}
	if v := fx.freshness(t, userID); v.state.IngestionFailed || v.processing.Ingestion.State == "failed" {
		t.Fatalf("after the successful retry: state %+v, ingestion %+v", v.state, v.processing.Ingestion)
	}
	// A full pass failed; a later successful drain leaves that failure for the next full pass to clear.
	if err := contributions.RecordIngestionFailure(ctx, fx.pool, instID, "incomplete_repository_coverage"); err != nil {
		t.Fatal(err)
	}
	if err := contributions.MarkDirtySource(ctx, fx.pool, instID, webRepoID, "issue:8", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err != nil {
		t.Fatal(err)
	}
	if v := fx.freshness(t, userID); !v.state.IngestionFailed || v.processing.Ingestion.State != "failed" {
		t.Fatalf("a drain cleared a full pass failure: state %+v, ingestion %+v", v.state, v.processing.Ingestion)
	}
	// A drain that fails after the full pass failed does not take over that failure, so its later success keeps it.
	if err := contributions.MarkDirtySource(ctx, fx.pool, instID, apiRepoID, "issue:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	fx.issue5 = answer(http.StatusBadGateway, `{"message":"Server Error"}`)
	if err := fx.work(t); err == nil {
		t.Fatal("drain succeeded while GitHub failed")
	}
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
	}
	if err := fx.work(t); err != nil {
		t.Fatal(err)
	}
	var code *string
	if err := fx.pool.QueryRow(ctx, `SELECT last_error FROM scoring_state WHERE installation_id = $1`, instID).Scan(&code); err != nil {
		t.Fatal(err)
	}
	if v := fx.freshness(t, userID); !v.state.IngestionFailed || code == nil || *code != "incomplete_repository_coverage" {
		t.Fatalf("a failed then successful drain cleared a full pass failure: state %+v, last_error %v", v.state, code)
	}
}

// A source that GitHub cannot show, or whose new place it does not show, or whose deletion it did not confirm or has yet to repeat, keeps its events and its retry, but while it waits it is not pending work,
// so the scores turn fresh and ingestion completes; once its retry is due it counts again.
func TestParkedMissingSourceDoesNotKeepScoresPending(t *testing.T) {
	fx := newFailureFixture(t)
	ctx := t.Context()
	var userID int64
	if err := fx.pool.QueryRow(ctx, `WITH added AS (INSERT INTO users (github_id, login) VALUES (7, 'alice') RETURNING id)
		INSERT INTO user_installations (user_id, installation_id) SELECT id, $1 FROM added RETURNING user_id`, instID).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	fx.markQueued(t)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
	}
	if err := fx.work(t); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.pool.Exec(ctx, `UPDATE scoring_state SET last_failed_at = NULL, last_ingested_at = now()`); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"github_not_found", "comment_parent_unverified", "issue_repository_unverified", "issues_disabled", "gone_unconfirmed", "gone_pending",
		"unverified_redirect", "redirect_target_unavailable", "moved_outside_installation"} {
		if _, err := fx.pool.Exec(ctx, `UPDATE contribution_dirty_sources SET last_error_code = $1 WHERE source_scope = 'issue:5'`, code); err != nil {
			t.Fatal(err)
		}
		s := fx.state(t, "issue:5")
		if s == nil || s.RetryAt == nil || !s.RetryAt.After(time.Now()) || len(fx.queuedWakes(t)) == 0 {
			t.Fatalf("%s: source %+v, wakes %v, want a kept row with a booked retry", code, s, fx.queuedWakes(t))
		}
		v := fx.freshness(t, userID)
		if v.state.PendingWork || v.state.IngestionFailed || v.state.DeferredSources != 1 {
			t.Fatalf("%s: scoring state %+v, want no pending work and one deferred source", code, v.state)
		}
		if got := v.processing.Ingestion; got.State != "complete" || got.RetryAt != nil {
			t.Fatalf("%s: ingestion %+v, want complete", code, got)
		}
	}
	// Any other backed-off failure stays pending work; a reassigned name is settled by the next metadata sync.
	for _, code := range []string{"github_unavailable", "repository_reassigned"} {
		if _, err := fx.pool.Exec(ctx, `UPDATE contribution_dirty_sources SET last_error_code = $1 WHERE source_scope = 'issue:5'`, code); err != nil {
			t.Fatal(err)
		}
		if v := fx.freshness(t, userID); !v.state.PendingWork || v.processing.Ingestion.State != "retrying" {
			t.Fatalf("%s: state %+v, ingestion %+v, want pending and retrying", code, v.state, v.processing.Ingestion)
		}
	}
	// A parked source whose retry is due is work again.
	if _, err := fx.pool.Exec(ctx, `UPDATE contribution_dirty_sources SET last_error_code = 'github_not_found', retry_at = now() - interval '1 second' WHERE source_scope = 'issue:5'`); err != nil {
		t.Fatal(err)
	}
	if v := fx.freshness(t, userID); !v.state.PendingWork || v.processing.Ingestion.State == "complete" {
		t.Fatalf("due retry: state %+v, ingestion %+v, want pending", v.state, v.processing.Ingestion)
	}
	if !fx.published(t, "issue:8") {
		t.Fatal("the healthy source was not published")
	}
}
