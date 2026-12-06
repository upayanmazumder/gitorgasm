package integration_test

import (
	"net/http"
	"strconv"
	"testing"
	"time"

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
	if status.NextSyncAt == nil || status.SucceededAt == nil || !status.NextSyncAt.Equal(status.SucceededAt.Add(tenancy.SyncCooldown)) {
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
