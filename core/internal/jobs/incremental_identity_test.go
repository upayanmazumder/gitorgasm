package jobs_test

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// seedEvent publishes one event of scope for a repository of the test installation.
func (fx *failureFixture) seedEvent(t *testing.T, repositoryID int64, eventID, kind, scope string) {
	t.Helper()
	if _, err := fx.pool.Exec(t.Context(), `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES ($1, $2, $3, 7, 'alice', $4, now() - interval '2 days', false, $5)`, instID, repositoryID, eventID, kind, scope); err != nil {
		t.Fatal(err)
	}
}

func (fx *failureFixture) eventsOf(t *testing.T, repositoryID int64, scope string) int {
	t.Helper()
	var n int
	if err := fx.pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_events WHERE repository_id = $1 AND source_scope = $2`, repositoryID, scope).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// redirect5 answers issues/get for acme/api#5 with a 301 to location and counts reads of the target.
func (fx *failureFixture) redirect5(location string, target *atomic.Int32) {
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusMovedPermanently)
		_, _ = fmt.Fprint(w, `{"message":"Moved Permanently"}`)
	}
	fx.routes = map[string]http.HandlerFunc{location: func(w http.ResponseWriter, _ *http.Request) {
		target.Add(1)
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
	}}
}

// An issue moved to another repository of the installation: its old scope is published empty and the
// destination is queued, with a wake, for the same installation.
func TestIncrementalRetiresAMovedIssueAndQueuesItsDestination(t *testing.T) {
	fx := newFailureFixture(t)
	var followed, destination atomic.Int32
	fx.redirect5("/repositories/101/issues/3", &followed)
	fx.routes["/repos/acme/web/issues/3"] = func(w http.ResponseWriter, _ *http.Request) {
		destination.Add(1)
		_, _ = fmt.Fprint(w, issueJSON(3003, 3, time.Now().Add(-time.Hour)))
	}
	fx.routes["/repos/acme/web/issues/3/timeline"] = func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `[]`) }
	fx.seedEvent(t, apiRepoID, "old-open", "issue_open", "issue:5")
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if fx.issue5Gets.Load() != 1 || followed.Load() != 0 {
		t.Fatalf("issues/get reads = %d, redirect target reads = %d; want one read and no follow", fx.issue5Gets.Load(), followed.Load())
	}
	if fx.state(t, "issue:5") != nil || fx.eventsOf(t, apiRepoID, "issue:5") != 0 {
		t.Fatal("the moved issue's old scope must be published empty and acknowledged")
	}
	if destination.Load() != 1 || fx.eventsOf(t, webRepoID, "issue:3") != 1 || !fx.published(t, "issue:8") {
		t.Fatalf("destination reads = %d; the destination and the healthy source must be published in the same drain", destination.Load())
	}
	if wakes := fx.queuedWakes(t); len(wakes) != 1 {
		t.Fatalf("wakes = %v, want the destination's one durable wake", wakes)
	}
}

// A destination outside the installation: the old scope is published empty only when GitHub's Location answers the
// issue with its number in another repository; a refused Location keeps the events with a backoff. Nothing is
// queued for the other installation either way.
func TestIncrementalMovedIssueOutsideTheInstallation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		retired bool
	}{{"readable", http.StatusOK, true}, {"not found", http.StatusNotFound, false}, {"forbidden", http.StatusForbidden, false}} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFailureFixture(t)
			ctx := t.Context()
			other := &models.Installation{ID: 20, RepositorySelection: "all", Account: &models.Account{ID: 200, Login: "globex", Type: "Organization"}}
			if err := tenancy.UpsertInstallation(ctx, fx.pool, other); err != nil {
				t.Fatal(err)
			}
			if err := tenancy.UpsertRepositories(ctx, fx.pool, 20, []models.Repository{{ID: 555, Name: "site", FullName: "globex/site", Owner: models.Owner{ID: 200}}}, time.Now()); err != nil {
				t.Fatal(err)
			}
			var followed atomic.Int32
			fx.redirect5("/repositories/555/issues/3", &followed)
			fx.routes["/repositories/555/issues/3"] = func(w http.ResponseWriter, r *http.Request) {
				followed.Add(1)
				if tc.status != http.StatusOK {
					answer(tc.status, `{"message":"refused"}`)(w, r)
					return
				}
				_, _ = fmt.Fprintf(w, `{"id":3003,"number":3,"user":{"id":7,"login":"alice","type":"User"},"repository_url":"http://%s/repos/globex/site",`+
					`"created_at":"2026-10-26T10:00:00Z","updated_at":"2026-10-26T20:00:00Z","state":"open"}`, r.Host)
			}
			fx.routes["/repos/globex/site"] = func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, `{"id":555,"name":"site","full_name":"globex/site"}`)
			}
			fx.seedEvent(t, apiRepoID, "old-open", "issue_open", "issue:5")
			fx.markQueued(t)
			if err := fx.work(t); err != nil {
				t.Fatalf("drain: %v", err)
			}
			s := fx.state(t, "issue:5")
			if followed.Load() != 1 || (fx.eventsOf(t, apiRepoID, "issue:5") == 0) != tc.retired || (s == nil) != tc.retired || !fx.published(t, "issue:8") {
				t.Fatalf("destination reads %d, events %d, state %+v; retired should be %v", followed.Load(), fx.eventsOf(t, apiRepoID, "issue:5"), s, tc.retired)
			}
			if !tc.retired && (s.Quarantined || s.RetryAt == nil || s.OpenRun || s.Code == nil || *s.Code != "moved_outside_installation") {
				t.Fatalf("source state = %+v, want a backoff with its reason", s)
			}
			var dirty, jobs int
			if err := fx.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM contribution_dirty_sources WHERE repository_id = 555 OR installation_id = 20),
				(SELECT count(*) FROM river_job WHERE (args->>'installation_id')::bigint = 20)`).Scan(&dirty, &jobs); err != nil {
				t.Fatal(err)
			}
			if dirty != 0 || jobs != 0 {
				t.Fatalf("other installation: dirty %d, jobs %d; want nothing", dirty, jobs)
			}
		})
	}
}

