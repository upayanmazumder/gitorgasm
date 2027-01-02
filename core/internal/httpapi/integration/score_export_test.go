package integration_test

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
)

func TestScoreCSVUsesSameQueryAndNeutralizesTextNotNumbers(t *testing.T) {
	h, alice, _, _, _ := newScoreFixture(t)
	h.exec(`INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,50,'sheet','=SUM(1,2)','closed');
		INSERT INTO organization_members(installation_id,github_user_id,login,role) VALUES(10,7,'alice','member');
		INSERT INTO team_memberships(installation_id,team_id,github_user_id,login,role) VALUES(10,50,7,'alice','member');
		INSERT INTO team_repositories(installation_id,team_id,repository_id) VALUES(10,50,10000);
		INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,source_scope)
		VALUES(10,10000,'unmerged',7,'alice','pr_close_no_merge',now()-interval '1 hour',false,'pull:5');
		UPDATE scoring_state SET generation=2 WHERE installation_id=10;`)
	if err := (&scoring.Worker{Pool: h.worker, Scorer: testScorer()}).Work(t.Context(), &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: 2}}); err != nil {
		t.Fatal(err)
	}
	var rules map[string]any
	if err := json.Unmarshal([]byte(presetRules(4)), &rules); err != nil {
		t.Fatal(err)
	}
	rules["prClosedNoMergePenalty"] = -2
	body, err := json.Marshal(map[string]any{"rules": rules})
	if err != nil {
		t.Fatal(err)
	}
	query := h.do("POST", "/v1/organizations/acme/scores/query", alice, body, map[string]string{"Origin": appOrigin})
	if query.Code != http.StatusOK {
		t.Fatalf("query=%d %s", query.Code, query.Body)
	}
	jsonBoards := decode[scoreBoard](t, query)
	if jsonBoards.Data[0].Score != 6 {
		t.Fatalf("custom rules fixture=%s", query.Body)
	}
	for _, view := range []string{"contributors", "repositories", "teams"} {
		t.Run(view, func(t *testing.T) {
			h := h.with(t)
			rec := h.do("POST", "/v1/organizations/acme/scores/export?view="+view, alice, body, map[string]string{"Origin": appOrigin})
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/csv; charset=utf-8" || rec.Header().Get("Content-Disposition") != `attachment; filename="gitorgasm-`+view+`.csv"` {
				t.Fatalf("export=%d headers=%v body=%s", rec.Code, rec.Header(), rec.Body)
			}
			records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			if len(records) != 2 || len(records[0]) != 14 || records[0][5] != "commits" || records[0][11] != "penalties" {
				t.Fatalf("CSV schema=%v", records)
			}
			row := records[1]
			if row[0] != "1" || row[4] != "6" || row[5] != "8" || row[11] != "-2" {
				t.Fatalf("CSV is not the same score breakdown=%v", row)
			}
			if view == "teams" {
				if row[1] != "sheet" || row[2] != "'=SUM(1,2)" || row[3] != "1" {
					t.Fatalf("unsafe team text/count=%v", row)
				}
			} else if row[3] != "" {
				t.Fatalf("non-team member count=%q", row[3])
			}
			if !strings.HasSuffix(rec.Body.String(), "\r\n") || strings.Count(rec.Body.String(), "\n") != strings.Count(rec.Body.String(), "\r\n") {
				t.Fatalf("CSV must use CRLF: %q", rec.Body.String())
			}
		})
	}
	for _, path := range []string{"/v1/organizations/globex/scores/export", "/v1/organizations/unknown/scores/export"} {
		if rec := h.do("POST", path, alice, []byte(`{}`), map[string]string{"Origin": appOrigin}); rec.Code != http.StatusNotFound {
			t.Fatalf("tenant export=%d %s", rec.Code, rec.Body)
		}
	}
	for query, byContract := range map[string]bool{"view=unknown": true, "view=": true, "view=teams&view=contributors": false, "extra=true": false} {
		if rec := h.sendInvalid(byContract)("POST", "/v1/organizations/acme/scores/export?"+query, alice, []byte(`{}`), map[string]string{"Origin": appOrigin}); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid export query=%d %s", rec.Code, rec.Body)
		}
	}
	h.exec(`UPDATE scoring_state SET generation=generation+1 WHERE installation_id=10`)
	if rec := h.do("POST", "/v1/organizations/acme/scores/export", alice, []byte(`{}`), map[string]string{"Origin": appOrigin}); rec.Code != http.StatusServiceUnavailable || decode[adminError](t, rec).Error.Code != "scores_pending" {
		t.Fatalf("pending export=%d %s", rec.Code, rec.Body)
	}
}

