package ingest

import (
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// A page that cannot be followed, whether its Link header is unreadable, its next link leaves the API host or
// repeats an earlier page, or its body is a null list, retries the repository in the same run with its own
// recorded code, never blocks the coordinator, and skips the repository once it has repeated for the window.
func TestRepositoryJobRetriesAPageThatCannotBeFollowedThenSkips(t *testing.T) {
	for _, tc := range []struct {
		name  string
		serve func(w http.ResponseWriter, r *http.Request)
	}{
		{"unreadable link header", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Link", `<http://example.invalid/next; rel="next"`)
			_, _ = io.WriteString(w, `[]`)
		}},
		{"next link outside the API host", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Link", `<http://example.invalid/repos/org/repo/commits?page=2>; rel="next"`)
			_, _ = io.WriteString(w, `[]`)
		}},
		{"next link that repeats a page", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/repos/org/repo/commits?page=2>; rel="next"`, r.Host))
			_, _ = io.WriteString(w, `[]`)
		}},
		{"null page", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `null`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
			const coordinatorID = 500
			gh := repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/repos/org/repo/commits" {
					tc.serve(w, r)
					return
				}
				_, _ = io.WriteString(w, `[]`)
			})
			if err := f.runOnce(t, gh, coordinatorID); err != nil {
				t.Fatal(err)
			}
			var code string
			if err := f.owner.QueryRow(t.Context(), `SELECT last_error FROM scoring_state WHERE installation_id = 11`).Scan(&code); err != nil || code != "invalid_pagination" {
				t.Fatalf("recorded code = %q, err = %v; want invalid_pagination", code, err)
			}
			if phase, blocked, deferred := f.repositoryState(t); phase == "skipped" || blocked || !deferred {
				t.Fatalf("first failure: phase = %q, blocked = %t, deferred = %t; want a retry in this run", phase, blocked, deferred)
			}
			if wait, incomplete := f.dispatch(t, coordinatorID); wait <= 0 || !incomplete {
				t.Fatalf("coordinator after the first failure: wait = %s, incomplete = %v; want it to wait for the retry", wait, incomplete)
			}
			// The failure repeats without progress for the window: the repository ends in this run.
			f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now(), failure_started_at = now() - interval '61 minutes'
				WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
			if err := f.runOnce(t, gh, coordinatorID); err != nil {
				t.Fatal(err)
			}
			if phase, _, _ := f.repositoryState(t); phase != "skipped" {
				t.Fatalf("repeated failure: phase = %q; want skipped", phase)
			}
			if wait, incomplete := f.dispatch(t, coordinatorID); wait != 0 || incomplete {
				t.Fatalf("a skipped repository held the run: wait = %s, incomplete = %v", wait, incomplete)
			}
		})
	}
}
