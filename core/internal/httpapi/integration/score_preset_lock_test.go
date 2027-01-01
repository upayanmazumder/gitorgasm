package integration_test

import (
	"net/http"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

func TestPresetSaveReturnsBusyWhileScoringInputIsLocked(t *testing.T) {
	h, fixture := newScoreOwnerHarness(t, testScorer())
	h.seedTenant(1, "acme", 100, 10, "api")
	h.seedTenant(2, "globex", 200, 20, "api")
	acme := h.addSession(h.userID(1), "acme-owner")
	globex := h.addSession(h.userID(2), "globex-owner")
	fixture.set(func(f *adminGitHub) { f.roles["acme-owner"], f.roles["globex-owner"] = "admin", "admin" })
	headers := map[string]string{"Origin": appOrigin}
	ctx := t.Context()
	holder, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if err := store.LockScoringInput(ctx, holder, 10); err != nil {
		t.Fatal(err)
	}
	if rec := h.do("PUT", "/v1/organizations/globex/scores/presets/saved", globex, []byte(`{}`), headers); rec.Code != http.StatusOK {
		t.Fatalf("other installation save = %d %s", rec.Code, rec.Body)
	}
	rec := h.do("PUT", "/v1/organizations/acme/scores/presets/saved", acme, []byte(`{}`), headers)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "5" || decode[adminError](t, rec).Error.Code != "scoring_input_busy" {
		t.Fatalf("locked save = %d %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	var saved int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM scoring_presets WHERE installation_id = 10 AND name = 'saved'`).Scan(&saved); err != nil || saved != 0 {
		t.Fatalf("busy save persisted %d presets: %v", saved, err)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/saved", acme, []byte(`{}`), headers); rec.Code != http.StatusOK {
		t.Fatalf("save after release = %d %s", rec.Code, rec.Body)
	}
}
