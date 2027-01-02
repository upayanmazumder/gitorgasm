package publicreport_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/publicreport"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

const publicToken = "public-token"

var reportNow = time.Date(2026, time.December, 5, 12, 0, 0, 0, time.UTC)

func shaOf(c byte) string { return strings.Repeat(string(c), 40) }

// publicGitHub serves org "acme" with one collectable repository, one fork, and one stale repository.
// Requests for "ghost" answer 404.
func publicGitHub(t *testing.T) *github.Client {
	t.Helper()
	commits := fmt.Sprintf(`[{"sha":%q,"author":{"id":1,"login":"alice"},"commit":{"committer":{"date":"2026-12-01T00:00:00Z"}}},`+
		`{"sha":%q,"author":{"id":2,"login":"bob"},"commit":{"committer":{"date":"2026-12-02T00:00:00Z"}}}]`, shaOf('a'), shaOf('b'))
	repos := `[
		{"id":11,"name":"web","full_name":"acme/web","private":false,"fork":false,"archived":false,"language":"Go","stargazers_count":7,"description":"site","pushed_at":"2026-12-04T00:00:00Z"},
		{"id":12,"name":"forked","full_name":"acme/forked","private":false,"fork":true,"archived":false,"language":null,"stargazers_count":0,"description":null,"pushed_at":"2026-12-03T00:00:00Z"},
		{"id":13,"name":"old","full_name":"acme/old","private":false,"fork":false,"archived":false,"language":null,"stargazers_count":1,"description":null,"pushed_at":"2026-01-01T00:00:00Z"}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+publicToken {
			t.Errorf("request %s without the public token", r.URL)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body := "[]"
		switch r.URL.Path {
		case "/orgs/acme":
			body = `{"id":100,"login":"Acme","public_repos":3}`
		case "/orgs/acme/repos":
			if q := r.URL.Query(); q.Get("type") != "public" || q.Get("sort") != "pushed" || q.Get("direction") != "desc" {
				t.Errorf("repository listing query = %s", r.URL.RawQuery)
			}
			body = repos
		case "/orgs/acme/public_members":
			body = `[{"id":1},{"id":2}]`
		case "/repos/acme/web/commits":
			body = commits
		case "/graphql":
			body = commitFacts(t, r)
		case "/repos/acme/web/pulls", "/repos/acme/web/issues", "/repos/acme/web/issues/comments", "/repos/acme/web/pulls/comments":
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
			return
		}
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return github.New(&config.GitHub{APIBaseURL: srv.URL, RequestTimeout: 5 * time.Second})
}

// commitFacts answers every requested SHA with two added lines and no associated pull requests.
func commitFacts(t *testing.T, r *http.Request) string {
	t.Helper()
	var body struct {
		Variables map[string]any `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	var nodes []string
	for i := 0; ; i++ {
		sha, ok := body.Variables[fmt.Sprintf("c%d", i)].(string)
		if !ok {
			break
		}
		nodes = append(nodes, fmt.Sprintf(`"c%d":{"oid":%q,"additions":2,"deletions":1,"associatedPullRequests":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`, i, sha))
	}
	return `{"data":{"repository":{` + strings.Join(nodes, ",") + `}}}`
}

func newWorker(t *testing.T, token string) (*publicreport.Worker, *pgxpool.Pool) {
	t.Helper()
	owner := testdb.New(t)
	return &publicreport.Worker{
		Pool: testdb.Worker(t, owner), GitHub: publicGitHub(t), Token: token,
		Scorer: scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute), Now: func() time.Time { return reportNow },
	}, owner
}