// An issue list omits a moved issue, so a full-history replacement must keep the events of a scope whose own
// source still retries, here after a redirect that does not show where the issue went; a scope with no open
// source is still replaced.
func TestFullHistoryKeepsTheEventsOfAnIssueWhoseMoveIsUnproven(t *testing.T) {
	fx := newFailureFixture(t)
	ctx := t.Context()
	var followed atomic.Int32
	fx.redirect5("/somewhere/else", &followed)
	fx.seedEvent(t, apiRepoID, "old-open", "issue_open", "issue:5")
	fx.seedEvent(t, apiRepoID, "gone-open", "issue_open", "issue:6")
	fx.seedEvent(t, apiRepoID, "gone-pull", "pr_open", "pull:6")
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if s := fx.state(t, "issue:5"); s == nil || s.Code == nil || *s.Code != "unverified_redirect" {
		t.Fatalf("source state = %+v, want the move kept with its reason", s)
	}
	err := store.WithWorker(ctx, fx.worker, instID, func(tx pgx.Tx) error {
		run, err := contributions.BeginContributionRun(ctx, tx, instID, time.Now().UTC().Truncate(time.Second))
		if err != nil {
			return err
		}
		if !run.FullHistory {
			t.Fatal("the first pass must replace full history")
		}
		if _, err := contributions.ClaimRunRepository(ctx, tx, run, apiRepoID); err != nil {
			return err
		}
		// The pass lists neither issue nor the pull: issue:5 moved to an unknown place, issue:6 and pull:6 have no source.
		if err := contributions.StageContributionPage(ctx, tx, run.ID, apiRepoID, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}}); err != nil {
			return err
		}
		n, _, err := contributions.PublishContributionBatch(ctx, tx, run.ID, instID, time.Now, 10)
		if err == nil && n != 1 {
			t.Fatalf("published repositories = %d, want 1", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if fx.eventsOf(t, apiRepoID, "issue:5") != 1 {
		t.Fatal("a full-history pass deleted the events of an issue whose move is not proven")
	}
	// An unlisted issue may only have moved between pages, so its events stay until its own read settles it.
	if fx.eventsOf(t, apiRepoID, "issue:6") != 1 || fx.state(t, "issue:6") == nil {
		t.Fatal("a full-history pass must keep the events of an issue it did not list and queue its own read")
	}
	if fx.eventsOf(t, apiRepoID, "pull:6") != 0 {
		t.Fatal("a scope with no open source must still be replaced by a full-history pass")
	}
}

// A transfer that keeps its number is collected in its new repository, never as this repository's issue.
func TestIncrementalSameNumberTransferIsNotPublishedHere(t *testing.T) {
	fx := newFailureFixture(t)
	var followed, destination atomic.Int32
	fx.redirect5(fmt.Sprintf("/repositories/%d/issues/5", webRepoID), &followed)
	fx.routes["/repos/acme/web/issues/5"] = func(w http.ResponseWriter, _ *http.Request) {
		destination.Add(1)
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
	}
	fx.routes["/repos/acme/web/issues/5/timeline"] = func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `[]`) }
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if followed.Load() != 0 || fx.eventsOf(t, apiRepoID, "issue:5") != 0 || fx.state(t, "issue:5") != nil {
		t.Fatalf("the transferred issue was read %d times through the redirect or published under this repository", followed.Load())
	}
	if destination.Load() != 1 || fx.eventsOf(t, webRepoID, "issue:5") != 1 {
		t.Fatalf("destination reads = %d; the issue must be published in its new repository", destination.Load())
	}
}

