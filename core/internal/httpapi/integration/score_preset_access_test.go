package integration_test

import (
	"net/http"
	"testing"
)

func TestPresetOwnerDoesNotRequirePeopleWritePermission(t *testing.T) {
	h, fixture := newScoreOwnerHarness(t, testScorer())
	h.seedTenant(1, "acme", 100, 10, "api")
	owner := h.addSession(h.userID(1), "owner-token")
	fixture.set(func(f *adminGitHub) { f.roles["owner-token"] = "admin"; f.members = "read" })
	rec := h.do("PUT", "/v1/organizations/acme/scores/presets/view", owner, []byte(`{}`), map[string]string{"Origin": appOrigin})
	if rec.Code != http.StatusOK {
		t.Fatalf("read-only App blocked owner scoring configuration: %d %s", rec.Code, rec.Body)
	}
	capability := h.do("GET", "/v1/organizations/acme/administration", owner, nil, nil)
	got := decode[capabilities](t, capability)
	if capability.Code != http.StatusOK || got.Data.CanManage || got.Data.Reason == nil || *got.Data.Reason != "members_permission_required" {
		t.Fatalf("People write gate was weakened: %d %s", capability.Code, capability.Body)
	}
}
