package contributions

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func TestCollectSourceReopenDismissalAndEditedComments(t *testing.T) {
	open, dismissed := false, false
	updated := "2026-10-26T12:00:00Z"
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		body := "[]"
		switch r.URL.Path {
		case "/repos/org/repo/pulls/4":
			body = closedPull
			if open {
				body = `{"id":9,"number":4,"user":{"id":2,"login":"bob"},"created_at":"2009-01-01T00:00:00Z","updated_at":"2026-10-26T20:00:00Z","state":"open"}`
			}
			body = strings.TrimSuffix(body, "}") + `,"base":{"repo":{"id":99}}}`
		case "/repos/org/repo/pulls/4/reviews":
			state := "APPROVED"
			if dismissed {
				state = "DISMISSED"
			}
			body = fmt.Sprintf(`[{"id":12,"user":{"id":1,"login":"alice"},"state":%q,"submitted_at":"2009-02-01T00:00:00Z"}]`, state)
		case "/repos/org/repo/issues/4/timeline":
		case "/repos/org/repo/issues/comments/51", "/repos/org/repo/pulls/comments/51":
			body = fmt.Sprintf(`{"id":51,"user":{"id":2,"login":"bob"},"created_at":"2009-01-01T00:00:00Z","updated_at":%q,"body":"edited content",`+
				`"issue_url":"https://api.github.com/repos/org/repo/issues/4","pull_request_url":"https://api.github.com/repos/org/repo/pulls/4"}`, updated)
		default:
			t.Errorf("scope fetched unrelated endpoint: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, body)
	})
	collectScope := func(scope string) map[string]models.Contribution {
		t.Helper()
		events := map[string]models.Contribution{}
		completed := false
		err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, scope, Options{}, func(page models.ContributionPage) error {
			for _, event := range page.Events {
				events[event.EventID] = event
			}
			for _, source := range page.CompletedScopes {
				completed = completed || source == scope
			}
			return nil
		})
		if err != nil || !completed {
			t.Fatalf("scope=%s completed=%v err=%v", scope, completed, err)
		}
		return events
	}
	first := collectScope("pull:4")
	if _, ok := first["99:pr_close_no_merge:9"]; !ok {
		t.Fatalf("missing initial closure: %v", first)
	}
	if _, ok := first["99:review:12"]; !ok {
		t.Fatal("delayed source did not include historical review")
	}
	open, dismissed = true, true
	second := collectScope("pull:4")
	if len(second) != 1 || second["99:pr_open:9"].Kind != "pr_open" {
		t.Fatalf("reopen/dismissal retained obsolete contributions: %v", second)
	}
	for _, scope := range []string{"comment:51", "review_comment:51"} {
		first := collectScope(scope)
		updated = "2026-10-26T23:00:00Z"
		second := collectScope(scope)
		if len(first) != 1 || len(second) != 1 {
			t.Fatalf("comment counts first=%v second=%v", first, second)
		}
		for id, event := range first {
			if second[id].EventID != id || !second[id].OccurredAt.Equal(event.OccurredAt) {
				t.Fatalf("edit created new event first=%v second=%v", first, second)
			}
		}
	}
}