// A move retires the old scope through the same publication as a deletion: a newer delivery that lands while
// the retirement waits for the scoring lock keeps the events until that revision is read.
func TestIncrementalMoveRetirementChecksTheLiveRevision(t *testing.T) {
	fx := newFailureFixture(t)
	var reads atomic.Int32
	fx.issue5 = func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) == 1 {
			w.Header().Set("Location", fmt.Sprintf("/repositories/%d/issues/3", webRepoID))
			w.WriteHeader(http.StatusMovedPermanently)
			return
		}
		answer(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)(w, r)
	}
	fx.routes["/repos/acme/web/issues/3"] = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(3003, 3, time.Now().Add(-time.Hour)))
	}
	fx.routes["/repos/acme/web/issues/3/timeline"] = func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `[]`) }
	fx.markQueued(t)
	fx.publishedEvent(t, "kept", "issue:5")
	ctx := t.Context()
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
		t.Fatalf("retirement of the old revision removed events that the newer revision still has to read: %+v", s)
	}
	if fx.eventsOf(t, webRepoID, "issue:3") != 1 {
		t.Fatal("the verified destination must still be queued and published")
	}
}

// After a rename is followed by the proven repository ID, the followed read decides as any issues/get does:
// a 404 can mean a transfer or missing access and keeps the facts, a 410 is a deletion once a second read confirms it
// an hour after an earlier confirmed 410.
func TestIncrementalFollowedRenameReadKeepsFactsUnlessGone(t *testing.T) {
	for _, tc := range []struct {
		status int
		kept   bool
		reads  int32
	}{{http.StatusNotFound, true, 1}, {http.StatusGone, false, 2}} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			fx := newFailureFixture(t)
			var followed atomic.Int32
			location := fmt.Sprintf("/repositories/%d/issues/5", apiRepoID)
			fx.redirect5(location, &followed)
			fx.routes[location] = func(w http.ResponseWriter, r *http.Request) {
				followed.Add(1)
				answer(tc.status, `{"message":"gone"}`)(w, r)
			}
			fx.seedEvent(t, apiRepoID, "kept", "issue_open", "issue:5")
			fx.markQueued(t)
			if tc.status == http.StatusGone {
				fx.holdGone(t, "issue:5", "2 hours")
			}
			if err := fx.work(t); err != nil {
				t.Fatalf("drain: %v", err)
			}
			s := fx.state(t, "issue:5")
			if followed.Load() != tc.reads || (fx.eventsOf(t, apiRepoID, "issue:5") == 1) != tc.kept || (s != nil) != tc.kept || !fx.published(t, "issue:8") {
				t.Fatalf("followed reads %d, events %d, state %+v; kept should be %v", followed.Load(), fx.eventsOf(t, apiRepoID, "issue:5"), s, tc.kept)
			}
			if tc.kept && (s.Quarantined || s.RetryAt == nil || s.Code == nil || *s.Code != "github_not_found") {
				t.Fatalf("source state = %+v, want a backoff with its reason", s)
			}
		})
	}
}

