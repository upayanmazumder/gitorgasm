package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
)

const visitor = "203.0.113.20"

// holdReportLock takes the admission lock of one login, as a concurrent request would hold it.
func holdReportLock(t *testing.T, h *harness, loginKey string) pgx.Tx {
	t.Helper()
	tx, err := h.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) })
	if _, err := tx.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:public_report:' || $1::text, 0))`, loginKey); err != nil {
		t.Fatal(err)
	}
	return tx
}

// postReports sends n report requests at once and returns their recorders once all have answered.
func postReports(h *harness, login string, n int, settled *atomic.Int32) <-chan *httptest.ResponseRecorder {
	out := make(chan *httptest.ResponseRecorder, n)
	for range n {
		go func() {
			req := httptest.NewRequest(http.MethodPost, "/v1/public/organizations/"+login+"/report", nil)
			req.Header.Set("Origin", appOrigin)
			req.Header.Set("X-Forwarded-For", visitor)
			rec := httptest.NewRecorder()
			h.srv.ServeHTTP(rec, req)
			settled.Add(1)
			out <- rec
		}()
	}
	return out
}

// waitForRequests waits until every request either answered or waits on a lock in this database.
func waitForRequests(t *testing.T, h *harness, n int, settled *atomic.Int32) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		// Row and transaction locks carry no database in pg_locks, so the session names it.
		if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
			WHERE NOT l.granted AND a.datname = current_database()`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting+int(settled.Load()) >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d requests waiting, %d answered", waiting, n, settled.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func reportJobs(t *testing.T, h *harness, login string) int {
	t.Helper()
	var jobs int
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind='collect_public_report' AND args->>'login'=$1`, login).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	return jobs
}

func TestPublicReportConcurrentRequestsChargeOneBuild(t *testing.T) {
	h := newHarness(t)
	h.server.Cfg.GitHubPublicToken = "token"
	h.server.Cfg.TrustForwardedClientIP = true
	h.srv = h.server.Handler()

	// A request still inserting the row holds both requests after they read that none exists.
	lock := holdReportLock(t, h, "ghostorg")
	if _, err := lock.Exec(t.Context(), `INSERT INTO public_reports (login_key, login, status) VALUES ('ghostorg', 'ghostorg', 'queued')`); err != nil {
		t.Fatal(err)
	}
	var settled atomic.Int32
	answers := postReports(h, "ghostorg", 2, &settled)
	waitForRequests(t, h, 2, &settled)
	if err := lock.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if rec := <-answers; rec.Code != http.StatusAccepted || decode[publicReport](t, rec).Status != "queued" {
			t.Fatalf("concurrent request = %d %s, want 202 queued", rec.Code, rec.Body)
		}
	}
	if jobs := reportJobs(t, h, "ghostorg"); jobs != 1 {
		t.Fatalf("collect_public_report jobs = %d, want 1", jobs)
	}
	// The visitor may start five builds an hour; the pair above must have spent one of them.
	for i := range 4 {
		rec := h.do("POST", "/v1/public/organizations/other"+strconv.Itoa(i)+"/report", "", nil, map[string]string{"Origin": appOrigin, "X-Forwarded-For": visitor})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("build %d after the concurrent pair = %d %s, want 202", i+2, rec.Code, rec.Body)
		}
	}
	if rec := h.do("POST", "/v1/public/organizations/other4/report", "", nil, map[string]string{"Origin": appOrigin, "X-Forwarded-For": visitor}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("sixth build = %d %s, want 429", rec.Code, rec.Body)
	}
}

