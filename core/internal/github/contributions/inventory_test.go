package contributions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// inventoryServer lists issue 6 (updated long ago) and pull request 9 on page one, issue 10 on page two.
func inventoryServer(t *testing.T, inventoryReads *atomic.Int32) API {
	t.Helper()
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		body := "[]"
		if r.URL.Path == "/repos/org/repo/issues" && r.URL.Query().Get("sort") == "created" {
			inventoryReads.Add(1)
			if r.URL.Query().Get("direction") != "asc" || r.URL.Query().Get("since") != "" || r.URL.Query().Get("state") != "all" {
				t.Errorf("inventory query = %s", r.URL.RawQuery)
			}
			if r.URL.Query().Get("page") == "" {
				w.Header().Set("Link", fmt.Sprintf(`<http://%s/repos/org/repo/issues?sort=created&direction=asc&state=all&per_page=100&page=2>; rel="next"`, r.Host))
				body = `[{"id":16,"number":6,"created_at":"2009-01-01T00:00:00Z","updated_at":"2009-01-02T00:00:00Z"},
					{"id":19,"number":9,"created_at":"2009-01-03T00:00:00Z","updated_at":"2009-01-03T00:00:00Z","pull_request":{}}]`
			} else {
				body = `[{"id":110,"number":10,"created_at":"2009-01-04T00:00:00Z","updated_at":"2009-01-04T00:00:00Z"}]`
			}
		}
		_, _ = fmt.Fprint(w, body)
	})
	return c.Installation(42)
}

func collectWith(t *testing.T, api API, from models.ContributionCursor, options Options, stop func(models.ContributionPage) bool) ([]models.ContributionPage, error) {
	t.Helper()
	var pages []models.ContributionPage
	errStop := errors.New("stop")
	err := Collect(t.Context(), api, 99, "org", "repo", testWindow(t), from, options, func(page models.ContributionPage) error {
		pages = append(pages, page)
		if stop != nil && stop(page) {
			return errStop
		}
		return nil
	})
	if errors.Is(err, errStop) {
		err = nil
	}
	return pages, err
}

func revalidated(pages []models.ContributionPage) []string {
	var out []string
	for _, p := range pages {
		out = append(out, p.RevalidateScopes...)
		for _, scope := range p.CompletedScopes {
			out = append(out, "completed "+scope)
		}
	}
	return out
}

// Stored issues the complete inventory does not list are named for their own read, whatever their update
// time; a listed issue outside the update window is neither refreshed nor retired.
func TestIssueInventoryNamesOnlyUnlistedStoredIssues(t *testing.T) {
	var reads atomic.Int32
	api := inventoryServer(t, &reads)
	stored := func(context.Context) ([]int64, error) { return []int64{5, 6, 9}, nil }
	pages, err := collectWith(t, api, models.ContributionCursor{}, Options{StoredIssues: stored}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := revalidated(pages); !slices.Equal(got, []string{"issue:5", "issue:9"}) {
		t.Fatalf("revalidated = %v, want the deleted issue and the stored pull request", got)
	}
	// The same list is what publication may retire, together with an earlier 404 of each issue's own read.
	var unlisted []string
	for _, p := range pages {
		unlisted = append(unlisted, p.UnlistedIssues...)
	}
	if !slices.Equal(unlisted, []string{"issue:5", "issue:9"}) {
		t.Fatalf("unlisted issues = %v, want the issues the complete inventory did not list", unlisted)
	}
	if last := pages[len(pages)-1].Next; last.Phase != models.PhaseDone || reads.Load() != 2 {
		t.Fatalf("final cursor = %+v after %d inventory reads", last, reads.Load())
	}
}

// The inventory resumes from its checkpoint without listing stored issues again, and is skipped when not requested.
func TestIssueInventoryResumesAndIsOptional(t *testing.T) {
	var reads atomic.Int32
	api := inventoryServer(t, &reads)
	stored := func(context.Context) ([]int64, error) { return []int64{5, 6, 9}, nil }
	pages, err := collectWith(t, api, models.ContributionCursor{}, Options{StoredIssues: stored}, func(p models.ContributionPage) bool {
		return p.Next.Phase == models.PhaseIssues && p.Next.Next != "" && reads.Load() == 1
	})
	if err != nil {
		t.Fatal(err)
	}
	resume := pages[len(pages)-1].Next
	if resume.Phase != models.PhaseIssues || resume.NestedStep != "" || !strings.Contains(string(resume.NestedState), `"issue_inventory":true`) {
		t.Fatalf("checkpoint = %+v, want the inventory's second page", resume)
	}
	noStore := func(context.Context) ([]int64, error) { return nil, errors.New("stored issues listed again") }
	pages, err = collectWith(t, api, resume, Options{StoredIssues: noStore}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := revalidated(pages); !slices.Equal(got, []string{"issue:5", "issue:9"}) || reads.Load() != 2 {
		t.Fatalf("resumed revalidation = %v after %d reads", got, reads.Load())
	}
	reads.Store(0)
	if pages, err = collectWith(t, api, models.ContributionCursor{}, Options{}, nil); err != nil || len(revalidated(pages)) != 0 || reads.Load() != 0 {
		t.Fatalf("pass without an inventory: %v, %v, %d reads", revalidated(pages), err, reads.Load())
	}
}

// previousNestedState is nestedState as the previous release decodes it, without the inventory fields.
type previousNestedState struct {
	Parent         *parentPage                      `json:"parent,omitempty"`
	Pull           *models.ContributionPull         `json:"pull,omitempty"`
	Issue          *models.ContributionIssue        `json:"issue,omitempty"`
	Commit         *models.ContributionCommit       `json:"commit,omitempty"`
	Detail         *models.ContributionCommitDetail `json:"detail,omitempty"`
	Events         []models.Contribution            `json:"events,omitempty"`
	HasLinkedIssue bool                             `json:"has_linked_issue,omitempty"`
	HasLinkedPR    bool                             `json:"has_linked_pr,omitempty"`
	Merged         bool                             `json:"merged,omitempty"`
	RefreshCommits bool                             `json:"refresh_commits,omitempty"`
	CommitRefresh  bool                             `json:"commit_refresh,omitempty"`
}

// A previous-release worker that resumes an inventory checkpoint reads its listing as the issue list:
// it finishes the pass and names no issue for a read of its own, so nothing is retired.
func TestPreviousReleaseResumesAnInventoryCheckpoint(t *testing.T) {
	var reads atomic.Int32
	api := inventoryServer(t, &reads)
	stored := func(context.Context) ([]int64, error) { return []int64{5, 6, 9}, nil }
	pages, err := collectWith(t, api, models.ContributionCursor{}, Options{StoredIssues: stored}, func(p models.ContributionPage) bool {
		return p.Next.Phase == models.PhaseIssues && p.Next.Next != "" && reads.Load() == 1
	})
	if err != nil {
		t.Fatal(err)
	}
	resume := pages[len(pages)-1].Next
	var previous previousNestedState
	if err := json.Unmarshal(resume.NestedState, &previous); err != nil {
		t.Fatalf("previous release cannot decode the checkpoint: %v", err)
	}
	if resume.NestedState, err = json.Marshal(previous); err != nil {
		t.Fatal(err)
	}
	// The previous release has no inventory option; with none, this code runs its issue list unchanged.
	pages, err = collectWith(t, api, resume, Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := revalidated(pages); len(got) != 0 || pages[len(pages)-1].Next.Phase != models.PhaseDone || reads.Load() != 2 {
		t.Fatalf("previous release: revalidated = %v, final = %+v, inventory reads = %d", got, pages[len(pages)-1].Next, reads.Load())
	}
}
