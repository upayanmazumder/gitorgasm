package contributions

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// GitHub redirects issues/get of a transferred issue to its new repository, where it has another number.
func TestIssueSourceChecksTheRepositoryOfARedirectedIssue(t *testing.T) {
	for _, tc := range []struct {
		name, location, repositoryURL string
		number                        int64
		otherStatus, ownStatus        int
		otherID                       int64
		ownName                       string
		wantEvents, wantMoved         bool
	}{
		{name: "transferred to a visible repository", location: "/repos/other/place/issues/9", repositoryURL: "/repos/other/place", number: 9,
			otherStatus: http.StatusOK, otherID: 500, wantMoved: true},
		{name: "transferred to a hidden repository", location: "/repos/other/place/issues/9", repositoryURL: "/repos/other/place", number: 9,
			otherStatus: http.StatusNotFound, ownStatus: http.StatusOK, ownName: "org/repo", wantMoved: true},
		{name: "transferred, ownership unverified", location: "/repos/other/place/issues/9", repositoryURL: "/repos/other/place", number: 9,
			otherStatus: http.StatusNotFound, ownStatus: http.StatusForbidden},
		{name: "repository renamed", location: "/repos/org/renamed/issues/4", repositoryURL: "/repos/org/renamed", number: 4,
			otherStatus: http.StatusOK, otherID: 99, wantEvents: true},
		{name: "unreadable repository url", location: "/repos/other/place/issues/9", repositoryURL: "/repos/other/place/extra", number: 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/issues/4":
					http.Redirect(w, r, tc.location, http.StatusMovedPermanently)
				case tc.location:
					_, _ = fmt.Fprintf(w, `{"id":44,"number":%d,"user":{"id":2,"login":"bob"},"repository_url":%q,`+
						`"created_at":"2026-10-01T00:00:00Z","updated_at":"2026-10-26T08:00:00Z","state":"open"}`, tc.number, "https://api.github.com"+tc.repositoryURL)
				case "/repos/org/repo/issues/4/timeline":
					_, _ = fmt.Fprint(w, `[]`)
				case "/repos/other/place", "/repos/org/renamed":
					w.WriteHeader(tc.otherStatus)
					_, _ = fmt.Fprintf(w, `{"id":%d}`, tc.otherID)
				case "/repos/org/repo":
					w.WriteHeader(tc.ownStatus)
					_, _ = fmt.Fprintf(w, `{"id":99,"full_name":%q}`, tc.ownName)
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			var events []models.Contribution
			err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "issue:4", Options{},
				func(page models.ContributionPage) error {
					events = append(events, page.Events...)
					return nil
				})
			if tc.wantEvents {
				if err != nil || len(events) != 1 {
					t.Fatalf("err = %v, events = %d; want the issue collected", err, len(events))
				}
				return
			}
			parent, ok := errors.AsType[*ParentRepositoryError](err)
			if !ok || parent.Moved != tc.wantMoved || parent.Scope != "issue:4" || len(events) != 0 {
				t.Fatalf("err = %v, events = %d; want a repository error with moved = %t", err, len(events), tc.wantMoved)
			}
		})
	}
}