func TestPublicReportRequestOverlappingCompletionKeepsReadyReport(t *testing.T) {
	h := newHarness(t)
	h.server.Cfg.GitHubPublicToken = "token"
	h.server.Cfg.TrustForwardedClientIP = true
	h.srv = h.server.Handler()
	old := time.Now().UTC().Add(-48 * time.Hour)
	h.exec(`INSERT INTO public_reports(login_key,login,account_id,status,requested_at,finished_at,data_as_of,period_start,period_end,overview,repositories,scoreboards)
		VALUES('finishingorg','FinishingOrg',9,'ready',$1,$1,$1,$2,$1,'{"repository_count":1,"counts":{},"top_contributors":[]}'::jsonb,'[]'::jsonb,'{"contributors":[],"repositories":[],"teams":[]}'::jsonb)`,
		old, old.AddDate(0, 0, -30))

	// The running build finishes, but has not committed, when the request arrives. Like the worker,
	// it holds only the report row, not the admission lock.
	lock, err := h.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Rollback(context.WithoutCancel(t.Context())) })
	if _, err := lock.Exec(t.Context(), `SELECT FROM public_reports WHERE login_key = 'finishingorg' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	if _, err := lock.Exec(t.Context(), `UPDATE public_reports SET finished_at = now(), data_as_of = now() WHERE login_key = 'finishingorg'`); err != nil {
		t.Fatal(err)
	}
	var settled atomic.Int32
	answers := postReports(h, "finishingorg", 1, &settled)
	waitForRequests(t, h, 1, &settled)
	if err := lock.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rec := <-answers; rec.Code != http.StatusOK || decode[publicReport](t, rec).Status != "ready" {
		t.Fatalf("request overlapping completion = %d %s, want 200 ready", rec.Code, rec.Body)
	}
	var status string
	if err := h.pool.QueryRow(t.Context(), `SELECT status FROM public_reports WHERE login_key = 'finishingorg'`).Scan(&status); err != nil || status != "ready" {
		t.Fatalf("status = %q, %v; want ready", status, err)
	}
	if jobs := reportJobs(t, h, "finishingorg"); jobs != 0 {
		t.Fatalf("collect_public_report jobs = %d, want 0", jobs)
	}
}

func TestPublicReportRequestAbsorbedByLiveBuildKeepsRowAndRefunds(t *testing.T) {
	h := newHarness(t)
	h.server.Cfg.GitHubPublicToken = "token"
	h.server.Cfg.TrustForwardedClientIP = true
	h.srv = h.server.Handler()
	old := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Microsecond)
	h.exec(`INSERT INTO public_reports(login_key,login,account_id,status,requested_at,finished_at,data_as_of,period_start,period_end,overview,repositories,scoreboards)
		VALUES('busyorg','BusyOrg',9,'ready',$1,$1,$1,$2,$1,'{"repository_count":1,"counts":{},"top_contributors":[]}'::jsonb,'[]'::jsonb,'{"contributors":[],"repositories":[],"teams":[]}'::jsonb)`,
		old, old.AddDate(0, 0, -30))
	// A build that already wrote its result but has not completed in River still holds the unique key.
	if _, err := h.server.Jobs.Insert(t.Context(), queue.CollectPublicReport{Login: "busyorg"}, nil); err != nil {
		t.Fatal(err)
	}

	headers := map[string]string{"Origin": appOrigin, "X-Forwarded-For": visitor}
	rec := h.do("POST", "/v1/public/organizations/busyorg/report", "", nil, headers)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("request during a live build = %d %s, want 429 with Retry-After", rec.Code, rec.Body)
	}
	var status string
	var requested time.Time
	if err := h.pool.QueryRow(t.Context(), `SELECT status, requested_at FROM public_reports WHERE login_key = 'busyorg'`).
		Scan(&status, &requested); err != nil {
		t.Fatal(err)
	}
	if status != "ready" || !requested.Equal(old) {
		t.Fatalf("row = %s requested %v, want ready as before", status, requested)
	}
	if jobs := reportJobs(t, h, "busyorg"); jobs != 1 {
		t.Fatalf("collect_public_report jobs = %d, want 1", jobs)
	}
	// The absorbed request was refunded: the visitor still has all five builds of the hour.
	for i := range 5 {
		if rec := h.do("POST", "/v1/public/organizations/spare"+strconv.Itoa(i)+"/report", "", nil, headers); rec.Code != http.StatusAccepted {
			t.Fatalf("build %d after the absorbed request = %d %s, want 202", i+1, rec.Code, rec.Body)
		}
	}
}
