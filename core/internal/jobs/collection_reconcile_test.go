package jobs_test

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A daily full pass neither deletes a surviving comment its comment scan missed nor keeps a deleted
// issue that sent no webhook: both are read on their own. Only the issue GitHub reports as deleted (410) is
// retired; an unlisted issue that answers 404 keeps its events, since a 404 does not prove a deletion.
func TestFullPassConfirmsUnseenCommentsAndIssuesBeforeRetiringThem(t *testing.T) {
	// The pass books the drain itself, and a drain already queued serves it with no second one.
	t.Run("empty queue", func(t *testing.T) { fullPassConfirmsUnseenSources(t, false) })
	t.Run("drain queued", func(t *testing.T) { fullPassConfirmsUnseenSources(t, true) })
}

func fullPassConfirmsUnseenSources(t *testing.T, queued bool) {
	t.Helper()
	var issue5Reads, issue6Reads, issue7Reads, comment22Reads atomic.Int32
	f := &fakeGitHub{contributions: true}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f.key = key
	base := f.handler(t)
	old := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	comment := func(id int64) string {
		return fmt.Sprintf(`{"id":%d,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q,"issue_url":"https://api.github.com/repos/acme/api/issues/5"}`,
			id, old.Format(time.RFC3339), old.Format(time.RFC3339))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/api/issues":
			if r.URL.Query().Get("sort") == "created" {
				_, _ = fmt.Fprint(w, `[`+issueJSON(6006, 6, old)+`]`)
				return
			}
			_, _ = fmt.Fprint(w, `[]`)
		case "/repos/acme/api/issues/comments":
			// Comment 22 still exists but moved to a page the scan had already read.
			_, _ = fmt.Fprint(w, `[`+comment(21)+`]`)
		case "/repos/acme/api/issues/comments/22":
			comment22Reads.Add(1)
			_, _ = fmt.Fprint(w, comment(22))
		case "/repos/acme/api/issues/5":
			issue5Reads.Add(1)
			w.WriteHeader(http.StatusGone)
			_, _ = fmt.Fprint(w, `{"message":"This issue was deleted"}`)
		case "/repos/acme/api/issues/7":
			issue7Reads.Add(1)
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
		case "/repos/acme/api/issues/6":
			issue6Reads.Add(1)
			_, _ = fmt.Fprint(w, issueJSON(6006, 6, old))
		case "/repos/acme/api":
			_, _ = fmt.Fprintf(w, `{"id":%d,"name":"api","full_name":"acme/api","has_issues":true}`, apiRepoID)
		default:
			base.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	gh := github.New(&config.GitHub{AppID: 42, PrivateKey: key, APIBaseURL: srv.URL, WebBaseURL: srv.URL, RequestTimeout: 5 * time.Second})
	pool := testdb.New(t)
	worker := testdb.Worker(t, pool)
	ctx := t.Context()
	seedStale(t, pool)
	if err := work(t, &sync.Worker{Pool: worker, GitHub: gh}); err != nil {
		t.Fatal(err)
	}
	// Pick the day of the week on which this repository's full pass lists every issue.
	at := time.Now().UTC()
	for !contributions.IssueInventoryDue(models.ContributionWindow{Until: at, ActivitySince: at.Add(-time.Hour)}, apiRepoID) {
		at = at.Add(24 * time.Hour)
	}
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM river_job`, nil},
		{`INSERT INTO river_job (kind, queue, args, state, scheduled_at, max_attempts)
			SELECT 'ingest_incremental', 'github', jsonb_build_object('installation_id', $1::bigint), 'available', now() - interval '1 minute', 8
			WHERE $2::boolean`, []any{instID, queued}},
		{`INSERT INTO scoring_state (installation_id, generation, input_version, last_ingested_at, data_as_of) VALUES ($1, 3, $2, $3, $3)`,
			[]any{instID, contributions.InputVersion, at.Add(-24 * time.Hour)}},
		{`INSERT INTO repository_ingest_state (repository_id, ingested_until) SELECT github_id, $2 FROM repositories WHERE installation_id = $1`,
			[]any{instID, at.Add(-24 * time.Hour)}},
		{`INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope) VALUES
			($1, $2, '100:issue_open:5005', 7, 'alice', 'issue_open', $3, false, 'issue:5'),
			($1, $2, '100:issue_open:6006', 7, 'alice', 'issue_open', $3, false, 'issue:6'),
			($1, $2, '100:issue_open:7007', 7, 'alice', 'issue_open', $3, false, 'issue:7'),
			($1, $2, '100:comment:21', 7, 'alice', 'comment', $3, false, 'comment:21'),
			($1, $2, '100:comment:22', 7, 'alice', 'comment', $3, false, 'comment:22')`, []any{instID, apiRepoID, old}},
	} {
		if _, err := pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	clock := func() time.Time { return at }
	ingester := &ingest.Worker{Pool: worker, Now: clock}
	collector := &ingest.RepositoryWorker{Pool: worker, GitHub: gh, Now: clock}
	if err := drainRepositoryJobs(t, pool, ingester, collector, 1); err != nil {
		t.Fatalf("full pass: %v", err)
	}
	scopes := func(query string) []string {
		rows, err := pool.Query(ctx, query, instID, apiRepoID)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	published := func() []string {
		return scopes(`SELECT source_scope FROM contribution_events WHERE installation_id = $1 AND repository_id = $2 AND kind <> 'commit' ORDER BY 1`)
	}
	if got := published(); !slices.Equal(got, []string{"comment:21", "comment:22", "issue:5", "issue:6", "issue:7"}) {
		t.Fatalf("after the full pass, published = %v; an unseen source was retired without its own read", got)
	}
	if got := scopes(`SELECT source_scope FROM contribution_dirty_sources WHERE installation_id = $1 AND repository_id = $2 ORDER BY 1`); !slices.Equal(got, []string{"comment:22", "issue:5", "issue:7"}) {
		t.Fatalf("dirty sources = %v, want the unseen comment and the unlisted issues", got)
	}
	var wakes int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1`, queue.IngestIncremental{}.Kind()).Scan(&wakes); err != nil || wakes != 1 {
		t.Fatalf("incremental wakes = %d, %v; want exactly one drain for the final publication", wakes, err)
	}
	var due int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1 AND state = 'available' AND scheduled_at <= now()`,
		queue.IngestIncremental{}.Kind()).Scan(&due); err != nil || due != 1 {
		t.Fatalf("due drains = %d, %v; want one due now", due, err)
	}
	drain := &incremental.Worker{Pool: worker, GitHub: gh, Now: func() time.Time { return at.Add(time.Minute) }}
	err = drain.Work(ctx, &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}})
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	// The first attempt's two 410s keep the issue and retry it in an hour.
	if got := published(); !slices.Equal(got, []string{"comment:21", "comment:22", "issue:5", "issue:6", "issue:7"}) {
		t.Fatalf("after the first drain, published = %v; want every source kept while the 410 waits for its second attempt", got)
	}
	if issue5Reads.Load() != 2 || issue7Reads.Load() != 1 || comment22Reads.Load() != 1 || issue6Reads.Load() != 0 {
		t.Fatalf("first drain reads: issue 5 = %d, issue 7 = %d, comment 22 = %d, issue 6 = %d",
			issue5Reads.Load(), issue7Reads.Load(), comment22Reads.Load(), issue6Reads.Load())
	}
	var pending string
	if err := pool.QueryRow(ctx, `SELECT last_error_code FROM contribution_dirty_sources WHERE installation_id = $1 AND source_scope = 'issue:5'`,
		instID).Scan(&pending); err != nil || pending != "gone_pending" {
		t.Fatalf("issue 5 source: code = %q, %v; want gone_pending", pending, err)
	}
	// The hold is measured on the database clock, so move this installation's recorded attempts back past the hour.
	if _, err := pool.Exec(ctx, `UPDATE contribution_dirty_sources SET last_attempt_at = last_attempt_at - interval '61 minutes',
		retry_at = retry_at - interval '61 minutes' WHERE installation_id = $1`, instID); err != nil {
		t.Fatal(err)
	}
	later := &incremental.Worker{Pool: worker, GitHub: gh, Now: func() time.Time { return at.Add(time.Minute + 61*time.Minute) }}
	if err := later.Work(ctx, &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}}); err != nil {
		t.Fatalf("second drain: %v", err)
	}
	if got := published(); !slices.Equal(got, []string{"comment:21", "comment:22", "issue:6", "issue:7"}) {
		t.Fatalf("after the second drain, published = %v; want the deleted issue retired and every other source kept", got)
	}
	// The issue is retired only after a second attempt more than an hour later also reads 410 twice.
	if issue5Reads.Load() != 4 || issue7Reads.Load() != 2 || comment22Reads.Load() != 1 || issue6Reads.Load() != 0 {
		t.Fatalf("reads: issue 5 = %d, issue 7 = %d, comment 22 = %d, issue 6 = %d",
			issue5Reads.Load(), issue7Reads.Load(), comment22Reads.Load(), issue6Reads.Load())
	}
	var code string
	if err := pool.QueryRow(ctx, `SELECT last_error_code FROM contribution_dirty_sources WHERE installation_id = $1 AND source_scope = 'issue:7'
		AND quarantined_at IS NULL AND retry_at IS NOT NULL`, instID).Scan(&code); err != nil || code != "github_not_found" {
		t.Fatalf("issue 7 source: code = %q, %v; want it backed off", code, err)
	}
}