// A renamed repository redirects to itself by ID; the issue is collected as usual.
func TestIncrementalFollowsARenameRedirect(t *testing.T) {
	fx := newFailureFixture(t)
	var followed atomic.Int32
	fx.redirect5(fmt.Sprintf("/repositories/%d/issues/5", apiRepoID), &followed)
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if followed.Load() != 1 || fx.eventsOf(t, apiRepoID, "issue:5") != 1 || fx.state(t, "issue:5") != nil {
		t.Fatalf("rename target reads = %d; the issue must be published under its repository", followed.Load())
	}
}

// A redirect that names no verifiable issue keeps the published facts and backs the source off.
func TestIncrementalUnverifiedRedirectKeepsFactsAndBacksOff(t *testing.T) {
	fx := newFailureFixture(t)
	var followed atomic.Int32
	fx.redirect5("/somewhere/else", &followed)
	fx.seedEvent(t, apiRepoID, "kept", "issue_open", "issue:5")
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	s := fx.state(t, "issue:5")
	if s == nil || s.Quarantined || s.RetryAt == nil || s.OpenRun || s.Code == nil || *s.Code != "unverified_redirect" {
		t.Fatalf("source state = %+v, want a backoff with its reason", s)
	}
	if fx.eventsOf(t, apiRepoID, "issue:5") != 1 || followed.Load() != 0 || !fx.published(t, "issue:8") {
		t.Fatal("the facts must be kept, the target not read, and the queue drained")
	}
}

// An issue converted into a pull request: publishing the pull removes the issue scope's events, not its comments.
func TestIncrementalPullPublicationRetiresTheIssueAlias(t *testing.T) {
	for _, tc := range []struct {
		name    string
		base    int64
		retired bool
	}{{"same repository", apiRepoID, true}} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFailureFixture(t)
			at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second).Format(time.RFC3339)
			fx.issue5 = func(http.ResponseWriter, *http.Request) { t.Error("the pull source read issues/get") }
			fx.routes = map[string]http.HandlerFunc{
				"/repos/acme/api/pulls/5": func(w http.ResponseWriter, _ *http.Request) {
					_, _ = fmt.Fprintf(w, `{"id":5050,"number":5,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q,"state":"open","base":{"repo":{"id":%d}}}`, at, at, tc.base)
				},
				"/repos/acme/api/pulls/5/reviews": func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `[]`) },
			}
			fx.seedEvent(t, apiRepoID, "issue-open", "issue_open", "issue:5")
			fx.seedEvent(t, apiRepoID, "issue-close", "issue_close", "issue:5")
			fx.seedEvent(t, apiRepoID, "comment", "comment", "comment:55")
			if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "pull:5", time.Now().UTC(), false, false); err != nil {
				t.Fatal(err)
			}
			if err := fx.work(t); err != nil {
				t.Fatalf("drain: %v", err)
			}
			if fx.eventsOf(t, apiRepoID, "pull:5") != 1 || fx.eventsOf(t, apiRepoID, "comment:55") != 1 {
				t.Fatal("the pull must be published and the comment kept")
			}
			if got := fx.eventsOf(t, apiRepoID, "issue:5"); (got == 0) != tc.retired {
				t.Fatalf("issue:5 events = %d; retired should be %v", got, tc.retired)
			}
		})
	}
}

