package contributions

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// GitHub redirects issues/get of a transferred issue to its new repository, where it has another number. The
// redirect is settled by the target repository's ID; a direct answer is settled by its repository_url.
func TestIssueSourceChecksTheRepositoryOfARedirectedIssue(t *testing.T) {
	for _, tc := range []struct {
		name, location, repositoryURL string
		number                        int64
		direct                        bool
		otherStatus, ownStatus        int
		otherID                       int64
		ownName                       string
		wantEvents, wantUnavailable   bool
		wantMoved                     *MovedError
	}{
		{name: "transferred to a visible repository", location: "/repos/other/place/issues/9", repositoryURL: "/repos/other/place", number: 9,
			otherStatus: http.StatusOK, otherID: 500, wantMoved: &MovedError{Scope: "issue:4", RepositoryID: 500, Number: 9, Location: "/repos/other/place/issues/9"}},
		{name: "transferred to a hidden repository", location: "/repos/other/place/issues/9", repositoryURL: "/repos/other/place", number: 9,
			otherStatus: http.StatusNotFound, ownStatus: http.StatusOK, ownName: "org/repo", wantMoved: &MovedError{Scope: "issue:4", Location: "/repos/other/place/issues/9"}},
		{name: "transferred, ownership unverified", location: "/repos/other/place/issues/9", repositoryURL: "/repos/other/place", number: 9,
			otherStatus: http.StatusNotFound, ownStatus: http.StatusForbidden, wantUnavailable: true},
		{name: "repository renamed", location: "/repos/org/renamed/issues/4", repositoryURL: "/repos/org/renamed", number: 4,
			otherStatus: http.StatusOK, otherID: 99, wantEvents: true},
		{name: "unreadable repository url", repositoryURL: "/repos/other/place/extra", number: 4, direct: true, ownStatus: http.StatusOK, ownName: "org/repo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issue := func(w http.ResponseWriter) {
				_, _ = fmt.Fprintf(w, `{"id":44,"number":%d,"user":{"id":2,"login":"bob"},"repository_url":%q,`+
					`"created_at":"2026-10-01T00:00:00Z","updated_at":"2026-10-26T08:00:00Z","state":"open"}`, tc.number, "https://api.github.com"+tc.repositoryURL)
			}
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/issues/4":
					if tc.direct {
						issue(w)
						return
					}
					http.Redirect(w, r, tc.location, http.StatusMovedPermanently)
				case tc.location:
					issue(w)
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
			switch {
			case tc.wantEvents:
				if err != nil || len(events) != 1 {
					t.Fatalf("err = %v, events = %d; want the issue collected", err, len(events))
				}
				return
			case tc.wantMoved != nil:
				moved, ok := errors.AsType[*MovedError](err)
				if !ok || *moved != *tc.wantMoved {
					t.Fatalf("err = %v; want %+v", err, *tc.wantMoved)
				}
			case tc.wantUnavailable:
				unavailable, ok := errors.AsType[*RedirectTargetUnavailableError](err)
				if !ok || unavailable.Scope != "issue:4" || unavailable.Status != http.StatusNotFound {
					t.Fatalf("err = %v; want the refused target kept", err)
				}
			default:
				parent, ok := errors.AsType[*ParentRepositoryError](err)
				if !ok || parent.Moved || parent.Scope != "issue:4" {
					t.Fatalf("err = %v; want an unverified repository error", err)
				}
			}
			if len(events) != 0 {
				t.Fatalf("events = %d, want none", len(events))
			}
		})
	}
}
