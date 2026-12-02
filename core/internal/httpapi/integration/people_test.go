package integration_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
)

func TestMirroredInvitationsRetainUnresolvedIdentitiesAndTenantScope(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	bob := h.seedActor(2, "bob", "token-bob")
	gh.set(func(f *adminGitHub) { f.roles["token-alice"], f.roles["token-bob"] = "admin", "member" })
	if _, err := h.pool.Exec(context.Background(), `
		INSERT INTO organization_invitations (installation_id, github_id, invitee_id, invitee_login, role, invited_at, team_count)
		VALUES (10, 101, NULL, NULL, 'direct_member', '2026-10-01T00:00:00Z', 0),
		       (10, 102, 99, 'invited-user', 'direct_member', '2026-10-02T00:00:00Z', 1);
		INSERT INTO people_sync_state (installation_id, last_succeeded_at) VALUES (10, '2026-10-03T00:00:00Z');
	`); err != nil {
		t.Fatal(err)
	}
	type invitationPage struct {
		Data       []people.Invitation `json:"data"`
		NextCursor *string             `json:"next_cursor"`
		State      people.SyncState    `json:"state"`
	}
	const path = "/v1/organizations/acme/administration/invitations"
	rec := h.do("GET", path+"?limit=1", alice, nil, nil)
	first := decode[invitationPage](t, rec)
	if rec.Code != http.StatusOK || len(first.Data) != 1 || first.Data[0].ID != 101 || first.Data[0].InviteeID != nil || first.Data[0].InviteeLogin != nil || first.NextCursor == nil || first.State.LastSucceededAt == nil {
		t.Fatalf("unresolved invitation = %d %s", rec.Code, rec.Body)
	}
	secondRec := h.do("GET", path+"?limit=1&cursor="+*first.NextCursor, alice, nil, nil)
	second := decode[invitationPage](t, secondRec)
	if len(second.Data) != 1 || second.Data[0].ID != 102 || second.Data[0].InviteeLogin == nil || *second.Data[0].InviteeLogin != "invited-user" || second.NextCursor != nil {
		t.Fatalf("second page = %d %s", secondRec.Code, secondRec.Body)
	}
	for _, tc := range []struct {
		path, session string
		status        int
	}{
		{path, bob, http.StatusForbidden},
		{"/v1/organizations/unknown/administration/invitations", alice, http.StatusNotFound},
		{"/v1/organizations/acme/administration/members?cursor=" + *first.NextCursor, alice, http.StatusBadRequest},
		{path + "?limit=101", alice, http.StatusBadRequest},
	} {
		if rec := h.do("GET", tc.path, tc.session, nil, nil); rec.Code != tc.status {
			t.Fatalf("%s = %d %s", tc.path, rec.Code, rec.Body)
		}
	}
	if strings.Contains(rec.Body.String(), "email") {
		t.Fatalf("invitation response exposed an email field: %s", rec.Body)
	}
}

func TestMirroredMembersRemainAvailableWhenDirectoryReadsFail(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin"; f.directoryStatus = 500 })
	if _, err := h.pool.Exec(context.Background(), `INSERT INTO organization_members (installation_id, github_user_id, login, role) VALUES (10, 123, 'published-owner', 'admin')`); err != nil {
		t.Fatal(err)
	}
	rec := h.do("GET", "/v1/organizations/acme/administration/members", alice, nil, nil)
	got := decode[struct {
		Data []people.Member `json:"data"`
	}](t, rec)
	if rec.Code != http.StatusOK || len(got.Data) != 1 || got.Data[0].ID != 123 || got.Data[0].Role != "admin" {
		t.Fatalf("published member = %d %s", rec.Code, rec.Body)
	}
}
