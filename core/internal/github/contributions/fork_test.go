package contributions

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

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

func TestForkCompareMissingParentRecordsNoCommits(t *testing.T) {
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/compare/") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
			return
		}
		_, _ = fmt.Fprint(w, "[]")
	})
	window := testWindow(t)
	window.ForkCompare = &models.ForkCompare{Base: "up:main", Head: "org:dev"}
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, Options{}, func(models.ContributionPage) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
}

func TestHistoryFloorStaysInsideWindow(t *testing.T) {
	window := testWindow(t)
	window.HistoryFloor = window.Until.Add(time.Hour)
	if got := historyFloor(window); !got.Equal(window.Until.Add(-time.Second)) {
		t.Fatalf("floor = %s", got)
	}
}
