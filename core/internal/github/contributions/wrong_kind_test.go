package contributions

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

const pullAsIssue = `{"id":4040,"number":40,"user":{"id":2,"login":"bob","type":"User"},"repository_url":"https://api.github.com/repos/org/repo",` +
	`"pull_request":{"url":"https://api.github.com/repos/org/repo/pulls/40"},"created_at":"2026-10-01T00:00:00Z","updated_at":"2026-10-26T08:00:00Z","state":"open"}`

func TestCollectSourceIssueThatIsAPullRequestNamesThePullSource(t *testing.T) {
	requests := 0
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path == "/repos/org/repo" {
			_, _ = fmt.Fprint(w, `{"id":99}`)
			return
		}
		if r.URL.Path != "/repos/org/repo/issues/40" {
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, pullAsIssue)
	})
	emitted := 0
	err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "issue:40", Options{},
		func(models.ContributionPage) error { emitted++; return nil })
	wrongKind, ok := errors.AsType[*WrongKindError](err)
	if !ok || wrongKind.Scope != "issue:40" || wrongKind.Equivalent != "pull:40" {
		t.Fatalf("CollectSource(issue:40) = %v, want the equivalent pull source", err)
	}
	if emitted != 0 || requests != 2 {
		t.Fatalf("emitted %d pages after %d requests, want none after the issue and its repository", emitted, requests)
	}
}

// An Enterprise API base puts a path prefix before /repos/, and GitHub may spell the names in another case.
func TestCollectSourceMatchesRepositoryURLBehindAPathPrefix(t *testing.T) {
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo" {
			_, _ = fmt.Fprint(w, `{"id":99}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"id":4040,"number":40,"repository_url":"https://ghe.example/api/v3/repos/Org/Repo","pull_request":{},"created_at":"2026-10-01T00:00:00Z","updated_at":"2026-10-26T08:00:00Z"}`)
	})
	err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "issue:40", Options{},
		func(models.ContributionPage) error { return nil })
	if wrongKind, ok := errors.AsType[*WrongKindError](err); !ok || wrongKind.Equivalent != "pull:40" {
		t.Fatalf("CollectSource = %v, want the equivalent pull source", err)
	}
}

func TestCollectSourcePullRequestAnswerFromAnotherRepositoryIsNotReclassified(t *testing.T) {
	for _, repositoryURL := range []string{"https://api.github.com/repos/org/other", "https://api.github.com/repos/org/other/repos/org/repo"} {
		c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/org/repo" {
				_, _ = fmt.Fprint(w, `{"id":99}`)
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":4040,"number":40,"repository_url":%q,"pull_request":{},"created_at":"2026-10-01T00:00:00Z","updated_at":"2026-10-26T08:00:00Z"}`, repositoryURL)
		})
		err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "issue:40", Options{},
			func(models.ContributionPage) error { return nil })
		if _, ok := errors.AsType[*WrongKindError](err); err == nil || ok {
			t.Fatalf("CollectSource with %s = %v, want an unreclassified detail error", repositoryURL, err)
		}
	}
}

// A listed issue can be a pull request by the time its detail is read; the pass must finish its other phases.
func TestCollectIssuePhaseContinuesPastAPullRequestDetail(t *testing.T) {
	visits := map[string]int{}
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		visits[r.URL.Path]++
		body := "[]"
		switch r.URL.Path {
		case "/repos/org/repo/issues":
			body = `[{"id":4040,"number":40,"updated_at":"2026-10-26T08:00:00Z"},` + issueSix + `]`
		case "/repos/org/repo/issues/40":
			body = pullAsIssue
		case "/repos/org/repo/issues/6":
			body = issueSix
		case "/repos/org/repo/issues/6/timeline", "/repos/org/repo/issues/comments", "/repos/org/repo/pulls/comments":
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, body)
	})
	got := map[string]models.Contribution{}
	var last models.ContributionCursor
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{Phase: models.PhaseIssues}, Options{},
		func(page models.ContributionPage) error {
			for _, event := range page.Events {
				got[event.EventID] = event
			}
			last = page.Next
			return nil
		})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if last.Phase != models.PhaseDone || visits["/repos/org/repo/issues/comments"] != 1 || visits["/repos/org/repo/pulls/comments"] != 1 {
		t.Fatalf("pass stopped early: phase=%q visits=%v", last.Phase, visits)
	}
	scopes := map[string]int{}
	for _, event := range got {
		scopes[event.SourceScope]++
	}
	if scopes["issue:40"] != 0 || scopes["issue:6"] == 0 {
		t.Fatalf("event scopes = %v, want issue:6 only", scopes)
	}
}
