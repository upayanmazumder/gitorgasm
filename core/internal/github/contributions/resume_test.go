package contributions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func TestCollectResumesEachNestedPage(t *testing.T) {
	for _, step := range []string{"reviews", "timeline", "commit_associations"} {
		t.Run(step, func(t *testing.T) {
			var mu sync.Mutex
			visits := map[string]int{}
			fail := true
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				path, page := r.URL.Path, r.URL.Query().Get("page")
				key := path + "?" + page
				mu.Lock()
				visits[key]++
				shouldFail := fail
				mu.Unlock()
				nested := ""
				switch path {
				case "/repos/org/repo/pulls/4/reviews":
					nested = "reviews"
				case "/repos/org/repo/issues/4/timeline":
					nested = "timeline"
				case "/repos/org/repo/commits/a/pulls":
					nested = "commit_associations"
				}
				if nested != "" && page == "" {
					w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?page=2>; rel="next"`, r.Host, path))
				}
				if nested == step && page == "2" && shouldFail {
					w.Header().Set("X-RateLimit-Remaining", "0")
					w.Header().Set("Retry-After", "60")
					w.WriteHeader(http.StatusForbidden)
					_, _ = fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
					return
				}
				body := "[]"
				switch path {
				case "/repos/org/repo/commits":
					if step == "commit_associations" {
						body = "[" + commitA + "]"
					}
				case "/graphql":
					body = graphQLCommitFacts(t, r, map[string]string{"a": commitFactsJSON("a", 0, 2, true)})
				case "/repos/org/repo/commits/a/pulls":
					if page == "2" {
						body = "[" + mergedPull + "]"
					}
				case "/repos/org/repo/pulls":
					if step == "commit_associations" {
						body = "[" + mergedPull + "]"
					} else {
						body = "[" + closedPull + "]"
					}
				case "/repos/org/repo/pulls/3":
					body = mergedPull
				case "/repos/org/repo/pulls/4":
					body = closedPull
				case "/repos/org/repo/pulls/4/reviews":
					if page == "2" {
						body = `[{"id":12,"user":{"id":1,"login":"alice"},"state":"APPROVED","submitted_at":"2026-10-26T13:00:00Z"}]`
					} else {
						body = `[{"id":11,"user":{"id":1,"login":"alice"},"state":"PENDING"}]`
					}
				case "/repos/org/repo/issues/4/timeline":
					if page == "2" {
						body = `[{"event":"cross-referenced","created_at":"2009-01-01T00:00:00Z","source":{"type":"issue","issue":{"pull_request":{}}}}]`
					} else {
						body = `[{"event":"cross-referenced","created_at":"2009-01-01T00:00:00Z","source":{"type":"issue","issue":{}}}]`
					}
				case "/repos/org/repo/pulls/3/reviews", "/repos/org/repo/issues/3/timeline", "/repos/org/repo/issues", "/repos/org/repo/issues/comments", "/repos/org/repo/pulls/comments":
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = fmt.Fprint(w, body)
			})
			var cursor models.ContributionCursor
			events := map[string]models.Contribution{}
			stage := func(page models.ContributionPage) error {
				cursor = page.Next
				for _, event := range page.Events {
					events[event.EventID] = event
				}
				return nil
			}
			var before map[string]float64
			if step == "commit_associations" {
				before = commitMetricSnapshot(t)
			}
			err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), cursor, Options{}, stage)
			var apiErr *github.APIError
			if !errors.As(err, &apiErr) || apiErr.Kind != github.KindRateLimited {
				t.Fatalf("failure=%v", err)
			}
			if cursor.NestedStep != step || !strings.Contains(cursor.NestedURL, "page=2") || cursor.ItemID == "" || len(cursor.NestedState) == 0 {
				t.Fatalf("lost nested checkpoint: %+v", cursor)
			}
			var retryOptions Options
			if step == "commit_associations" {
				if _, ok := events["99:commit:a"]; ok {
					t.Fatal("partially checked association emitted a commit")
				}
				before = requireCommitMetricDelta(t, before, map[string]float64{
					"repos/list-commits": 1, "graphql/commit-facts": 1, "repos/list-pull-requests-associated-with-commit": 2, "miss": 1,
				})
				retryOptions.CommitDetails = func(context.Context, []string) (map[string]models.ContributionCommitDetail, error) {
					t.Error("looked up immutable statistics already present in the checkpoint")
					return map[string]models.ContributionCommitDetail{"a": {SHA: "a", Additions: 0, Deletions: 2}}, nil
				}
			} else if _, ok := events["99:pr_close_no_merge:9"]; ok {
				t.Fatal("partial timeline emitted PR flags")
			}
			mu.Lock()
			fail = false
			mu.Unlock()
			if err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), cursor, retryOptions, stage); err != nil {
				t.Fatal(err)
			}
			if cursor.Phase != models.PhaseDone {
				t.Fatalf("unfinished cursor=%+v", cursor)
			}
			mu.Lock()
			defer mu.Unlock()
			if step == "commit_associations" {
				if visits["/graphql?"] != 2 || visits["/repos/org/repo/commits/a/pulls?"] != 2 ||
					visits["/repos/org/repo/commits/a/pulls?2"] != 3 || !events["99:commit:a"].Metadata.IsInMergedPR {
					t.Fatalf("association restarted or lost facts: visits=%v events=%v", visits, events)
				}
				requireCommitMetricDelta(t, before, map[string]float64{
					// The resumed association list skips GraphQL. Only the refresh pass reads commit facts.
					"repos/list-commits": 1, "graphql/commit-facts": 1, "repos/list-pull-requests-associated-with-commit": 3, "window": 1, "refresh": 1, "memory_hit": 1, "rest": 2,
				})
			} else {
				if visits["/repos/org/repo/pulls/4?"] != 1 || visits["/repos/org/repo/pulls/4/reviews?"] != 1 || visits["/repos/org/repo/issues/4/timeline?"] != 1 {
					t.Fatalf("completed nested work restarted: %v", visits)
				}
				metadata := events["99:pr_close_no_merge:9"].Metadata
				if !metadata.HasLinkedIssue || !metadata.HasLinkedPR {
					t.Fatalf("durable timeline flags lost: %+v", metadata)
				}
			}
		})
	}
}

func TestCollectTreatsOnlyList409AsEmptyRepository(t *testing.T) {
	for _, endpoint := range []string{"list", "graphql", "association"} {
		t.Run(endpoint, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				path := r.URL.Path
				if (endpoint == "list" && path == "/repos/org/repo/commits") || (endpoint == "graphql" && path == "/graphql") || (endpoint == "association" && path == "/repos/org/repo/commits/a/pulls") {
					w.WriteHeader(http.StatusConflict)
					_, _ = fmt.Fprint(w, `{"message":"Git Repository is empty."}`)
					return
				}
				switch path {
				case "/repos/org/repo/commits":
					_, _ = fmt.Fprint(w, "["+commitA+"]")
				case "/graphql":
					_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, map[string]string{"a": commitFactsJSON("a", 1, 0, true)}))
				default:
					_, _ = fmt.Fprint(w, `[]`)
				}
			})
			_, cursors, err := collect(t, c, models.ContributionCursor{})
			if endpoint == "list" {
				if err != nil || cursors[len(cursors)-1].Phase != models.PhaseDone {
					t.Fatalf("empty list err=%v cursors=%v", err, cursors)
				}
			} else if err == nil {
				t.Fatal("nested 409 swallowed as empty repository")
			}
		})
	}
}

func TestCollectKeepsCommitsWhenA409IsNotAnEmptyRepository(t *testing.T) {
	for _, tc := range []struct{ name, message string }{
		{"unavailable", `{"message":"Repository is unavailable."}`},
		{"second page", `{"message":"Git Repository is empty."}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/repos/org/repo/commits" && tc.name == "second page" && r.URL.Query().Get("page") == "":
					w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?page=2>; rel="next"`, r.Host, r.URL.Path))
					_, _ = fmt.Fprint(w, "["+commitA+"]")
				case r.URL.Path == "/repos/org/repo/commits":
					w.WriteHeader(http.StatusConflict)
					_, _ = fmt.Fprint(w, tc.message)
				case r.URL.Path == "/graphql":
					_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, map[string]string{"a": commitFactsJSON("a", 1, 0, true)}))
				default:
					_, _ = fmt.Fprint(w, `[]`)
				}
			})
			_, cursors, err := collect(t, c, models.ContributionCursor{})
			if !hasStatus(err, http.StatusConflict, "repos/list-commits") {
				t.Fatalf("409 ended the commit phase as empty: err=%v cursors=%v", err, cursors)
			}
		})
	}
}
