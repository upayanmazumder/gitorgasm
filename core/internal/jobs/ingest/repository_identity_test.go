package ingest

import (
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// seedEvent publishes one event of scope for repository 30 of installation 11.
func (f repositoryFixture) seedEvent(t *testing.T, eventID, kind, scope string) {
	t.Helper()
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 30, $1, 7, 'alice', $2, now() - interval '2 days', false, $3)`, eventID, kind, scope)
}

func (f repositoryFixture) eventsOf(t *testing.T, scope string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(t.Context(), `SELECT count(*) FROM contribution_events WHERE installation_id = 11 AND repository_id = 30 AND source_scope = $1`, scope).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// collectAndPublish runs repository 30's job of the fixture's run to its publication.
func (f repositoryFixture) collectAndPublish(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	f.collectAndPublishWith(t, repositoryTestGitHub(t, handler))
}

// collectAndPublishWith runs the job against gh.
func (f repositoryFixture) collectAndPublishWith(t *testing.T, gh *github.Client) {
	t.Helper()
	f.dispatch(t, 500)
	worker := &RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}
	if err := worker.Work(t.Context(), f.job(t, 30)); err != nil {
		t.Fatal(err)
	}
	var published bool
	if err := f.owner.QueryRow(t.Context(), `SELECT published_at IS NOT NULL FROM contribution_run_repositories WHERE run_id = $1 AND repository_id = 30`, f.run.ID).Scan(&published); err != nil || !published {
		t.Fatalf("repository published = %v, %v", published, err)
	}
}

// A full-history pass replaces every event of the repository, except an issue that redirected elsewhere: its
// facts stay, and its own source, which alone verifies a move, is queued and woken.
func TestFullHistoryPassKeepsAnIssueItCannotLocate(t *testing.T) {
	for _, tc := range []struct{ name, location string }{
		{"unverified target", "/somewhere/else"}, {"refused target", "/repos/acme/hidden/issues/3"}, {"moved", "/repositories/31/issues/3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
			if !f.run.FullHistory {
				t.Fatal("the fixture's first run must replace full history")
			}
			f.seedEvent(t, "30:issue_open:7007", "issue_open", "issue:7")
			f.seedEvent(t, "30:issue_close:1", "issue_close", "issue:7")
			f.seedEvent(t, "30:pr_open:6006", "pr_open", "pull:6")
			at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
			f.collectAndPublish(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/issues":
					_, _ = fmt.Fprintf(w, `[{"id":7007,"number":7,"updated_at":%q}]`, at)
				case "/repos/org/repo/issues/7":
					w.Header().Set("Location", tc.location)
					w.WriteHeader(http.StatusMovedPermanently)
				case "/repos/acme/hidden":
					w.WriteHeader(http.StatusNotFound)
				default:
					_, _ = io.WriteString(w, `[]`)
				}
			})
			if got := f.eventsOf(t, "issue:7"); got != 2 {
				t.Fatalf("issue:7 events = %d, want both kept", got)
			}
			if got := f.eventsOf(t, "pull:6"); got != 0 {
				t.Fatalf("pull:6 events = %d; the rest of the repository must still be replaced", got)
			}
			var dirty, wakes int
			if err := f.owner.QueryRow(t.Context(), `SELECT
				(SELECT count(*) FROM contribution_dirty_sources WHERE installation_id = 11 AND repository_id = 30 AND source_scope = 'issue:7' AND quarantined_at IS NULL),
				(SELECT count(*) FROM river_job WHERE kind = $1 AND state IN ('available', 'scheduled') AND (args->>'installation_id')::bigint = 11)`,
				queue.IngestIncremental{}.Kind()).Scan(&dirty, &wakes); err != nil {
				t.Fatal(err)
			}
			if dirty != 1 || wakes != 1 {
				t.Fatalf("dirty issue:7 = %d, wakes = %d; want the source queued with one wake", dirty, wakes)
			}
		})
	}
}

// A later read of the same issue in the same pass wins over an earlier kept one.
func TestFullHistoryPassReplacesAKeptIssueItCompleted(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	f.seedEvent(t, "30:issue_close:1", "issue_close", "issue:7")
	at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	reads := 0
	f.collectAndPublish(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/issues":
			// The listing moved while it was read, so issue 7 appears twice.
			_, _ = fmt.Fprintf(w, `[{"id":7007,"number":7,"updated_at":%q},{"id":6006,"number":6,"updated_at":%q},{"id":7007,"number":7,"updated_at":%q}]`, at, at, at)
		case "/repos/org/repo/issues/7":
			if reads++; reads == 1 {
				w.Header().Set("Location", "/somewhere/else")
				w.WriteHeader(http.StatusMovedPermanently)
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":7007,"number":7,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q,"state":"open"}`, at, at)
		case "/repos/org/repo/issues/6":
			_, _ = fmt.Fprintf(w, `{"id":6006,"number":6,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q,"state":"open"}`, at, at)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	})
	var kinds []string
	if err := f.owner.QueryRow(t.Context(), `SELECT array_agg(kind ORDER BY kind) FROM contribution_events WHERE repository_id = 30 AND source_scope = 'issue:7'`).Scan(&kinds); err != nil {
		t.Fatal(err)
	}
	if len(kinds) != 1 || kinds[0] != "issue_open" {
		t.Fatalf("issue:7 kinds = %v, want only the completed read's open event", kinds)
	}
}