// A pull request answered without its base repository shows no repository, so it is not taken as this
// source's: the events stay and the source backs off.
func TestIncrementalKeepsPullFactsWhenTheAnswerNamesNoRepository(t *testing.T) {
	fx := newFailureFixture(t)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second).Format(time.RFC3339)
	fx.routes = map[string]http.HandlerFunc{
		"/repos/acme/api/pulls/5": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"id":5050,"number":5,"user":{"id":8,"login":"bob","type":"User"},"created_at":%q,"updated_at":%q,"state":"open"}`, at, at)
		},
		"/repos/acme/api/pulls/5/reviews": func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `[]`) },
	}
	fx.seedEvent(t, apiRepoID, "kept-pull", "pr_open", "pull:5")
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "pull:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if !fx.hasEvent(t, "kept-pull") || fx.eventsOf(t, apiRepoID, "pull:5") != 1 {
		t.Fatal("an answer without its repository replaced this source's events")
	}
	s := fx.state(t, "pull:5")
	if s == nil || s.Quarantined || s.RetryAt == nil || s.OpenRun || s.Code == nil || *s.Code != "repository_reassigned" {
		t.Fatalf("source state = %+v, want a backoff with its reason", s)
	}
}

// The stored name now belongs to another repository, whose pull request of the same number answers: its base
// repository ID shows that, so this source's events stay and it backs off until the rename is recorded.
func TestIncrementalKeepsPullFactsWhenTheStoredNameNowNamesAnotherRepository(t *testing.T) {
	fx := newFailureFixture(t)
	const otherRepoID = 777
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second).Format(time.RFC3339)
	fx.routes = map[string]http.HandlerFunc{
		"/repos/acme/api/pulls/5": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"id":9050,"number":5,"user":{"id":8,"login":"bob","type":"User"},"created_at":%q,"updated_at":%q,"state":"open","base":{"repo":{"id":%d}}}`, at, at, otherRepoID)
		},
		"/repos/acme/api/pulls/5/reviews": func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `[]`) },
	}
	fx.seedEvent(t, apiRepoID, "kept-pull", "pr_open", "pull:5")
	fx.seedEvent(t, apiRepoID, "issue-open", "issue_open", "issue:5")
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "pull:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if !fx.hasEvent(t, "kept-pull") || fx.eventsOf(t, apiRepoID, "pull:5") != 1 || fx.eventsOf(t, apiRepoID, "issue:5") != 1 {
		t.Fatal("the other repository's pull request replaced this source's events")
	}
	s := fx.state(t, "pull:5")
	if s == nil || s.Quarantined || s.RetryAt == nil || s.OpenRun || s.Code == nil || *s.Code != "repository_reassigned" {
		t.Fatalf("source state = %+v, want a backoff with its reason", s)
	}
}

// A named target that repos/get refuses does not show where the issue is: the published facts stay and the
// source backs off on the normal finite schedule with that reason, never quarantined.
func TestIncrementalRefusedRedirectTargetKeepsFactsAndBacksOff(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusUnprocessableEntity} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			fx := newFailureFixture(t)
			var followed atomic.Int32
			fx.redirect5("/repos/acme/hidden/issues/3", &followed)
			fx.routes["/repos/acme/hidden"] = func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_, _ = fmt.Fprint(w, `{"message":"refused"}`)
			}
			fx.seedEvent(t, apiRepoID, "kept", "issue_open", "issue:5")
			fx.markQueued(t)
			before := time.Now()
			if err := fx.work(t); err != nil {
				t.Fatalf("drain: %v", err)
			}
			s := fx.state(t, "issue:5")
			if s == nil || s.Quarantined || s.OpenRun || s.Attempts != 1 || s.Code == nil || *s.Code != "redirect_target_unavailable" {
				t.Fatalf("source state = %+v, want one attempt backed off with its reason", s)
			}
			if wait := s.RetryAt.Sub(before); wait < 50*time.Second || wait > 2*time.Minute {
				t.Fatalf("first retry in %s, want the one-minute first backoff", wait)
			}
			if fx.eventsOf(t, apiRepoID, "issue:5") != 1 || followed.Load() != 0 || !fx.published(t, "issue:8") {
				t.Fatal("the facts must be kept, the target not read, and the queue drained")
			}
		})
	}
}

