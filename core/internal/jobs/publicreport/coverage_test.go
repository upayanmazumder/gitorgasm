package publicreport_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/publicreport"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

var windowStart = reportNow.Add(-30 * 24 * time.Hour)

// endlessPages answers an empty page that always links to a further one, like a long history.
func endlessPages(w http.ResponseWriter, r *http.Request, base string) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	q := r.URL.Query()
	q.Set("page", strconv.Itoa(page+1))
	w.Header().Set("Link", fmt.Sprintf(`<%s%s?%s>; rel="next"`, base, r.URL.Path, q.Encode()))
	_, _ = fmt.Fprint(w, "[]")
}

// singleRepositoryGitHub serves org "acme" with one active repository "web"; repo answers its paths first.
func singleRepositoryGitHub(t *testing.T, repo func(w http.ResponseWriter, r *http.Request, base string) bool) *github.Client {
	t.Helper()
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if repo(w, r, base) {
			return
		}
		body := "[]"
		switch r.URL.Path {
		case "/orgs/acme":
			body = `{"id":100,"login":"acme","public_repos":1}`
		case "/orgs/acme/repos":
			body = `[{"id":11,"name":"web","full_name":"acme/web","private":false,"fork":false,"archived":false,"language":"Go","stargazers_count":1,"description":null,"pushed_at":"2026-12-04T00:00:00Z"}]`
		case "/orgs/acme/public_members", "/repos/acme/web/commits", "/repos/acme/web/pulls", "/repos/acme/web/issues",
			"/repos/acme/web/issues/comments", "/repos/acme/web/pulls/comments":
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
			return
		}
		_, _ = fmt.Fprint(w, body)
	}))
	base = srv.URL
	t.Cleanup(srv.Close)
	return github.New(&config.GitHub{APIBaseURL: srv.URL, RequestTimeout: 5 * time.Second})
}

type coverageOverview struct {
	RepositoriesScanned *int             `json:"repositories_scanned"`
	RepositoriesPartial *int             `json:"repositories_partially_scanned"`
	Counts              map[string]int64 `json:"counts"`
}

// runReport builds the acme report with client and returns its overview and score boards.
func runReport(t *testing.T, client *github.Client) (coverageOverview, json.RawMessage) {
	t.Helper()
	owner := testdb.New(t)
	w := &publicreport.Worker{
		Pool: testdb.Worker(t, owner), GitHub: client, Token: publicToken,
		Scorer: scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute), Now: func() time.Time { return reportNow },
	}
	if _, err := publicreports.Request(t.Context(), owner, "acme", "acme"); err != nil {
		t.Fatal(err)
	}
	if err := w.Work(t.Context(), &river.Job[queue.CollectPublicReport]{Args: queue.CollectPublicReport{Login: "acme"}}); err != nil {
		t.Fatal(err)
	}
	var raw, boards json.RawMessage
	if err := owner.QueryRow(t.Context(), `SELECT overview, scoreboards FROM public_reports WHERE login_key = 'acme'`).Scan(&raw, &boards); err != nil {
		t.Fatal(err)
	}
	var overview coverageOverview
	if err := json.Unmarshal(raw, &overview); err != nil {
		t.Fatal(err)
	}
	return overview, boards
}

