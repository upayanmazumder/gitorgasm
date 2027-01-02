package contributions

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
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

// forkCommitJSON is a list or compare entry committed at the given time.
func forkCommitJSON(sha, at string) string {
	return fmt.Sprintf(`{"sha":%q,"author":{"id":1,"login":"alice"},"commit":{"committer":{"date":%q}}}`, sha, at)
}

func TestForkCompareRefusalKeepsCommitsAndCollectsTheRest(t *testing.T) {
	for _, answer := range []string{"403", "404", "422", "{}", `{"commits":null}`} {
		t.Run(answer, func(t *testing.T) {
			facts := map[string]string{}
			var first []string
			for i := range comparePageSize {
				sha := fmt.Sprintf("c%03d", i)
				first = append(first, forkCommitJSON(sha, "2026-10-26T01:00:00Z"))
				facts[sha] = commitFactsJSON(sha, 1, 0, false)
			}
			var issuesRead bool
			var pullLists int
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/pulls":
					// A merged pull request refreshes the commits after the pull requests, which must not list them again.
					if pullLists++; pullLists > 1 {
						t.Errorf("compare %s: pull requests listed %d times", answer, pullLists)
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					_, _ = fmt.Fprint(w, `[`+mergedPullSummary+`]`)
				case "/repos/org/repo/pulls/5":
					_, _ = fmt.Fprint(w, mergedPullDetail)
				case "/repos/org/repo/compare/up:main...org:dev":
					if r.URL.Query().Get("page") == "1" {
						_, _ = fmt.Fprint(w, `{"commits":[`+strings.Join(first, ",")+`]}`)
						return
					}
					if status, err := strconv.Atoi(answer); err == nil {
						w.WriteHeader(status)
						_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
						return
					}
					_, _ = fmt.Fprint(w, answer)
				case "/graphql":
					_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, facts))
				case "/repos/org/repo/issues":
					issuesRead = true
					_, _ = fmt.Fprint(w, "[]")
				default:
					_, _ = fmt.Fprint(w, "[]")
				}
			})
			window := testWindow(t)
			window.ForkCompare = &models.ForkCompare{Base: "up:main", Head: "org:dev"}
			var kept []string
			var last models.ContributionCursor
			err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
				kept = append(kept, page.KeptScopes...)
				last = page.Next
				return nil
			})
			if err != nil {
				t.Fatalf("compare %s = %v, want the pass to go on", answer, err)
			}
			// The refresh after the merged pull request keeps the commits a second time.
			if strings.Join(kept, ",") != "commits,commits" || last.Phase != models.PhaseDone || !issuesRead {
				t.Fatalf("compare %s: kept = %v, last = %+v, issues read = %t", answer, kept, last, issuesRead)
			}
		})
	}
}

const (
	mergedPullSummary = `{"id":10,"number":5,"state":"closed","user":{"id":1,"login":"alice"},"created_at":"2026-10-26T00:00:00Z","updated_at":"2026-10-26T12:00:00Z","closed_at":"2026-10-26T12:00:00Z","merged_at":"2026-10-26T12:00:00Z"}`
	mergedPullDetail  = `{"id":10,"number":5,"state":"closed","user":{"id":1,"login":"alice"},"base":{"ref":"dev","repo":{"id":99}},"created_at":"2026-10-26T00:00:00Z","updated_at":"2026-10-26T12:00:00Z","closed_at":"2026-10-26T12:00:00Z","merged_at":"2026-10-26T12:00:00Z","merged_by":{"id":2,"login":"bob"}}`
)

// A merged pull request's source refreshes the fork's commits; a refused comparison keeps them and still publishes
// the pull request itself.
func TestPullSourceForkCompareRefusalPublishesThePull(t *testing.T) {
	for _, answer := range []string{"403", "404", "422", "{}", `{"commits":null}`} {
		t.Run(answer, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/repos/org/repo/pulls/5":
					_, _ = fmt.Fprint(w, mergedPullDetail)
				case strings.Contains(r.URL.Path, "/compare/"):
					if status, err := strconv.Atoi(answer); err == nil {
						w.WriteHeader(status)
						_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
						return
					}
					_, _ = fmt.Fprint(w, answer)
				default:
					_, _ = fmt.Fprint(w, "[]")
				}
			})
			window := testWindow(t)
			window.ForkCompare = &models.ForkCompare{Base: "up:main", Head: "org:dev"}
			var kept, completed, kinds []string
			var last models.ContributionCursor
			err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, "pull:5", Options{},
				func(page models.ContributionPage) error {
					kept, completed = append(kept, page.KeptScopes...), append(completed, page.CompletedScopes...)
					for _, e := range page.Events {
						kinds = append(kinds, e.Kind)
					}
					last = page.Next
					return nil
				})
			if err != nil {
				t.Fatalf("compare %s: pull source = %v, want it published", answer, err)
			}
			slices.Sort(kinds)
			if strings.Join(kept, ",") != "commits" || !slices.Contains(completed, "pull:5") || last.Phase != models.PhaseDone ||
				strings.Join(kinds, ",") != "pr_merge,pr_open" {
				t.Fatalf("compare %s: kept = %v, completed = %v, events = %v, last = %+v", answer, kept, completed, kinds, last)
			}
		})
	}
}

