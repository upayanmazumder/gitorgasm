package integration_test

import (
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func TestSyncStatusTracksLiveJobsAndPreservesSeparateProgress(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10)
	h.seedTenant(2, "globex", 200, 20)
	read := func() tenancy.SyncStatus {
		t.Helper()
		rec := h.do("GET", "/v1/organizations/acme/sync", session, nil, nil)
		if rec.Code != 200 {
			t.Fatalf("sync status = %d %s", rec.Code, rec.Body)
		}
		return decode[tenancy.SyncStatus](t, rec)
	}
	if got := read(); got.State != "never" || got.SucceededAt != nil {
		t.Fatalf("new sync = %+v", got)
	}
	if rec := h.do("GET", "/v1/organizations/globex/sync", session, nil, nil); rec.Code != 404 {
		t.Fatalf("other tenant status = %d %s", rec.Code, rec.Body)
	}
	rec := h.do("POST", "/v1/organizations/acme/sync", session, nil, map[string]string{"Origin": appOrigin})
	if rec.Code != 202 {
		t.Fatalf("request = %d %s", rec.Code, rec.Body)
	}
	if got := read(); got.State != "queued" || got.RequestedAt == nil {
		t.Fatalf("queued sync = %+v", got)
	}
	h.exec(`UPDATE river_job SET state='running',attempt=1,attempted_at=now() WHERE kind='sync_installation' AND args->>'installation_id'='10'`)
	h.exec(`UPDATE sync_state SET last_started_at=now() WHERE installation_id=10`)
	if got := read(); got.State != "running" {
		t.Fatalf("running sync = %+v", got)
	}
	h.exec(`UPDATE river_job SET attempted_at=now()-interval '31 minutes' WHERE kind='sync_installation'`)
	if got := read(); got.State != "failed" || got.Error == nil || *got.Error != "interrupted" {
		t.Fatalf("abandoned sync = %+v", got)
	}
	h.exec(`UPDATE river_job SET state='completed',finalized_at=now() WHERE kind='sync_installation'`)
	if err := tenancy.SyncFinished(t.Context(), h.pool, 10, 3, ""); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.State != "succeeded" || got.SucceededAt == nil || got.FinishedAt == nil || got.RepositoriesSeen != 3 {
		t.Fatalf("successful sync = %+v", got)
	}
	out := decode[struct {
		People struct {
			SucceededAt *string `json:"last_succeeded_at"`
		} `json:"people"`
		Scoring struct {
			LastIngestedAt *string `json:"last_ingested_at"`
			Generation     int64   `json:"generation"`
		} `json:"scoring"`
	}](t, h.do("GET", "/v1/organizations/acme/sync", session, nil, nil))
	if out.People.SucceededAt != nil || out.Scoring.LastIngestedAt != nil || out.Scoring.Generation != 0 {
		t.Fatalf("metadata sync invented ingestion or directory completion: %+v", out)
	}
	previous := read().SucceededAt
	if err := tenancy.SyncStarted(t.Context(), h.pool, 10, *previous); err != nil {
		t.Fatal(err)
	}
	if err := tenancy.SyncFinished(t.Context(), h.pool, 10, 1, "github_unavailable"); err != nil {
		t.Fatal(err)
	}
	h.exec(`UPDATE sync_state SET last_error='private upstream message' WHERE installation_id=10`)
	if got := read(); got.State != "failed" || got.Error == nil || *got.Error != "github_unavailable" || got.SucceededAt == nil || !got.SucceededAt.Equal(*previous) {
		t.Fatalf("failed sync = %+v", got)
	}
}

func TestSyncRequestWithoutLiveJobDoesNotRemainQueued(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10)
	if err := tenancy.SyncRequested(t.Context(), h.pool, 10); err != nil {
		t.Fatal(err)
	}
	rec := h.do("GET", "/v1/organizations/acme/sync", session, nil, nil)
	got := decode[tenancy.SyncStatus](t, rec)
	if rec.Code != 200 || got.State != "failed" || got.Error == nil || *got.Error != "interrupted" {
		t.Fatalf("missing job = %d %s", rec.Code, rec.Body)
	}
}
