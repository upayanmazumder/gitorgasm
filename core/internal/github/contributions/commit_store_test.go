package contributions

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// A page that resumes inside a commit's association list reads stored statistics once, for the other commits only.
func TestResumedCommitPageReadsStoredStatisticsOnce(t *testing.T) {
	resumed, next := repeatSHA('1'), repeatSHA('2')
	var fail atomic.Bool
	fail.Store(true)
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+commitJSON(resumed, "2026-10-26T01:00:00Z")+","+commitJSON(next, "2026-10-26T02:00:00Z")+"]")
		case "/graphql":
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, map[string]string{
				resumed: commitFactsJSON(resumed, 0, 2, true),
				next:    commitFactsJSON(next, 99, 99, false),
			}))
		case "/repos/org/repo/commits/" + resumed + "/pulls":
			if r.URL.Query().Get("page") == "" {
				w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?page=2>; rel="next"`, r.Host, r.URL.Path))
			} else if fail.Load() {
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(http.StatusForbidden)
				_, _ = fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
				return
			}
			_, _ = fmt.Fprint(w, "[]")
		default:
			emptyPhase(t, w, r)
		}
	})
	var reads queryLog
	options := Options{CommitDetails: func(_ context.Context, shas []string) (map[string]models.ContributionCommitDetail, error) {
		reads.add(shas)
		return map[string]models.ContributionCommitDetail{next: {SHA: next, Additions: 4, Deletions: 1}}, nil
	}}
	var recorder commitRecorder
	if err := recorder.collect(t, c, options); err == nil {
		t.Fatal("association page did not fail")
	}
	if recorder.cursor.ItemID != resumed || recorder.cursor.NestedStep != "commit_associations" {
		t.Fatalf("cursor = %+v, want the association list of the first commit", recorder.cursor)
	}
	fail.Store(false)
	if err := recorder.collect(t, c, options); err != nil {
		t.Fatal(err)
	}
	if got := reads.all(); !slices.EqualFunc(got, [][]string{{resumed, next}, {next}}, slices.Equal) {
		t.Errorf("stored statistics reads = %v, want one per page and none for the resumed commit", got)
	}
	requireCommitStats(t, &recorder, resumed, 0, 2, false)
	requireCommitStats(t, &recorder, next, 4, 1, false)
	if want := []models.ContributionCommitDetail{{SHA: resumed, Additions: 0, Deletions: 2}}; !slices.Equal(recorder.details, want) {
		t.Errorf("commit details = %v, want only the commit without a stored record: %v", recorder.details, want)
	}
}