func TestSourceForkCompareRefusalFails(t *testing.T) {
	for body, valid := range map[string]bool{`{}`: false, `{"commits":null}`: false, `{"commits":[]}`: true, "404": false, "422": false} {
		c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "/compare/") {
				if status, err := strconv.Atoi(body); err == nil {
					w.WriteHeader(status)
					_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
					return
				}
				_, _ = fmt.Fprint(w, body)
				return
			}
			_, _ = fmt.Fprint(w, "[]")
		})
		window := testWindow(t)
		window.ForkCompare = &models.ForkCompare{Base: "up:main", Head: "org:dev"}
		var kept []string
		err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, "commits", Options{},
			func(page models.ContributionPage) error { kept = append(kept, page.KeptScopes...); return nil })
		if (err == nil) != valid || len(kept) != 0 {
			t.Fatalf("source compare %s: err = %v, kept = %v, want accepted %t", body, err, kept, valid)
		}
		if body[0] == '{' && !valid && !errors.Is(err, github.ErrNullPage) {
			t.Fatalf("source compare %s: err = %v, want a null page", body, err)
		}
	}
}

func TestForkCommitListingRestartsWhenListingChanges(t *testing.T) {
	compareCheckpoint := models.ContributionCursor{Phase: models.PhaseCommits, Next: "/repos/org/repo/compare/old:trunk...org:dev?per_page=100&page=2",
		NestedState: []byte(`{"parent":{"commits":[{"sha":"old"}],"next":"/repos/org/repo/compare/old:trunk...org:dev?per_page=100&page=3"}}`)}
	// A previous release listed the whole branch of a fork whose parent it could not compare.
	listCheckpoint := models.ContributionCursor{Phase: models.PhaseCommits, Next: "/repositories/99/commits?per_page=100&since=x&page=2",
		NestedState: []byte(`{"parent":{"commits":[{"sha":"old"}],"next":"/repositories/99/commits?per_page=100&since=x&page=3"}}`)}
	own := &models.ForkOwnCommits{ParentOwner: "up", Branch: "dev"}
	compare := &models.ForkCompare{Base: "up:main", Head: "org:dev"}
	for name, tc := range map[string]struct {
		from    models.ContributionCursor
		compare *models.ForkCompare
		own     *models.ForkOwnCommits
		want    string
	}{
		"moved parent":         {compareCheckpoint, compare, nil, "/repos/org/repo/compare/up:main...org:dev?sha="},
		"hidden fork":          {compareCheckpoint, nil, nil, "/repos/org/repo/commits?sha="},
		"unreadable parent":    {compareCheckpoint, nil, own, "/repos/org/repo/commits?sha=dev"},
		"earlier list listing": {listCheckpoint, nil, own, "/repos/org/repo/commits?sha=dev"},
		"readable again":       {models.ContributionCursor{Phase: models.PhaseCommits, Next: "/repos/org/repo/commits?per_page=100&sha=dev&page=2", NestedState: []byte(`{"parent":{"commits":[{"sha":"old"}],"next":"/repos/org/repo/commits?per_page=100&sha=dev&page=3"}}`)}, compare, nil, "/repos/org/repo/compare/up:main...org:dev?sha="},
	} {
		t.Run(name, func(t *testing.T) {
			var requests []string
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.URL.Path+"?sha="+r.URL.Query().Get("sha"))
				if strings.Contains(r.URL.Path, "/compare/") {
					_, _ = fmt.Fprint(w, `{"commits":[]}`)
					return
				}
				_, _ = fmt.Fprint(w, "[]")
			})
			window := testWindow(t)
			window.ForkCompare, window.ForkOwnCommits = tc.compare, tc.own
			var pages []models.ContributionPage
			err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, tc.from, Options{}, func(page models.ContributionPage) error {
				pages = append(pages, page)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(pages) == 0 || !pages[0].ResetCommits || pages[0].Next.Next != "" || strings.Contains(string(pages[0].Next.NestedState), "old") {
				t.Fatalf("stale listing was not restarted: %+v", pages)
			}
			if len(requests) == 0 || requests[0] != tc.want || strings.Contains(strings.Join(requests, ","), "old:trunk") {
				t.Fatalf("requests = %v, want a fresh listing from %s", requests, tc.want)
			}
		})
	}
}

