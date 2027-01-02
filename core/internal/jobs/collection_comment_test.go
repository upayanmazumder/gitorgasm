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
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A comment that now belongs to another repository's issue, shown by that repository's ID, is retired only after
// repos/get shows this repository's ID. A comment that answers 404, or whose parent repository cannot be shown,
// keeps its event and backs off, since neither proves a deletion. A comment whose issue moved to a repository that
// GitHub does not show keeps counting, as such an issue does.
func TestCommentSourceRetiresOnlyAVerifiedMovedComment(t *testing.T) {
	var repoID atomic.Int64
	var repoGets atomic.Int32
	f := &fakeGitHub{contributions: true}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f.key = key
	base := f.handler(t)
	old := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	comment := func(id int64, parent string) string {
		return fmt.Sprintf(`{"id":%d,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q,"issue_url":%q}`, id, old, old, parent)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/api/issues/comments/22":
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
		case "/repos/acme/api/issues/comments/23":
			// GitHub followed the old address to the issue's new repository.
			_, _ = fmt.Fprint(w, comment(23, "https://api.github.com/repos/acme/elsewhere/issues/9"))
		case "/repos/acme/api/issues/comments/24":
			_, _ = fmt.Fprint(w, comment(24, ""))
		case "/repos/acme/api/issues/comments/25":
			_, _ = fmt.Fprint(w, comment(25, "https://api.github.com/repos/acme/hidden/issues/3"))
		case "/repos/acme/api/issues/30":
			http.Redirect(w, r, "/repos/acme/elsewhere/issues/9", http.StatusMovedPermanently)
		case "/repos/acme/elsewhere/issues/9":
			_, _ = fmt.Fprintf(w, `{"id":930,"number":9,"user":{"id":7,"login":"alice","type":"User"},"repository_url":"https://api.github.com/repos/acme/elsewhere","created_at":%q,"updated_at":%q,"state":"open"}`, old, old)
		case "/repos/acme/api/issues/31":
			// A Location that names no repository and issue shows nothing about where the issue went.
			http.Redirect(w, r, "/repos/acme/elsewhere/x/issues/10", http.StatusMovedPermanently)
		case "/repos/acme/elsewhere/x/issues/10":
			_, _ = fmt.Fprintf(w, `{"id":931,"number":10,"user":{"id":7,"login":"alice","type":"User"},"repository_url":"https://api.github.com/repos/acme/elsewhere/x","created_at":%q,"updated_at":%q,"state":"open"}`, old, old)
		case "/repos/acme/hidden":
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
		case "/repos/acme/elsewhere":
			_, _ = fmt.Fprint(w, `{"id":900,"name":"elsewhere","full_name":"acme/elsewhere"}`)
		case "/repos/acme/api":
			repoGets.Add(1)
			_, _ = fmt.Fprintf(w, `{"id":%d,"name":"api","full_name":"acme/api"}`, repoID.Load())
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
	if _, err := pool.Exec(ctx, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope) VALUES
		($1, $2, '100:comment:22', 7, 'alice', 'comment', $3, false, 'comment:22'),
		($1, $2, '100:comment:23', 7, 'alice', 'comment', $3, false, 'comment:23'),
		($1, $2, '100:comment:24', 7, 'alice', 'comment', $3, false, 'comment:24'),
		($1, $2, '100:comment:25', 7, 'alice', 'comment', $3, false, 'comment:25'),
		($1, $2, '100:issue_open:930', 7, 'alice', 'issue_open', $3, false, 'issue:30'),
		($1, $2, '100:issue_open:931', 7, 'alice', 'issue_open', $3, false, 'issue:31')`, instID, apiRepoID, old); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"comment:22", "comment:23", "comment:24", "comment:25", "issue:30", "issue:31"} {
		if err := contributions.MarkDirtySource(ctx, pool, instID, apiRepoID, scope, time.Now().Add(-time.Minute), false, false); err != nil {
			t.Fatal(err)
		}
	}
	published := func() []string {
		rows, err := pool.Query(ctx, `SELECT source_scope FROM contribution_events WHERE installation_id = $1 ORDER BY 1`, instID)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	drain := func() {
		t.Helper()
		w := &incremental.Worker{Pool: worker, GitHub: gh, Now: time.Now}
		if err := w.Work(ctx, &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}}); err != nil {
			t.Fatalf("drain: %v", err)
		}
	}
	// The repository answers under another ID, so nothing can be retired yet.
	repoID.Store(apiRepoID + 1)
	drain()
	// Moved comment 23 and issue 30 each check the repository, and so does the hidden parent of comment 25.
	if got := published(); !slices.Equal(got, []string{"comment:22", "comment:23", "comment:24", "comment:25", "issue:30", "issue:31"}) || repoGets.Load() != 3 {
		t.Fatalf("unconfirmed repository: published = %v, repository reads = %d", got, repoGets.Load())
	}
	repoID.Store(apiRepoID)
	if _, err := pool.Exec(ctx, `UPDATE contribution_dirty_sources SET retry_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	drain()
	if got := published(); !slices.Equal(got, []string{"comment:22", "comment:24", "comment:25", "issue:31"}) {
		t.Fatalf("published = %v; want the missing, the unverified and the hidden sources kept", got)
	}
	for scope, want := range map[string]string{"comment:22": "github_not_found", "comment:24": "comment_parent_unverified",
		"comment:25": "moved_outside_installation", "issue:31": "unverified_redirect"} {
		var code string
		if err := pool.QueryRow(ctx, `SELECT last_error_code FROM contribution_dirty_sources WHERE source_scope = $1 AND quarantined_at IS NULL AND retry_at > now()`, scope).Scan(&code); err != nil || code != want {
			t.Fatalf("%s source: code = %q, %v; want a source backed off with %s", scope, code, err, want)
		}
	}
}