// An issue converted into a pull request of the same repository: the full pass's publication deletes the
// issue scope's events through completed_scopes, and keeps the comments.
func TestRepositoryPassPublicationRetiresTheIssueAlias(t *testing.T) {
	for _, tc := range []struct {
		name    string
		base    int64
		retired bool
	}{{"same repository", 30, true}, {"no base repository", 0, false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
			// A windowed pass deletes only what it replaced, so the alias is what removes the issue scope.
			f.exec(t, `UPDATE contribution_runs SET full_history = false WHERE id = $1`, f.run.ID)
			f.seedEvent(t, "30:issue_open:5005", "issue_open", "issue:5")
			f.seedEvent(t, "30:comment:55", "comment", "comment:55")
			at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
			f.collectAndPublish(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/pulls":
					_, _ = fmt.Fprintf(w, `[{"id":5050,"number":5,"updated_at":%q}]`, at)
				case "/repos/org/repo/pulls/5":
					_, _ = fmt.Fprintf(w, `{"id":5050,"number":5,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q,"state":"open","base":{"repo":{"id":%d}}}`, at, at, tc.base)
				case "/repos/org/repo/issues/comments":
					_, _ = fmt.Fprintf(w, `[{"id":55,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q}]`, at, at)
				default:
					_, _ = io.WriteString(w, `[]`)
				}
			})
			if f.eventsOf(t, "pull:5") != 1 || f.eventsOf(t, "comment:55") != 1 {
				t.Fatalf("pull:5 = %d, comment:55 = %d; want the pull published and the comment kept", f.eventsOf(t, "pull:5"), f.eventsOf(t, "comment:55"))
			}
			if got := f.eventsOf(t, "issue:5"); (got == 0) != tc.retired {
				t.Fatalf("issue:5 events = %d; retired should be %v", got, tc.retired)
			}
		})
	}
}

// The wake for a kept issue is booked under the producers' wake lock, so a producer that is queueing the drain at the
// same moment leaves one job, not two.
func TestFullHistoryPassWakesKeptSourcesUnderTheWakeLock(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	f.seedEvent(t, "30:issue_open:7007", "issue_open", "issue:7")
	at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	f.dispatch(t, 500)
	kind := queue.IngestIncremental{}.Kind()
	held, err := f.owner.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback(t.Context()) }()
	if err := contributions.LockIngestionWakes(t.Context(), held, 11, kind); err != nil {
		t.Fatal(err)
	}
	// This test holds the lock while it waits, so it lifts the producer's short idle limit.
	if _, err := held.Exec(t.Context(), `SELECT set_config('idle_in_transaction_session_timeout', '0', true)`); err != nil {
		t.Fatal(err)
	}
	worker := &RepositoryWorker{Pool: f.worker, GitHub: repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/issues":
			_, _ = fmt.Fprintf(w, `[{"id":7007,"number":7,"updated_at":%q}]`, at)
		case "/repos/org/repo/issues/7":
			w.Header().Set("Location", "/somewhere/else")
			w.WriteHeader(http.StatusMovedPermanently)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	}), Now: time.Now}
	job := f.job(t, 30)
	done := make(chan error, 1)
	go func() { done <- worker.Work(t.Context(), job) }()
	// Either the pass waits for the lock, or it has already booked its own wake without it.
	var finished bool
	for waiting := false; !waiting && !finished; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			finished = true
		case <-time.After(10 * time.Millisecond):
			if err := f.owner.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
				AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := f.client.InsertTx(t.Context(), held, queue.IngestIncremental{InstallationID: 11}, nil); err != nil {
		t.Fatal(err)
	}
	if err := held.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !finished {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	var wakes int
	if err := f.owner.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = $1 AND state IN ('available', 'scheduled')
		AND (args->>'installation_id')::bigint = 11`, kind).Scan(&wakes); err != nil {
		t.Fatal(err)
	}
	if wakes != 1 {
		t.Fatalf("wakes = %d; want the pass to count the job the other producer queued", wakes)
	}
}