func TestForkOwnCommitListingResumesItsOwnCheckpoint(t *testing.T) {
	from := models.ContributionCursor{Phase: models.PhaseCommits, Next: "/repositories/99/commits?per_page=100&sha=dev&page=2"}
	var requests []string
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		_, _ = fmt.Fprint(w, "[]")
	})
	window := testWindow(t)
	window.ForkOwnCommits = &models.ForkOwnCommits{ParentOwner: "up", Branch: "dev"}
	var reset bool
	if err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, from, Options{}, func(page models.ContributionPage) error {
		reset = reset || page.ResetCommits
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if reset || len(requests) == 0 || requests[0] != "/repositories/99/commits" {
		t.Fatalf("own listing checkpoint: reset = %t, requests = %v", reset, requests)
	}
}

// ownPullJSON is a GraphQL associated pull request node.
func ownPullJSON(number int, mergedAt string, baseID int, baseRef string, cross bool, headOwner string) string {
	merged, owner := "null", "null"
	if mergedAt != "" {
		merged = strconv.Quote(mergedAt)
	}
	if headOwner != "" {
		owner = fmt.Sprintf(`{"login":%q}`, headOwner)
	}
	return fmt.Sprintf(`{"number":%d,"mergedAt":%s,"baseRepository":{"databaseId":%d},"baseRefName":%q,"isCrossRepository":%t,"headRepositoryOwner":%s}`,
		number, merged, baseID, baseRef, cross, owner)
}