type exportReadCounter struct {
	io.Reader
	total *atomic.Int64
}

func (r exportReadCounter) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.total.Add(int64(n))
	return n, err
}

func TestScoreCSVReadSizeDoesNotGrowWithUnselectedBoard(t *testing.T) {
	h, session := teamIdentityFixture(t, `{"teamId":60,"rank":1,"teamSlug":"core","teamName":"Core","memberCount":1,"score":7}`)
	h.exec(`INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,60,'core','Core','closed')`)
	var readBytes atomic.Int64
	cfg := h.api.Config()
	cfg.ConnConfig.BuildFrontend = func(r io.Reader, w io.Writer) *pgproto3.Frontend {
		return pgproto3.NewFrontend(exportReadCounter{Reader: r, total: &readBytes}, w)
	}
	api, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	h.server.Pool = api
	h.srv = h.server.Handler()
	export := func() {
		t.Helper()
		rec := h.do(http.MethodPost, "/v1/organizations/acme/scores/export?view=teams", session, []byte(defaultBoardQuery), jsonHeaders())
		const want = "rank,identity,name,memberCount,score,commits,pullRequests,reviews,reviewComments,issues,comments,penalties,additions,deletions\r\n" +
			"1,core,Core,1,7,0,0,0,0,0,0,0,0,0\r\n"
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Fatalf("team export = %d %q, want %q", rec.Code, rec.Body, want)
		}
	}
	export() // Establish the connection and prepare statements before measuring.
	measure := func(label string) int64 {
		t.Helper()
		const runs = 5
		var start, end runtime.MemStats
		before := readBytes.Load()
		runtime.ReadMemStats(&start)
		for range runs {
			export()
		}
		runtime.ReadMemStats(&end)
		bytesRead := readBytes.Load() - before
		t.Logf("%s: %d PostgreSQL response bytes, %d allocated bytes and %d allocations per export",
			label, bytesRead/runs, (end.TotalAlloc-start.TotalAlloc)/runs, (end.Mallocs-start.Mallocs)/runs)
		return bytesRead
	}
	small := measure("empty contributor board")
	h.exec(`UPDATE score_snapshots SET result = jsonb_set(result, '{contributors}', (
		SELECT jsonb_agg(jsonb_build_object('rank', id, 'userId', id, 'userLogin', 'user-' || id, 'score', 1))
		FROM generate_series(1, 4000) AS id))
		WHERE installation_id=10 AND generation=1 AND query_key='default'`)
	if large := measure("4000 contributors"); large != small {
		t.Fatalf("PostgreSQL response bytes grew with the unselected board: %d -> %d", small, large)
	}
}

func TestScoreCSVExportsEverySelectedContributorBeyondOneThousand(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	h.exec(`INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,source_scope)
		SELECT 10,10000,'commit-'||id,id,'user-'||id,'commit','2026-10-01T12:00:00Z',false,'commits' FROM generate_series(1000,2000)id;
		INSERT INTO scoring_state(installation_id,generation,input_version,last_ingested_at,data_as_of) VALUES(10,1,3,'2026-10-02T00:00:00Z','2026-10-02T00:00:00Z');`)
	if err := (&scoring.Worker{Pool: h.worker, Scorer: testScorer()}).Work(t.Context(), &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: 1}}); err != nil {
		t.Fatal(err)
	}
	rec := h.do("POST", "/v1/organizations/acme/scores/export", session, []byte(`{}`), map[string]string{"Origin": appOrigin})
	if rec.Code != http.StatusOK {
		t.Fatalf("export=%d %s", rec.Code, rec.Body)
	}
	records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[int]bool, 1001)
	for _, row := range records[1:] {
		id, err := strconv.Atoi(row[1])
		if err != nil || id < 1000 || id > 2000 || seen[id] || row[4] != "1" {
			t.Fatalf("invalid/duplicate contributor row=%v err=%v", row, err)
		}
		seen[id] = true
	}
	if len(seen) != 1001 {
		t.Fatalf("CSV silently truncated selected contributors: %d", len(seen))
	}
}
