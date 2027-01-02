package ingest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
)

// forkFixture is repository 30, org/repo, a fork of up/repo whose parent the installation can read.
func forkFixture(t *testing.T) repositoryFixture {
	t.Helper()
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo", Fork: true, DefaultBranch: "dev"})
	f.exec(t, `UPDATE repositories SET parent_full_name = 'up/repo', parent_default_branch = 'main',
		github_created_at = now() - interval '90 days' WHERE github_id = 30`)
	return f
}

// A refused comparison costs a full-history pass only the fork's commits: they stay published, the commits
// source is queued and woken, and the pass collects and publishes the repository's pull requests and issues.
func TestFullPassForkCompareRefusalKeepsCommitsAndCollectsTheRest(t *testing.T) {
	for _, answer := range []string{"403", "404", "422", "{}"} {
		t.Run(answer, func(t *testing.T) {
			f := forkFixture(t)
			if !f.run.FullHistory {
				t.Fatal("the fixture's first run must replace full history")
			}
			f.seedEvent(t, "30:commit:kept", "commit", "commits")
			f.seedEvent(t, "30:commit:older", "commit", "commits")
			f.exec(t, `UPDATE contribution_events SET occurred_at = now() - interval '60 days' WHERE event_id = '30:commit:older'`)
			f.seedEvent(t, "30:pr_open:6006", "pr_open", "pull:6")
			at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
			var pullsRead bool
			f.collectAndPublish(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/compare/up:main...org:dev":
					if r.URL.Query().Get("page") != "1" {
						t.Errorf("compare page %s read after the refusal", r.URL.Query().Get("page"))
					}
					if status, err := strconv.Atoi(answer); err == nil {
						http.Error(w, `{"message":"Not Found"}`, status)
						return
					}
					_, _ = io.WriteString(w, answer)
				case "/repos/org/repo/pulls":
					pullsRead = true
					_, _ = io.WriteString(w, `[]`)
				case "/repos/org/repo/issues":
					_, _ = fmt.Fprintf(w, `[{"id":7007,"number":7,"updated_at":%q}]`, at)
				case "/repos/org/repo/issues/7":
					_, _ = fmt.Fprintf(w, `{"id":7007,"number":7,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q,"state":"open"}`, at, at)
				default:
					_, _ = io.WriteString(w, `[]`)
				}
			})
			if got := f.eventsOf(t, "commits"); got != 2 {
				t.Fatalf("commit events = %d, want both kept", got)
			}
			if got := f.eventsOf(t, "issue:7"); got != 1 || !pullsRead {
				t.Fatalf("issue:7 events = %d, pulls read = %t; the rest of the repository must be collected", got, pullsRead)
			}
			if got := f.eventsOf(t, "pull:6"); got != 0 {
				t.Fatalf("pull:6 events = %d; the rest of the repository must still be replaced", got)
			}
			var phase string
			var failing bool
			var dirty, wakes int
			if err := f.owner.QueryRow(t.Context(), `SELECT rr.phase, rr.failure_started_at IS NOT NULL,
				(SELECT count(*) FROM contribution_dirty_sources WHERE installation_id = 11 AND repository_id = 30 AND source_scope = 'commits'),
				(SELECT count(*) FROM river_job WHERE kind = $2 AND state IN ('available', 'scheduled') AND (args->>'installation_id')::bigint = 11)
				FROM contribution_run_repositories rr WHERE rr.run_id = $1 AND rr.repository_id = 30`,
				f.run.ID, queue.IngestIncremental{}.Kind()).Scan(&phase, &failing, &dirty, &wakes); err != nil {
				t.Fatal(err)
			}
			if phase != models.PhaseDone || failing || dirty != 1 || wakes != 1 {
				t.Fatalf("phase = %q, failing = %t, dirty commits = %d, wakes = %d", phase, failing, dirty, wakes)
			}
		})
	}
}

func TestForkCompareCompletedEmptyReplacesCommits(t *testing.T) {
	f := forkFixture(t)
	f.seedEvent(t, "30:commit:gone", "commit", "commits")
	f.collectAndPublish(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo/compare/up:main...org:dev" {
			_, _ = io.WriteString(w, `{"commits":[]}`)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	})
	if got := f.eventsOf(t, "commits"); got != 0 {
		t.Fatalf("a completed empty comparison kept %d commits", got)
	}
}

