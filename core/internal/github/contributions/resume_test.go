package contributions

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func TestCollectResumesEachNestedPage(t *testing.T) {
	for _, step := range []string{"reviews", "timeline", "commit_associations"} {
		t.Run(step, func(t *testing.T) {
			visits := map[string]int{}
			fail := true
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				path, page := r.URL.Path, r.URL.Query().Get("page")
				key := path + "?" + page
				visits[key]++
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
				if nested == step && page == "2" && fail {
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
				case "/repos/org/repo/commits/a":
					body = `{"sha":"a","stats":{"additions":0,"deletions":2}}`
				case "/repos/org/repo/commits/a/pulls":
					if page == "2" {
						body = "[" + mergedPull + "]"
					}
				case "/repos/org/repo/pulls":
					if step != "commit_associations" {
						body = "[" + closedPull + "]"
					}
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
				case "/repos/org/repo/issues", "/repos/org/repo/issues/comments", "/repos/org/repo/pulls/comments":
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
			err := Collect(t.Context(), c, 42, 99, "org", "repo", testWindow(t), cursor, Options{}, stage)
			var apiErr *github.APIError
			if !errors.As(err, &apiErr) || apiErr.Kind != github.KindRateLimited {
				t.Fatalf("failure=%v", err)
			}
			if cursor.NestedStep != step || !strings.Contains(cursor.NestedURL, "page=2") || cursor.ItemID == "" || len(cursor.NestedState) == 0 {
				t.Fatalf("lost nested checkpoint: %+v", cursor)
			}
			if step == "commit_associations" {
				if _, ok := events["99:commit:a"]; ok {
					t.Fatal("partially checked association emitted a commit")
				}
			} else if _, ok := events["99:pr_close_no_merge:9"]; ok {
				t.Fatal("partial timeline emitted PR flags")
			}
			fail = false
			if err := Collect(t.Context(), c, 42, 99, "org", "repo", testWindow(t), cursor, Options{}, stage); err != nil {
				t.Fatal(err)
			}
			if cursor.Phase != models.PhaseDone {
				t.Fatalf("unfinished cursor=%+v", cursor)
			}
			if step == "commit_associations" {
				if visits["/repos/org/repo/commits/a?"] != 1 || visits["/repos/org/repo/commits/a/pulls?"] != 1 || !events["99:commit:a"].Metadata.IsInMergedPR {
					t.Fatalf("association restarted or lost facts: visits=%v events=%v", visits, events)
				}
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
	for _, endpoint := range []string{"list", "detail", "association"} {
		t.Run(endpoint, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				path := r.URL.Path
				if (endpoint == "list" && path == "/repos/org/repo/commits") || (endpoint == "detail" && path == "/repos/org/repo/commits/a") || (endpoint == "association" && path == "/repos/org/repo/commits/a/pulls") {
					w.WriteHeader(http.StatusConflict)
					_, _ = fmt.Fprint(w, `{"message":"Git Repository is empty."}`)
					return
				}
				switch path {
				case "/repos/org/repo/commits":
					_, _ = fmt.Fprint(w, "["+commitA+"]")
				case "/repos/org/repo/commits/a":
					_, _ = fmt.Fprint(w, `{"sha":"a","stats":{"additions":1,"deletions":0}}`)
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
