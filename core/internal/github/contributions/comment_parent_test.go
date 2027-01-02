package contributions

import (
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// A comment read through its old address after its issue moved is not collected for this repository.
// Only a parent repository that GitHub shows under another ID counts as moved; anything else is unverified.
func TestCommentSourceChecksItsParentRepository(t *testing.T) {
	for _, tc := range []struct {
		name, parent string
		review       bool
		repoStatus   int
		repoID       int64
		ownStatus    int
		ownID        int64
		ownName      string
		wantEvent    bool
		wantMoved    bool
		wantRepoGets int32
	}{
		{name: "own", parent: "https://api.github.com/repos/org/repo/issues/4", wantEvent: true},
		{name: "own under an API path prefix", parent: "https://ghe.example/api/v3/repos/ORG/Repo/issues/4", wantEvent: true},
		{name: "own review comment", parent: "https://api.github.com/repos/org/repo/pulls/4", review: true, wantEvent: true},
		{name: "renamed repository", parent: "https://api.github.com/repos/org/renamed/issues/4", repoStatus: http.StatusOK, repoID: 99, wantEvent: true, wantRepoGets: 1},
		{name: "transferred issue", parent: "https://api.github.com/repos/other/place/issues/4", repoStatus: http.StatusOK, repoID: 500, wantMoved: true, wantRepoGets: 1},
		{name: "hidden other repository", parent: "https://api.github.com/repos/other/place/issues/4", repoStatus: http.StatusNotFound,
			ownStatus: http.StatusOK, ownID: 99, ownName: "org/repo", wantMoved: true, wantRepoGets: 2},
		{name: "hidden other repository while this one is renamed", parent: "https://api.github.com/repos/other/place/issues/4", repoStatus: http.StatusNotFound,
			ownStatus: http.StatusOK, ownID: 99, ownName: "org/renamed", wantMoved: true, wantRepoGets: 2},
		{name: "hidden path that this repository answers under", parent: "https://api.github.com/repos/other/place/issues/4", repoStatus: http.StatusNotFound,
			ownStatus: http.StatusOK, ownID: 99, ownName: "Other/Place", wantRepoGets: 2},
		{name: "hidden other repository, own identity changed", parent: "https://api.github.com/repos/other/place/issues/4", repoStatus: http.StatusNotFound,
			ownStatus: http.StatusOK, ownID: 7, ownName: "org/repo", wantRepoGets: 2},
		{name: "hidden other repository, own repository hidden", parent: "https://api.github.com/repos/other/place/issues/4", repoStatus: http.StatusNotFound,
			ownStatus: http.StatusNotFound, wantRepoGets: 2},
		{name: "refused other repository", parent: "https://api.github.com/repos/other/place/issues/4", repoStatus: http.StatusForbidden, wantRepoGets: 1},
		{name: "missing parent", parent: ""},
		{name: "review comment naming an issue", parent: "https://api.github.com/repos/org/repo/issues/4", review: true},
		{name: "unreadable parent", parent: "https://api.github.com/repos/org/repo/issues/4?x=1"},
		{name: "parent without a number", parent: "https://api.github.com/repos/org/repo/issues/four"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var repoGets atomic.Int32
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/issues/comments/51", "/repos/org/repo/pulls/comments/51":
					field := "issue_url"
					if tc.review {
						field = "pull_request_url"
					}
					_, _ = fmt.Fprintf(w, `{"id":51,"user":{"id":2,"login":"bob"},"created_at":"2009-01-01T00:00:00Z","updated_at":"2009-01-01T00:00:00Z",%q:%q}`, field, tc.parent)
				case "/repos/org/renamed", "/repos/other/place":
					repoGets.Add(1)
					w.WriteHeader(tc.repoStatus)
					_, _ = fmt.Fprintf(w, `{"id":%d}`, tc.repoID)
				case "/repos/org/repo":
					repoGets.Add(1)
					w.WriteHeader(tc.ownStatus)
					_, _ = fmt.Fprintf(w, `{"id":%d,"full_name":%q}`, tc.ownID, tc.ownName)
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			scope := "comment:51"
			if tc.review {
				scope = "review_comment:51"
			}
			var events []models.Contribution
			err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, scope, Options{},
				func(page models.ContributionPage) error {
					events = append(events, page.Events...)
					return nil
				})
			parent, isParent := errors.AsType[*ParentRepositoryError](err)
			switch {
			case tc.wantEvent && (err != nil || len(events) != 1):
				t.Fatalf("err = %v, events = %d; want the comment collected", err, len(events))
			case !tc.wantEvent && (!isParent || parent.Moved != tc.wantMoved || len(events) != 0):
				t.Fatalf("err = %v, events = %d; want a parent error with moved = %t", err, len(events), tc.wantMoved)
			}
			if repoGets.Load() != tc.wantRepoGets {
				t.Fatalf("repos/get reads = %d, want %d", repoGets.Load(), tc.wantRepoGets)
			}
		})
	}
}
