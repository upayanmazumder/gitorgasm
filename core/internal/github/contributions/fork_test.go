package contributions

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func TestForkFloor(t *testing.T) {
	issue := func(id int, created string) string {
		return fmt.Sprintf(`{"id":%d,"number":%d,"user":{"id":2,"login":"bob"},"created_at":%q,"updated_at":"2026-10-26T20:00:00Z","state":"open"}`, id+100, id, created)
	}
	issues := map[string]string{"1": issue(1, "2026-10-26T05:00:00Z"), "2": issue(2, "2026-10-26T12:00:00Z")}
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		body := "[]"
		switch path := r.URL.Path; {
		case path == "/repos/org/repo/issues":
			body = "[" + issues["1"] + "," + issues["2"] + "]"
		case issues[strings.TrimPrefix(path, "/repos/org/repo/issues/")] != "":
			body = issues[strings.TrimPrefix(path, "/repos/org/repo/issues/")]
		}
		_, _ = fmt.Fprint(w, body)
	})
	window := testWindow(t)
	window.HistoryFloor = mustTime(t, "2026-10-26T10:00:00Z")
	var got []models.Contribution
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
		got = append(got, page.Events...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Kind != "issue_open" || got[0].EventID != "99:issue_open:102" {
		t.Fatalf("fork floor kept wrong events: %+v", got)
	}
}

func TestForkCompareCommits(t *testing.T) {
	commit := func(sha string) string {
		return fmt.Sprintf(`{"sha":%q,"author":{"id":1,"login":"alice"},"commit":{"committer":{"date":"2026-10-26T01:00:00Z"}}}`, sha)
	}
	facts := map[string]string{}
	pages := map[string][]string{"1": nil, "2": {commit("last")}}
	facts["last"] = commitFactsJSON("last", 1, 0, false)
	for i := range comparePageSize {
		sha := fmt.Sprintf("c%03d", i)
		pages["1"] = append(pages["1"], commit(sha))
		facts[sha] = commitFactsJSON(sha, 1, 0, false)
	}
	var comparePages []string
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		body := "[]"
		switch r.URL.Path {
		case "/repos/org/repo/compare/up:main...org:dev":
			page := r.URL.Query().Get("page")
			comparePages = append(comparePages, page)
			body = `{"commits":[` + strings.Join(pages[page], ",") + `]}`
		case "/repos/org/repo/commits":
			t.Error("fork listed parent history through /commits")
		case "/graphql":
			body = graphQLCommitFacts(t, r, facts)
		}
		_, _ = fmt.Fprint(w, body)
	})
	window := testWindow(t)
	window.ForkCompare = &models.ForkCompare{Base: "up:main", Head: "org:dev"}
	commits := 0
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
		for _, event := range page.Events {
			if event.Kind == "commit" {
				commits++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if commits != comparePageSize+1 || strings.Join(comparePages, ",") != "1,2" {
		t.Fatalf("compare commits=%d pages=%v", commits, comparePages)
	}
}

func TestForkCompareUnavailableDefersAfterEarlierPage(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusUnprocessableEntity} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			facts := map[string]string{}
			var first []string
			for i := range comparePageSize {
				sha := fmt.Sprintf("c%03d", i)
				first = append(first, fmt.Sprintf(`{"sha":%q,"author":{"id":1,"login":"alice"},"commit":{"committer":{"date":"2026-10-26T01:00:00Z"}}}`, sha))
				facts[sha] = commitFactsJSON(sha, 1, 0, false)
			}
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/compare/up:main...org:dev":
					if r.URL.Query().Get("page") != "1" {
						w.WriteHeader(status)
						_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
						return
					}
					_, _ = fmt.Fprint(w, `{"commits":[`+strings.Join(first, ",")+`]}`)
				case "/graphql":
					_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, facts))
				default:
					_, _ = fmt.Fprint(w, "[]")
				}
			})
			window := testWindow(t)
			window.ForkCompare = &models.ForkCompare{Base: "up:main", Head: "org:dev"}
			var last models.ContributionCursor
			err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
				last = page.Next
				return nil
			})
			var apiErr *github.APIError
			if !errors.As(err, &apiErr) || apiErr.Status != status {
				t.Fatalf("compare %d = %v, want the answer returned as an error", status, err)
			}
			if last.Phase != models.PhaseCommits || !strings.Contains(last.Next, "page=2") {
				t.Fatalf("compare %d finished the commit listing: %+v", status, last)
			}
		})
	}
}

