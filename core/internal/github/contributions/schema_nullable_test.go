package contributions

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// merge_commit_sha is nullable in the REST description and unused here, so a merged pull without one still collects.
func TestCollectSourceMergedPullWithoutMergeCommitSHA(t *testing.T) {
	const pull = `{"id":8,"number":3,"user":{"id":1,"login":"alice"},"created_at":"2026-10-01T00:00:00Z","updated_at":"2026-10-26T17:00:00Z",` +
		`"closed_at":"2026-10-26T17:00:00Z","merged_at":"2026-10-26T17:00:00Z","merged_by":{"id":2,"login":"bob"},"merge_commit_sha":null,"state":"closed","base":{"repo":{"id":99}}}`
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo/pulls/3" {
			_, _ = fmt.Fprint(w, pull)
			return
		}
		_, _ = fmt.Fprint(w, "[]")
	})
	events := map[string]models.Contribution{}
	err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "pull:3", Options{},
		func(page models.ContributionPage) error {
			for _, event := range page.Events {
				events[event.Kind] = event
			}
			return nil
		})
	if err != nil {
		t.Fatalf("CollectSource(pull:3) = %v", err)
	}
	if _, ok := events["pr_merge"]; !ok {
		t.Fatalf("events = %v, want the merge", events)
	}
}

// A null entry in a commit's associated pull request connection leaves the list unread, and REST reads it.
func TestCollectCommitFactsNullAssociationEntryUsesREST(t *testing.T) {
	sha := repeatSHA('3')
	facts := map[string]string{sha: commitFactsJSON(sha, 4, 1, false, "null")}
	var rest atomic.Int32
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+commitJSON(sha, "2026-10-26T01:00:00Z")+"]")
		case "/graphql":
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, facts))
		case "/repos/org/repo/commits/" + sha + "/pulls":
			rest.Add(1)
			_, _ = fmt.Fprint(w, "["+mergedPull+"]")
		default:
			emptyPhase(t, w, r)
		}
	})
	var recorder commitRecorder
	if err := recorder.collect(t, c, Options{}); err != nil {
		t.Fatalf("collect: %v", err)
	}
	if rest.Load() != 1 {
		t.Fatalf("REST association reads = %d, want one", rest.Load())
	}
	requireCommitStats(t, &recorder, sha, 4, 1, true)
}