// A run that an earlier release checkpointed in the middle of a comparison, for a fork whose parent the
// installation cannot read, starts its commit listing again: the compared commits it staged are dropped and
// only the fork's own listing is published.
func TestEarlierReleaseCheckpointDoesNotMixListings(t *testing.T) {
	f := forkFixture(t)
	f.dispatch(t, 500)
	f.exec(t, `INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase, next_url, nested_state)
		VALUES ($1, 30, now() - interval '90 days', now() - interval '90 days', 'commits',
		'/repos/org/repo/compare/up:main...org:dev?per_page=100&page=2', '{}')
		ON CONFLICT (run_id, repository_id) DO UPDATE SET phase = EXCLUDED.phase, next_url = EXCLUDED.next_url, nested_state = EXCLUDED.nested_state`, f.run.ID)
	f.exec(t, `INSERT INTO staged_contributions (run_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
		VALUES ($1, 30, '30:commit:compared', 7, 'alice', 'commit', now() - interval '2 hours', false, '{}', 'commits')`, f.run.ID)
	// The sync of this release found the parent unreadable after the earlier release's checkpoint.
	f.exec(t, `UPDATE repositories SET parent_default_branch = '' WHERE github_id = 30`)
	at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	var listed []string
	gh := repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/compare/"):
			t.Errorf("a fork with an unreadable parent was compared: %s", r.URL)
		case r.URL.Path == "/repos/org/repo/commits":
			listed = append(listed, r.URL.Query().Get("sha"))
			_, _ = fmt.Fprintf(w, `[{"sha":"own","author":{"id":7,"login":"alice"},"commit":{"committer":{"date":%q}}}]`, at)
		case r.URL.Path == "/graphql":
			_, _ = fmt.Fprintf(w, `{"data":{"repository":{"c0":{"oid":"own","additions":1,"deletions":0,"associatedPullRequests":{"pageInfo":{"hasNextPage":false},
				"nodes":[{"number":1,"mergedAt":%q,"baseRepository":{"databaseId":30},"baseRefName":"dev","isCrossRepository":false,"headRepositoryOwner":{"login":"org"}}]}}}}}`, at)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	})
	worker := &RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}
	if err := worker.Work(t.Context(), f.job(t, 30)); err != nil {
		t.Fatal(err)
	}
	var events []string
	if err := f.owner.QueryRow(t.Context(), `SELECT COALESCE(array_agg(event_id ORDER BY event_id), '{}') FROM contribution_events
		WHERE repository_id = 30 AND kind = 'commit'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if strings.Join(events, ",") != "30:commit:own" || strings.Join(listed, ",") != "dev" {
		t.Fatalf("published commits = %v, listings = %v; want only the fork's own listing", events, listed)
	}
}

// A fork whose parent the installation cannot read counts only the commits of its own merged pull requests: a direct
// push, a pull request of the parent's owner and a commit from before the fork existed do not count.
func TestUnreadableParentCountsOwnMergedPullRequests(t *testing.T) {
	f := forkFixture(t)
	f.exec(t, `UPDATE repositories SET parent_default_branch = '' WHERE github_id = 30`)
	recent := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	old := time.Now().UTC().Add(-100 * 24 * time.Hour).Format(time.RFC3339)
	commits := map[string]string{"own": recent, "outside": recent, "direct": recent, "parent": recent, "before-fork": old}
	pull := func(number int, cross bool, owner string) string {
		return fmt.Sprintf(`{"number":%d,"mergedAt":%q,"baseRepository":{"databaseId":30},"baseRefName":"dev","isCrossRepository":%t,"headRepositoryOwner":{"login":%q}}`,
			number, recent, cross, owner)
	}
	pulls := map[string]string{"own": pull(1, false, "org"), "outside": pull(2, true, "carol"), "parent": pull(3, true, "up"), "before-fork": pull(4, false, "org")}
	f.collectAndPublish(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			var list []string
			for sha, at := range commits {
				list = append(list, fmt.Sprintf(`{"sha":%q,"author":{"id":7,"login":"alice"},"commit":{"committer":{"date":%q}}}`, sha, at))
			}
			_, _ = io.WriteString(w, "["+strings.Join(list, ",")+"]")
		case "/graphql":
			var query struct {
				Variables map[string]any `json:"variables"`
			}
			_ = json.NewDecoder(r.Body).Decode(&query)
			var aliases []string
			for i := 0; ; i++ {
				sha, ok := query.Variables["c"+strconv.Itoa(i)].(string)
				if !ok {
					break
				}
				aliases = append(aliases, fmt.Sprintf(`"c%d":{"oid":%q,"additions":1,"deletions":0,"associatedPullRequests":{"pageInfo":{"hasNextPage":false},"nodes":[%s]}}`,
					i, sha, pulls[sha]))
			}
			_, _ = io.WriteString(w, `{"data":{"repository":{`+strings.Join(aliases, ",")+`}}}`)
		case "/repos/org/repo/compare/up:...org:dev":
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	})
	var events []string
	if err := f.owner.QueryRow(t.Context(), `SELECT COALESCE(array_agg(event_id ORDER BY event_id), '{}') FROM contribution_events
		WHERE repository_id = 30 AND kind = 'commit'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if strings.Join(events, ",") != "30:commit:outside,30:commit:own" {
		t.Fatalf("counted commits = %v, want only the fork's own merged pull requests", events)
	}
}