func TestReportCommitRefreshStaysInsideTheWindow(t *testing.T) {
	var mu sync.Mutex
	var early []string
	client := singleRepositoryGitHub(t, func(w http.ResponseWriter, r *http.Request, base string) bool {
		switch r.URL.Path {
		case "/repos/acme/web/commits":
			since, err := time.Parse(time.RFC3339, r.URL.Query().Get("since"))
			if err != nil || since.Before(windowStart.Add(-time.Minute)) {
				mu.Lock()
				early = append(early, r.URL.Query().Get("since"))
				mu.Unlock()
				endlessPages(w, r, base)
				return true
			}
		case "/repos/acme/web/pulls":
			_, _ = fmt.Fprint(w, `[{"id":70,"number":7,"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-02T00:00:00Z","state":"closed"}]`)
			return true
		case "/repos/acme/web/pulls/7":
			_, _ = fmt.Fprint(w, `{"id":70,"number":7,"user":{"id":1,"login":"alice"},"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-02T00:00:00Z",`+
				`"closed_at":"2026-12-02T00:00:00Z","merged_at":"2026-12-02T00:00:00Z","merge_commit_sha":"`+shaOf('m')+`","state":"closed"}`)
			return true
		case "/repos/acme/web/issues":
			_, _ = fmt.Fprint(w, `[{"id":30,"number":3,"created_at":"2026-12-03T00:00:00Z","updated_at":"2026-12-03T00:00:00Z","state":"open"}]`)
			return true
		case "/repos/acme/web/issues/3":
			_, _ = fmt.Fprint(w, `{"id":30,"number":3,"user":{"id":2,"login":"bob"},"created_at":"2026-12-03T00:00:00Z","updated_at":"2026-12-03T00:00:00Z","state":"open"}`)
			return true
		case "/repos/acme/web/pulls/7/reviews", "/repos/acme/web/issues/7/timeline", "/repos/acme/web/issues/3/timeline":
			_, _ = fmt.Fprint(w, "[]")
			return true
		}
		return false
	})
	overview, _ := runReport(t, client)
	mu.Lock()
	defer mu.Unlock()
	if len(early) != 0 {
		t.Fatalf("commit requests before the report window: since=%v", early[0])
	}
	if overview.RepositoriesScanned == nil || *overview.RepositoriesScanned != 1 || overview.Counts["pr_merge"] != 1 || overview.Counts["issue_open"] != 1 {
		t.Fatalf("overview = %+v counts=%v, want the repository read in full with its merge and its issue", overview, overview.Counts)
	}
}

func TestReportCountsAPartlyReadRepositorySeparately(t *testing.T) {
	client := singleRepositoryGitHub(t, func(w http.ResponseWriter, r *http.Request, base string) bool {
		switch r.URL.Path {
		case "/repos/acme/web/pulls":
			if r.URL.Query().Get("page") == "" {
				w.Header().Set("Link", fmt.Sprintf(`<%s/repos/acme/web/pulls?page=1>; rel="next"`, base))
				_, _ = fmt.Fprint(w, `[{"id":10,"number":1,"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z","state":"open"}]`)
				return true
			}
			// The listing never ends, so the repository spends its request allowance.
			endlessPages(w, r, base)
			return true
		case "/repos/acme/web/pulls/1":
			_, _ = fmt.Fprint(w, `{"id":10,"number":1,"user":{"id":1,"login":"alice"},"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z","state":"open"}`)
			return true
		case "/repos/acme/web/pulls/1/reviews", "/repos/acme/web/issues/1/timeline":
			_, _ = fmt.Fprint(w, "[]")
			return true
		}
		return false
	})
	overview, raw := runReport(t, client)
	if overview.RepositoriesScanned == nil || *overview.RepositoriesScanned != 0 || overview.RepositoriesPartial == nil || *overview.RepositoriesPartial != 1 ||
		overview.Counts["pr_open"] != 1 {
		t.Fatalf("overview = %+v counts=%v, want zero read in full and one partly read with its pull request", overview, overview.Counts)
	}
	var boards struct {
		Contributors []struct {
			UserLogin string  `json:"userLogin"`
			Score     float64 `json:"score"`
		} `json:"contributors"`
		Repositories []struct {
			RepoName string  `json:"repoName"`
			Score    float64 `json:"score"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal(raw, &boards); err != nil {
		t.Fatal(err)
	}
	if len(boards.Contributors) != 1 || boards.Contributors[0].UserLogin != "alice" || boards.Contributors[0].Score != 4 ||
		len(boards.Repositories) != 1 || boards.Repositories[0].RepoName != "acme/web" || boards.Repositories[0].Score != 4 {
		t.Fatalf("scoreboards = %s, want alice and acme/web at 4", raw)
	}
}