// A target hidden from this installation does not show where the issue went: GitHub's Location is read once,
// answers 404, and the events stay with a backoff, nothing queued elsewhere.
func TestIncrementalRedirectToAHiddenRepositoryKeepsTheSource(t *testing.T) {
	fx := newFailureFixture(t)
	var followed atomic.Int32
	fx.redirect5("/repos/globex/hidden/issues/3", &followed)
	fx.routes["/repos/globex/hidden/issues/3"] = func(w http.ResponseWriter, r *http.Request) {
		followed.Add(1)
		answer(http.StatusNotFound, `{"message":"Not Found"}`)(w, r)
	}
	fx.routes["/repos/globex/hidden"] = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
	}
	fx.seedEvent(t, apiRepoID, "old-open", "issue_open", "issue:5")
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	s := fx.state(t, "issue:5")
	if fx.eventsOf(t, apiRepoID, "issue:5") != 1 || followed.Load() != 1 || !fx.published(t, "issue:8") {
		t.Fatalf("events %d, destination reads %d; the events must stay and the Location be read once", fx.eventsOf(t, apiRepoID, "issue:5"), followed.Load())
	}
	if s == nil || s.Quarantined || s.RetryAt == nil || s.OpenRun || s.Code == nil || *s.Code != "moved_outside_installation" {
		t.Fatalf("source state = %+v, want a backoff with its reason", s)
	}
	if wakes := fx.queuedWakes(t); len(wakes) != 1 {
		t.Fatalf("wakes = %v, want only the backoff's own wake", wakes)
	}
}

// The repository was renamed and a new repository took its old name before the stored name was synced:
// the read by the old name answers the other repository's issue, which must not replace this source's events.
func TestIncrementalKeepsFactsWhenTheStoredNameNowNamesAnotherRepository(t *testing.T) {
	fx := newFailureFixture(t)
	const otherRepoID = 777
	fx.routes["/repos/acme/api"] = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":%d,"name":"api","full_name":"acme/api","has_issues":true}`, otherRepoID)
	}
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(9005, 5, time.Now().Add(-time.Hour)))
	}
	fx.seedEvent(t, apiRepoID, "kept", "issue_open", "issue:5")
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if !fx.hasEvent(t, "kept") || fx.hasEvent(t, fmt.Sprintf("%d:issue_open:9005", apiRepoID)) || !fx.published(t, "issue:8") {
		t.Fatalf("kept %v, other %v; the other repository's issue replaced this source's events", fx.hasEvent(t, "kept"), fx.hasEvent(t, fmt.Sprintf("%d:issue_open:9005", apiRepoID)))
	}
	s := fx.state(t, "issue:5")
	if s == nil || s.Quarantined || s.RetryAt == nil || s.OpenRun || s.Code == nil || *s.Code != "repository_reassigned" {
		t.Fatalf("source state = %+v, want a backoff with its reason", s)
	}
}

// Publication retires an unlisted issue only after its own issues/get answered 404. An issue that answers but whose
// stored name repos/get no longer finds is recorded with another parked reason, so that 404 can never retire it.
func TestIncrementalRecordsARepository404OfAnIssueApartFromItsOwn404(t *testing.T) {
	for _, tc := range []struct{ name, code string }{{"issue 404", "github_not_found"}, {"repository 404", "issue_repository_unverified"}} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFailureFixture(t)
			fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
				if tc.code == "github_not_found" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
					return
				}
				_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
			}
			if tc.code != "github_not_found" {
				fx.routes["/repos/acme/api"] = func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusNotFound)
					_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
				}
			}
			fx.seedEvent(t, apiRepoID, "old-open", "issue_open", "issue:5")
			if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:5", time.Now().UTC(), false, false); err != nil {
				t.Fatal(err)
			}
			if err := fx.work(t); err != nil {
				t.Fatalf("drain: %v", err)
			}
			s := fx.state(t, "issue:5")
			if s == nil || s.Quarantined || s.Code == nil || *s.Code != tc.code || fx.eventsOf(t, apiRepoID, "issue:5") != 1 {
				t.Fatalf("source state = %+v, want the events kept with %s", s, tc.code)
			}
		})
	}
}
