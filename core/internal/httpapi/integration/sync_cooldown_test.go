package integration_test

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func TestSyncIsGatedForADayAfterASuccessfulSync(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10)
	origin := map[string]string{"Origin": appOrigin}
	post := func() int { return h.do("POST", "/v1/organizations/acme/sync", session, nil, origin).Code }
	// A sync finished `ago` before now. It succeeded unless errCode is set.
	finished := func(ago time.Duration, errCode *string) {
		t.Helper()
		h.exec(`DELETE FROM sync_state WHERE installation_id = 10`)
		h.exec(`INSERT INTO sync_state(installation_id, requested_at, last_started_at, last_finished_at, last_succeeded_at, last_error_code, repositories_seen)
			VALUES (10, now() - $1::interval, now() - $1::interval, now() - $1::interval, now() - $1::interval, $2, 3)`,
			ago.String(), errCode)
	}
	jobs := func() int {
		t.Helper()
		var n int
		if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'sync_installation'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	finished(time.Hour, nil)
	rec := h.do("POST", "/v1/organizations/acme/sync", session, nil, origin)
	retry, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if rec.Code != http.StatusTooManyRequests || decode[adminError](t, rec).Error.Code != "sync_cooldown" ||
		err != nil || retry < 22*3600 || retry > 23*3600+10 {
		t.Fatalf("sync an hour after a success = %d Retry-After %q %s, want 429 sync_cooldown with about 23 hours", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	if n := jobs(); n != 0 {
		t.Fatalf("a refused sync queued %d jobs", n)
	}
	status := decode[tenancy.SyncStatus](t, h.do("GET", "/v1/organizations/acme/sync", session, nil, nil))
	if status.NextSyncAt == nil || status.SucceededAt == nil || !status.NextSyncAt.Equal(status.SucceededAt.Add(store.SyncGap)) {
		t.Fatalf("next_sync_at = %v, want succeeded_at + 24h (%v)", status.NextSyncAt, status.SucceededAt)
	}

	// A failed attempt does not start the gap, so the user can retry.
	failed := "github_unavailable"
	finished(time.Hour, &failed)
	if code := post(); code != http.StatusAccepted {
		t.Fatalf("retry after a failed sync = %d, want 202", code)
	}
	if got := decode[tenancy.SyncStatus](t, h.do("GET", "/v1/organizations/acme/sync", session, nil, nil)); got.NextSyncAt != nil {
		t.Fatalf("next_sync_at after a failure = %v, want null", got.NextSyncAt)
	}

	// Once the gap has passed, a new sync is accepted and nothing is reported.
	finished(25*time.Hour, nil)
	if got := decode[tenancy.SyncStatus](t, h.do("GET", "/v1/organizations/acme/sync", session, nil, nil)); got.NextSyncAt != nil {
		t.Fatalf("next_sync_at after 25 hours = %v, want null", got.NextSyncAt)
	}
	if code := post(); code != http.StatusAccepted {
		t.Fatalf("sync after 25 hours = %d, want 202", code)
	}
}

// River deduplicates sync jobs only inside one minute. A request that arrives later, while the
// first pass still runs, must join it, or a second pass would follow inside the 24-hour gap.
func TestSyncRequestJoinsAPassThatIsStillLive(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10)
	origin := map[string]string{"Origin": appOrigin}
	first := decode[map[string]any](t, h.do("POST", "/v1/organizations/acme/sync", session, nil, origin))
	// Simulate a first job older than the uniqueness window.
	h.exec(`UPDATE river_job SET unique_key = NULL WHERE kind = 'sync_installation'`)
	second := decode[map[string]any](t, h.do("POST", "/v1/organizations/acme/sync", session, nil, origin))
	if second["duplicate"] != true || second["job_id"] != first["job_id"] {
		t.Fatalf("first=%v second=%v, want the second request to join the first job", first, second)
	}
	var jobs, audits int
	if err := h.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM river_job WHERE kind = 'sync_installation'),
		(SELECT count(*) FROM audit_events WHERE action = 'installation.sync_requested')`).Scan(&jobs, &audits); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 || audits != 2 {
		t.Fatalf("jobs=%d audits=%d, want 1 job and both requests audited", jobs, audits)
	}
}

// The latest full collection keeps the gap open too, counted from when it started.
func TestSyncGapCountsFromTheLatestCollection(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10)
	h.exec(`INSERT INTO sync_state(installation_id, requested_at, last_started_at, last_finished_at, last_succeeded_at, repositories_seen)
		VALUES (10, now() - interval '25 hours', now() - interval '25 hours', now() - interval '25 hours', now() - interval '25 hours', 3)`)
	h.exec(`INSERT INTO contribution_runs(installation_id, window_end, started_at, completed_at, input_version)
		VALUES (10, now() - interval '2 hours', now() - interval '2 hours', now() - interval '2 hours', 3)`)
	status := decode[tenancy.SyncStatus](t, h.do("GET", "/v1/organizations/acme/sync", session, nil, nil))
	var collected time.Time
	if err := h.pool.QueryRow(t.Context(), `SELECT window_end FROM contribution_runs WHERE installation_id = 10`).Scan(&collected); err != nil {
		t.Fatal(err)
	}
	if status.NextSyncAt == nil || !status.NextSyncAt.Equal(collected.Add(store.SyncGap)) {
		t.Fatalf("next_sync_at = %v, want the collection start + 24h (%v)", status.NextSyncAt, collected.Add(store.SyncGap))
	}
	if rec := h.do("POST", "/v1/organizations/acme/sync", session, nil, map[string]string{"Origin": appOrigin}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("sync while the collection gap is open = %d, want 429", rec.Code)
	}
}

// Each organization has its own clock: one in its gap never blocks another.
func TestSyncGapOfOneOrganizationDoesNotAffectAnother(t *testing.T) {
	h := newHarness(t)
	acme := h.seedTenant(1, "acme", 100, 10)
	globex := h.seedTenant(2, "globex", 200, 20)
	origin := map[string]string{"Origin": appOrigin}
	h.exec(`INSERT INTO sync_state(installation_id, requested_at, last_started_at, last_finished_at, last_succeeded_at, repositories_seen)
		VALUES (10, now() - interval '1 hour', now() - interval '1 hour', now() - interval '1 hour', now() - interval '1 hour', 3)`)
	if rec := h.do("POST", "/v1/organizations/acme/sync", acme, nil, origin); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("acme inside its gap = %d, want 429", rec.Code)
	}
	if rec := h.do("POST", "/v1/organizations/globex/sync", globex, nil, origin); rec.Code != http.StatusAccepted {
		t.Fatalf("globex while acme is in its gap = %d %s, want 202", rec.Code, rec.Body)
	}
	if got := decode[tenancy.SyncStatus](t, h.do("GET", "/v1/organizations/globex/sync", globex, nil, nil)); got.NextSyncAt != nil {
		t.Fatalf("globex next_sync_at = %v, want null: acme's gap must not leak", got.NextSyncAt)
	}
	var queued int
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'sync_installation' AND (args->>'refresh')::boolean
		AND args->>'installation_id' = '20'`).Scan(&queued); err != nil || queued != 1 {
		t.Fatalf("globex refresh jobs = %d, %v, want 1", queued, err)
	}
}
