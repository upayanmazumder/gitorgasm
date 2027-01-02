package ingest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func TestForkCompareFailureDefersAndKeepsPublishedCommits(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusUnprocessableEntity} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo", Fork: true, DefaultBranch: "dev"})
			f.exec(t, `UPDATE repositories SET parent_full_name = 'up/repo', parent_default_branch = 'main',
				github_created_at = now() - interval '90 days' WHERE github_id = 30`)
			f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
				VALUES (11, 30, '30:commit:kept', 7, 'alice', 'commit', now() - interval '2 hours', false, '{}', 'commits')`)
			f.dispatch(t, 500)
			gh := repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/compare/up:main...org:dev":
					if r.URL.Query().Get("page") != "1" {
						http.Error(w, `{"message":"Not Found"}`, status)
						return
					}
					var commits []map[string]any
					for i := range 100 {
						commits = append(commits, map[string]any{"sha": fmt.Sprintf("c%03d", i), "author": map[string]any{"id": 7, "login": "alice"},
							"commit": map[string]any{"committer": map[string]any{"date": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)}}})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"commits": commits})
				case "/graphql":
					var query struct {
						Variables map[string]any `json:"variables"`
					}
					_ = json.NewDecoder(r.Body).Decode(&query)
					repository := map[string]any{}
					for i := 0; ; i++ {
						sha, ok := query.Variables["c"+strconv.Itoa(i)].(string)
						if !ok {
							break
						}
						repository["c"+strconv.Itoa(i)] = map[string]any{"oid": sha, "additions": 0, "deletions": 0,
							"associatedPullRequests": map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{}}}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": repository}})
				default:
					_, _ = io.WriteString(w, `[]`)
				}
			})
			worker := &RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}
			if err := worker.Work(t.Context(), f.job(t, 30)); err != nil {
				t.Fatal(err)
			}
			var kept, deferred bool
			var phase string
			var staged int
			err := f.owner.QueryRow(t.Context(), `SELECT
				EXISTS (SELECT FROM contribution_events WHERE repository_id = 30 AND event_id = '30:commit:kept'),
				rr.phase, rr.published_at IS NULL AND rr.failure_started_at IS NOT NULL AND rr.dispatch_not_before > now(),
				(SELECT count(*) FROM staged_contributions s WHERE s.run_id = rr.run_id AND s.repository_id = 30)
				FROM contribution_run_repositories rr WHERE rr.run_id = $1 AND rr.repository_id = 30`, f.run.ID).Scan(&kept, &phase, &deferred, &staged)
			if err != nil {
				t.Fatal(err)
			}
			if !kept || phase != models.PhaseCommits || !deferred || staged != 100 {
				t.Fatalf("compare %d: kept = %t, phase = %q, deferred = %t, staged = %d", status, kept, phase, deferred, staged)
			}
		})
	}
}

func TestForkCompareCompletedEmptyReplacesCommits(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo", Fork: true, DefaultBranch: "dev"})
	f.exec(t, `UPDATE repositories SET parent_full_name = 'up/repo', parent_default_branch = 'main',
		github_created_at = now() - interval '90 days' WHERE github_id = 30`)
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
		VALUES (11, 30, '30:commit:gone', 7, 'alice', 'commit', now() - interval '2 hours', false, '{}', 'commits')`)
	f.dispatch(t, 500)
	gh := repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo/compare/up:main...org:dev" {
			_, _ = io.WriteString(w, `{"commits":[]}`)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	})
	worker := &RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}
	if err := worker.Work(t.Context(), f.job(t, 30)); err != nil {
		t.Fatal(err)
	}
	var kept, published bool
	if err := f.owner.QueryRow(t.Context(), `SELECT
		EXISTS (SELECT FROM contribution_events WHERE repository_id = 30 AND event_id = '30:commit:gone'),
		(SELECT published_at IS NOT NULL FROM contribution_run_repositories WHERE run_id = $1 AND repository_id = 30)`,
		f.run.ID).Scan(&kept, &published); err != nil {
		t.Fatal(err)
	}
	if kept || !published {
		t.Fatalf("a completed empty comparison: kept = %t, published = %t", kept, published)
	}
}