func TestForkOwnCommitsCountOnlyTheForksMergedPullRequests(t *testing.T) {
	const merged = "2026-10-26T06:00:00Z"
	at := "2026-10-26T01:00:00Z"
	// Each commit's associated pull requests; only the "count" commits came in through the fork's own pull requests.
	pulls := map[string][]string{
		"count-own":       {ownPullJSON(1, merged, 99, "dev", false, "org")},
		"count-outside":   {ownPullJSON(2, merged, 99, "dev", true, "carol")},
		"count-second":    {ownPullJSON(3, "", 99, "dev", false, "org"), ownPullJSON(4, merged, 99, "dev", false, "org")},
		"direct-push":     nil,
		"parent-owner":    {ownPullJSON(5, merged, 99, "dev", true, "UP")},
		"unknown-owner":   {ownPullJSON(6, merged, 99, "dev", true, "")},
		"parent-base":     {ownPullJSON(7, merged, 500, "dev", true, "carol")},
		"other-branch":    {ownPullJSON(8, merged, 99, "feature", false, "org")},
		"open-pull":       {ownPullJSON(9, "", 99, "dev", false, "org")},
		"merged-too-late": {ownPullJSON(10, "2026-10-27T06:00:00Z", 99, "dev", false, "org")},
	}
	facts := map[string]string{}
	var list []string
	for sha, nodes := range pulls {
		list = append(list, forkCommitJSON(sha, at))
		facts[sha] = commitFactsJSON(sha, 1, 0, false, nodes...)
	}
	// Commits before the fork existed are outside the listing's since, which the window already starts at the fork's creation.
	list = append(list, forkCommitJSON("before-fork", "2026-10-25T23:00:00Z"))
	var listed string
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			listed = r.URL.RawQuery
			_, _ = fmt.Fprint(w, "["+strings.Join(list, ",")+"]")
		case "/graphql":
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, facts))
		default:
			if strings.Contains(r.URL.Path, "/compare/") {
				t.Error("a fork with an unreadable parent was compared")
			}
			_, _ = fmt.Fprint(w, "[]")
		}
	})
	window := testWindow(t)
	window.ForkOwnCommits = &models.ForkOwnCommits{ParentOwner: "up", Branch: "dev"}
	var got []string
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
		for _, e := range page.Events {
			if e.Kind == "commit" {
				got = append(got, strings.TrimPrefix(e.EventID, "99:commit:"))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if strings.Join(got, ",") != "count-outside,count-own,count-second" {
		t.Fatalf("counted commits = %v", got)
	}
	if q, _ := url.ParseQuery(listed); q.Get("sha") != "dev" || q.Get("since") != sinceParam(window.CommitsSince) {
		t.Fatalf("listing query = %s", listed)
	}
}

func TestForkOwnCommitsRESTAssociations(t *testing.T) {
	const merged = "2026-10-26T06:00:00Z"
	rest := func(id int, mergedAt string, baseID int, baseRef string, headID int, label string) string {
		m, head := "null", "null"
		if mergedAt != "" {
			m = strconv.Quote(mergedAt)
		}
		if headID != 0 {
			head = fmt.Sprintf(`{"id":%d}`, headID)
		}
		return fmt.Sprintf(`{"id":%d,"number":%d,"merged_at":%s,"base":{"ref":%q,"repo":{"id":%d}},"head":{"label":%q,"repo":%s}}`,
			id+1000, id, m, baseRef, baseID, label, head)
	}
	associations := map[string][]string{
		"count-own":     {rest(1, merged, 99, "dev", 99, "org:topic")},
		"count-outside": {rest(2, merged, 99, "dev", 700, "carol:topic")},
		"parent-owner":  {rest(3, merged, 99, "dev", 500, "up:main")},
		"deleted-head":  {rest(4, merged, 99, "dev", 0, "carol:topic")},
		"parent-base":   {rest(5, merged, 500, "dev", 700, "carol:topic")},
		"own-after-any": {rest(6, merged, 99, "dev", 99, "org:topic")},
	}
	facts := map[string]string{}
	var list []string
	for sha := range associations {
		list = append(list, forkCommitJSON(sha, "2026-10-26T01:00:00Z"))
		// An association list that continues makes the commit read its associations with REST.
		facts[sha] = commitFactsJSON(sha, 1, 0, true)
	}
	// A merged pull request into another branch does not decide a fork's own commit, so the REST list still runs.
	facts["own-after-any"] = commitFactsJSON("own-after-any", 1, 0, true, ownPullJSON(8, merged, 99, "feature", false, "org"))
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+strings.Join(list, ",")+"]")
		case r.URL.Path == "/graphql":
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, facts))
		case strings.HasPrefix(r.URL.Path, "/repos/org/repo/commits/") && strings.HasSuffix(r.URL.Path, "/pulls"):
			sha := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/repos/org/repo/commits/"), "/pulls")
			_, _ = fmt.Fprint(w, "["+strings.Join(associations[sha], ",")+"]")
		default:
			_, _ = fmt.Fprint(w, "[]")
		}
	})
	window := testWindow(t)
	window.ForkOwnCommits = &models.ForkOwnCommits{ParentOwner: "up", Branch: "dev"}
	var got []string
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
		for _, e := range page.Events {
			if e.Kind == "commit" {
				got = append(got, strings.TrimPrefix(e.EventID, "99:commit:"))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if strings.Join(got, ",") != "count-outside,count-own,own-after-any" {
		t.Fatalf("counted commits = %v", got)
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

// A pull request side that GitHub refuses to show reads as null and never counts; the rest of the query stands.
// Only a fork that counts its own pull requests asks for those sides at all.
func TestForkOwnCommitsHiddenPullSide(t *testing.T) {
	const merged = "2026-10-26T06:00:00Z"
	var queries []string
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+forkCommitJSON("own", "2026-10-26T01:00:00Z")+","+forkCommitJSON("hidden", "2026-10-26T01:00:00Z")+"]")
		case "/graphql":
			var body struct {
				Query string `json:"query"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			queries = append(queries, body.Query)
			hidden := ownPullJSON(2, merged, 99, "dev", true, "")
			_, _ = fmt.Fprintf(w, `{"data":{"repository":{"c0":%s,"c1":%s}},"errors":[{"type":"FORBIDDEN","path":["repository","c1","associatedPullRequests","nodes",0,"headRepositoryOwner"],"message":"hidden"}]}`,
				commitFactsJSON("own", 1, 0, false, ownPullJSON(1, merged, 99, "dev", false, "org")), commitFactsJSON("hidden", 1, 0, false, hidden))
		default:
			_, _ = fmt.Fprint(w, "[]")
		}
	})
	window := testWindow(t)
	window.ForkOwnCommits = &models.ForkOwnCommits{ParentOwner: "up", Branch: "dev"}
	var got []string
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
		for _, e := range page.Events {
			if e.Kind == "commit" {
				got = append(got, strings.TrimPrefix(e.EventID, "99:commit:"))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "own" || len(queries) != 1 || !strings.Contains(queries[0], "headRepositoryOwner") {
		t.Fatalf("counted commits = %v, queries = %v", got, queries)
	}
	if q := commitFactsQuery(1, false); strings.Contains(q, "baseRepository") || strings.Contains(q, "headRepositoryOwner") {
		t.Fatalf("a repository that counts every merged commit asks for pull request sides: %s", q)
	}
}