func TestCollectSeparatesImmutableStatsFromMutableAssociations(t *testing.T) {
	var merged atomic.Bool
	var graphQLRequests, associationRequests atomic.Int64
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+commitA+"]")
		case "/repos/org/repo":
			_, _ = fmt.Fprint(w, `{"id":99}`)
		case "/graphql":
			graphQLRequests.Add(1)
			// The list continues on a REST page, so the mutable association list is read again on every pass.
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, map[string]string{"a": commitFactsJSON("a", 4, 0, true)}))
		case "/repos/org/repo/commits/a/pulls":
			associationRequests.Add(1)
			if r.URL.Query().Get("page") == "" {
				w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?page=2>; rel="next"`, r.Host, r.URL.Path))
			} else if merged.Load() {
				otherAuthor := strings.ReplaceAll(mergedPull, `"id":1,"login":"alice"`, `"id":2,"login":"bob"`)
				_, _ = fmt.Fprint(w, "["+otherAuthor+"]")
				return
			}
			_, _ = fmt.Fprint(w, `[]`)
		default:
			t.Errorf("commit scope read unrelated endpoint %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	cache := map[string]models.ContributionCommitDetail{}
	options := Options{CommitDetails: func(_ context.Context, shas []string) (map[string]models.ContributionCommitDetail, error) {
		details := map[string]models.ContributionCommitDetail{}
		for _, sha := range shas {
			if detail, ok := cache[sha]; ok {
				details[sha] = detail
			}
		}
		return details, nil
	}}
	for _, pass := range []struct {
		name   string
		merged bool
	}{{"unmerged", false}, {"merged", true}} {
		t.Run(pass.name, func(t *testing.T) {
			merged.Store(pass.merged)
			before := commitMetricSnapshot(t)
			var event models.Contribution
			err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "commits", options, func(page models.ContributionPage) error {
				for _, detail := range page.CommitDetails {
					cache[detail.SHA] = detail
				}
				for _, contribution := range page.Events {
					event = contribution
				}
				if len(page.CompletedScopes) != 0 {
					t.Error("overlapping commit refresh marked full branch replacement")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if event.EventID != "99:commit:a" || event.Kind != "commit" || event.SourceScope != "commits" || event.UserID != 1 || event.Login != "alice" ||
				event.Metadata.IsInMergedPR != pass.merged || event.Metadata.Additions == nil || *event.Metadata.Additions != 4 ||
				event.Metadata.Deletions == nil || *event.Metadata.Deletions != 0 {
				t.Fatalf("cached/mutable facts=%+v", event)
			}
			want := map[string]float64{"source": 1, "repos/list-commits": 1, "graphql/commit-facts": 1, "repos/list-pull-requests-associated-with-commit": 2, "rest": 1}
			if pass.merged {
				want["durable_hit"] = 1
			} else {
				want["miss"] = 1
			}
			requireCommitMetricDelta(t, before, want)
		})
	}
	if graphQLRequests.Load() != 2 || associationRequests.Load() != 4 {
		t.Fatalf("graphql=%d association=%d", graphQLRequests.Load(), associationRequests.Load())
	}
}

func TestCollectRefreshesOldCommitAssociationsOnceAfterUpdatedPulls(t *testing.T) {
	const oldCommit = `{"sha":"old-merge","author":{"id":1,"login":"alice"},"commit":{"committer":{"date":"2009-01-01T00:00:00Z"}}}`
	branchReads, graphQLReads := 0, 0
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		body := "[]"
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			branchReads++
			if strings.HasPrefix(r.URL.Query().Get("since"), "2007-12-31") {
				body = "[" + oldCommit + "]"
			}
		case "/graphql":
			graphQLReads++
			body = graphQLCommitFacts(t, r, map[string]string{"old-merge": commitFactsJSON("old-merge", 1, 0, false, mergedNode)})
		case "/repos/org/repo/pulls":
			body = "[" + mergedPull + "," + strings.ReplaceAll(strings.ReplaceAll(mergedPull, `"number":3`, `"number":7`), `"id":8`, `"id":19`) + "]"
		case "/repos/org/repo/pulls/3":
			body = mergedPull
		case "/repos/org/repo/pulls/7":
			body = strings.ReplaceAll(strings.ReplaceAll(mergedPull, `"number":3`, `"number":7`), `"id":8`, `"id":19`)
		case "/repos/org/repo/pulls/3/reviews", "/repos/org/repo/pulls/7/reviews", "/repos/org/repo/issues/3/timeline", "/repos/org/repo/issues/7/timeline", "/repos/org/repo/issues", "/repos/org/repo/issues/comments", "/repos/org/repo/pulls/comments":
		default:
			t.Errorf("unexpected endpoint %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, body)
	})
	got, err := contributionWindow(t, c)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range got {
		if event.EventID == "99:commit:old-merge" {
			found = event.Metadata.IsInMergedPR
		}
	}
	if !found || branchReads != 2 || graphQLReads != 1 {
		t.Fatalf("old associations not refreshed once: found=%v branch=%d graphql=%d", found, branchReads, graphQLReads)
	}
}

func TestCollectFullCommitSourceMarksReplacement(t *testing.T) {
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo" {
			_, _ = fmt.Fprint(w, `{"id":99}`)
			return
		}
		_, _ = fmt.Fprint(w, `[]`)
	})
	window := testWindow(t)
	window.CommitsSince = models.HistoryStart
	complete := false
	err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, "commits", Options{}, func(page models.ContributionPage) error {
		for _, scope := range page.CompletedScopes {
			complete = complete || scope == "commits"
		}
		if !json.Valid(page.Next.NestedState) {
			t.Error("invalid normalized state")
		}
		return nil
	})
	if err != nil || !complete {
		t.Fatalf("full branch replacement incomplete=%v err=%v", !complete, err)
	}
}