func TestForkCompareRequiresCommitsArray(t *testing.T) {
	for body, valid := range map[string]bool{`{}`: false, `{"commits":null}`: false, `{"commits":[]}`: true} {
		c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "/compare/") {
				_, _ = fmt.Fprint(w, body)
				return
			}
			_, _ = fmt.Fprint(w, "[]")
		})
		window := testWindow(t)
		window.ForkCompare = &models.ForkCompare{Base: "up:main", Head: "org:dev"}
		err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(models.ContributionPage) error { return nil })
		if (err == nil) != valid || (!valid && !errors.Is(err, github.ErrNullPage)) {
			t.Fatalf("compare body %s: err = %v, want accepted %t", body, err, valid)
		}
	}
}

func TestForkCommitListingRestartsWhenRefsChange(t *testing.T) {
	stale := models.ContributionCursor{Phase: models.PhaseCommits, Next: "/repos/org/repo/compare/old:trunk...org:dev?per_page=100&page=2",
		NestedState: []byte(`{"parent":{"commits":[{"sha":"old"}],"next":"/repos/org/repo/compare/old:trunk...org:dev?per_page=100&page=3"}}`)}
	for name, compare := range map[string]*models.ForkCompare{"moved parent": {Base: "up:main", Head: "org:dev"}, "inaccessible parent": nil} {
		t.Run(name, func(t *testing.T) {
			var requests []string
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.URL.Path+"?page="+r.URL.Query().Get("page"))
				if strings.Contains(r.URL.Path, "/compare/") {
					_, _ = fmt.Fprint(w, `{"commits":[]}`)
					return
				}
				_, _ = fmt.Fprint(w, "[]")
			})
			window := testWindow(t)
			window.ForkCompare = compare
			var pages []models.ContributionPage
			err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, stale, Options{}, func(page models.ContributionPage) error {
				pages = append(pages, page)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(pages) == 0 || !pages[0].ResetCommits || pages[0].Next.Next != "" || strings.Contains(string(pages[0].Next.NestedState), "old") {
				t.Fatalf("stale listing was not restarted: %+v", pages)
			}
			want := "/repos/org/repo/commits?page="
			if compare != nil {
				want = "/repos/org/repo/compare/up:main...org:dev?page=1"
			}
			if len(requests) == 0 || requests[0] != want || strings.Contains(strings.Join(requests, ","), "old:trunk") {
				t.Fatalf("requests = %v, want a fresh listing from %s", requests, want)
			}
		})
	}
}

func TestHistoryFloorStaysInsideWindow(t *testing.T) {
	window := testWindow(t)
	window.HistoryFloor = window.Until.Add(time.Hour)
	if got := historyFloor(window); !got.Equal(window.Until.Add(-time.Second)) {
		t.Fatalf("floor = %s", got)
	}
}

func TestForkCompareCommitRefreshUsesFloor(t *testing.T) {
	// An older commit before CommitsSince must still be refreshed during CommitRefresh.
	oldCommit := `{"sha":"oldsha","author":{"id":1,"login":"alice"},"commit":{"committer":{"date":"2026-10-01T12:00:00Z"}}}`
	facts := map[string]string{
		"oldsha": commitFactsJSON("oldsha", 3, 1, false, mergedNode),
	}
	pullSummary := `{"id":10,"number":5,"state":"closed","user":{"id":1,"login":"alice"},"created_at":"2026-10-26T00:00:00Z","updated_at":"2026-10-26T12:00:00Z","closed_at":"2026-10-26T12:00:00Z","merged_at":"2026-10-26T12:00:00Z"}`
	pullDetail := `{"id":10,"number":5,"state":"closed","merge_commit_sha":"merge1","user":{"id":1,"login":"alice"},"created_at":"2026-10-26T00:00:00Z","updated_at":"2026-10-26T12:00:00Z","closed_at":"2026-10-26T12:00:00Z","merged_at":"2026-10-26T12:00:00Z","merged_by":{"id":2,"login":"bob"}}`
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		body := "[]"
		switch r.URL.Path {
		case "/repos/org/repo/compare/up:main...org:dev":
			body = `{"commits":[` + oldCommit + `]}`
		case "/repos/org/repo/pulls":
			body = `[` + pullSummary + `]`
		case "/repos/org/repo/pulls/5":
			body = pullDetail
		case "/graphql":
			body = graphQLCommitFacts(t, r, facts)
		}
		_, _ = fmt.Fprint(w, body)
	})
	window := testWindow(t)
	window.CommitsSince = mustTime(t, "2026-10-20T00:00:00Z")
	window.ForkCompare = &models.ForkCompare{Base: "up:main", Head: "org:dev"}
	var got []models.Contribution
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
		got = append(got, page.Events...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var refreshed bool
	for _, ev := range got {
		if ev.Kind == "commit" && ev.EventID == "99:commit:oldsha" {
			refreshed = ev.Metadata.IsInMergedPR
		}
	}
	if !refreshed {
		t.Fatalf("fork commit refresh skipped historical commit before CommitsSince: %+v", got)
	}
}