func TestWorkerStoresPublicReportWithoutTeams(t *testing.T) {
	w, owner := newWorker(t, publicToken)
	ctx := t.Context()
	if _, err := publicreports.Request(ctx, owner, "acme", "acme"); err != nil {
		t.Fatal(err)
	}
	if err := w.Work(ctx, &river.Job[queue.CollectPublicReport]{Args: queue.CollectPublicReport{Login: "acme"}}); err != nil {
		t.Fatal(err)
	}
	report, err := publicreports.Get(ctx, owner, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != publicreports.StatusReady || report.Login != "Acme" || !report.HasData() ||
		report.DataAsOf == nil || !report.DataAsOf.Equal(reportNow) ||
		report.PeriodStart == nil || !report.PeriodStart.Equal(reportNow.Add(-30*24*time.Hour)) {
		t.Fatalf("report = %+v", report)
	}
	var overview struct {
		RepositoryCount     int              `json:"repository_count"`
		RepositoriesScanned int              `json:"repositories_scanned"`
		MemberCount         int              `json:"member_count"`
		MemberCountCapped   bool             `json:"member_count_capped"`
		ActiveContributors  int              `json:"active_contributors"`
		Counts              map[string]int64 `json:"counts"`
		TopContributors     []struct {
			UserID     int64  `json:"user_id"`
			UserLogin  string `json:"user_login"`
			EventCount int64  `json:"event_count"`
		} `json:"top_contributors"`
	}
	if err := json.Unmarshal(report.Overview, &overview); err != nil {
		t.Fatal(err)
	}
	if overview.RepositoryCount != 3 || overview.RepositoriesScanned != 1 || overview.MemberCount != 2 || overview.MemberCountCapped ||
		overview.ActiveContributors != 2 || overview.Counts["commit"] != 2 || overview.Counts["review"] != 0 || len(overview.Counts) != 9 ||
		len(overview.TopContributors) != 2 || overview.TopContributors[0].UserID != 1 || overview.TopContributors[0].UserLogin != "alice" {
		t.Fatalf("overview = %s", report.Overview)
	}

	var boards struct {
		Contributors []struct {
			UserLogin string `json:"userLogin"`
		} `json:"contributors"`
		Repositories []struct {
			RepoName string `json:"repoName"`
		} `json:"repositories"`
		Teams []json.RawMessage `json:"teams"`
	}
	var raw, listed json.RawMessage
	if err := owner.QueryRow(ctx, `SELECT scoreboards, repositories FROM public_reports WHERE login_key = 'acme'`).Scan(&raw, &listed); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &boards); err != nil {
		t.Fatal(err)
	}
	var logins []string
	for _, c := range boards.Contributors {
		logins = append(logins, c.UserLogin)
	}
	slices.Sort(logins)
	if !slices.Equal(logins, []string{"alice", "bob"}) || len(boards.Repositories) != 1 || boards.Repositories[0].RepoName != "acme/web" ||
		boards.Teams == nil || len(boards.Teams) != 0 {
		t.Fatalf("scoreboards = %s", raw)
	}
	var docs []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(listed, &docs); err != nil || len(docs) != 3 {
		t.Fatalf("repositories = %s (%v)", listed, err)
	}
	rows, total, err := publicreports.ListRepositories(ctx, owner, "acme", "", "stars", true, "source", 0, 10)
	if err != nil || total != 2 || !strings.Contains(string(rows), `"acme/web"`) || strings.Contains(string(rows), `"acme/forked"`) {
		t.Fatalf("source repositories = %s total=%d err=%v", rows, total, err)
	}
}

func TestWorkerFailsMissingOrganizationAndDisabledToken(t *testing.T) {
	w, owner := newWorker(t, publicToken)
	ctx := t.Context()
	if _, err := publicreports.Request(ctx, owner, "ghost", "ghost"); err != nil {
		t.Fatal(err)
	}
	err := w.Work(ctx, &river.Job[queue.CollectPublicReport]{Args: queue.CollectPublicReport{Login: "ghost"}})
	var cancel *rivertype.JobCancelError
	if !errors.As(err, &cancel) {
		t.Fatalf("missing organization error = %v, want job cancel", err)
	}
	assertFailed(t, owner, "ghost", "organization_not_found")

	w.Token = ""
	if _, err := publicreports.Request(ctx, owner, "acme", "acme"); err != nil {
		t.Fatal(err)
	}
	err = w.Work(ctx, &river.Job[queue.CollectPublicReport]{Args: queue.CollectPublicReport{Login: "acme"}})
	if !errors.As(err, &cancel) {
		t.Fatalf("disabled error = %v, want job cancel", err)
	}
	assertFailed(t, owner, "acme", "public_reports_disabled")
}

func TestWorkerCancelsPublicReportOnScorerSizeError(t *testing.T) {
	w, owner := newWorker(t, publicToken)
	ctx := t.Context()
	if _, err := publicreports.Request(ctx, owner, "acme", "acme"); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "score")
	script := fmt.Sprintf("#!/bin/sh\nexec %q --max-input-bytes=10\n", os.Getenv("SCORING_BIN"))
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	w.Scorer = scorer.New(bin, 1, time.Second)
	job := &river.Job[queue.CollectPublicReport]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 8},
		Args:   queue.CollectPublicReport{Login: "acme"},
	}
	err := w.Work(ctx, job)
	if _, ok := errors.AsType[*rivertype.JobCancelError](err); !ok || !strings.Contains(err.Error(), "input exceeds 10 bytes") {
		t.Fatalf("oversized public report = %v, want cancellation with the size limit", err)
	}
	assertFailed(t, owner, "acme", "collection_failed")
}

func assertFailed(t *testing.T, owner *pgxpool.Pool, key, code string) {
	t.Helper()
	report, err := publicreports.Get(t.Context(), owner, key)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != publicreports.StatusFailed || report.ErrorCode == nil || *report.ErrorCode != code {
		t.Fatalf("%s report = %+v", key, report)
	}
}
