package integration_test

import (
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
)

// TestSecretTeamsAreVisibleOnlyToTheirMembersAndOwners seeds one closed and one secret team.
// The secret team has one member, user 2. User 3 is an organization owner. User 1 is neither.
func TestSecretTeamsAreVisibleOnlyToTheirMembersAndOwners(t *testing.T) {
	h := newHarness(t)
	outsider := h.seedTenant(1, "acme", 100, 10, "api")
	member := h.seedTenant(2, "acme", 100, 10)
	owner := h.seedTenant(3, "acme", 100, 10)
	h.exec(`INSERT INTO scoring_state(installation_id,generation,scored_generation,last_ingested_at,data_as_of,input_version)
		VALUES(10,1,1,now(),now(),3);
		INSERT INTO score_snapshots(installation_id,generation,query_key,result) VALUES(10,1,'default',
		'{"contributors":[],"repositories":[],"teams":[
			{"teamId":50,"teamSlug":"open","teamName":"Open","memberCount":1,"score":2,"rank":1,"counts":{},"breakdown":{}},
			{"teamId":51,"teamSlug":"hidden","teamName":"Hidden","memberCount":1,"score":1,"rank":2,"counts":{},"breakdown":{}}]}');
		INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES
			(10,50,'open','Open','closed'),(10,51,'hidden','Hidden','secret');
		INSERT INTO organization_members(installation_id,github_user_id,login,role) VALUES
			(10,1,'outsider','member'),(10,2,'insider','member'),(10,3,'boss','admin');
		INSERT INTO team_memberships(installation_id,team_id,github_user_id,login,role) VALUES
			(10,50,2,'insider','member'),(10,51,2,'insider','member');`)

	for _, tc := range []struct {
		name, session string
		slugs         []string
	}{
		{"non-member", outsider, []string{"open"}},
		{"secret team member", member, []string{"open", "hidden"}},
		{"organization owner", owner, []string{"open", "hidden"}},
	} {
		rec := h.do("GET", "/v1/organizations/acme/scores?view=teams", tc.session, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: scores = %d %s", tc.name, rec.Code, rec.Body)
		}
		board := decode[scoreBoard](t, rec)
		var got []string
		for _, row := range board.Data {
			got = append(got, row.Slug)
		}
		if strings.Join(got, ",") != strings.Join(tc.slugs, ",") || board.Totals.Teams != int64(len(tc.slugs)) || board.Page.TotalItems != int64(len(tc.slugs)) {
			t.Fatalf("%s: teams %v totals.teams %d total_items %d, want %v: %s", tc.name, got, board.Totals.Teams, board.Page.TotalItems, tc.slugs, rec.Body)
		}
		if tc.name == "non-member" && strings.Contains(rec.Body.String(), "hidden") {
			t.Fatalf("secret team leaked to a non-member: %s", rec.Body)
		}
	}
	// The ETag covers the viewer: one viewer's validator never matches another viewer's board.
	first := h.do("GET", "/v1/organizations/acme/scores?view=teams", outsider, nil, nil)
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("scores carry no ETag: %v", first.Header())
	}
	if rec := h.do("GET", "/v1/organizations/acme/scores?view=teams", member, nil, map[string]string{"If-None-Match": etag}); rec.Code != http.StatusOK {
		t.Fatalf("a non-member's ETag validated a member's board: %d %s", rec.Code, rec.Body)
	}

	// The export calculates a cold snapshot from the mirror, which keeps secret teams.
	export := func(session string) [][]string {
		t.Helper()
		rec := h.do("POST", "/v1/organizations/acme/scores/export?view=teams", session, []byte(`{}`), map[string]string{"Origin": appOrigin})
		if rec.Code != http.StatusOK {
			t.Fatalf("export = %d %s", rec.Code, rec.Body)
		}
		records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return records
	}
	if records := export(outsider); len(records) != 2 || strings.Contains(strings.Join(records[1], ","), "hidden") || !strings.Contains(strings.Join(records[1], ","), "open") {
		t.Fatalf("non-member export = %v, want header plus the closed team", records)
	}
	if records := export(member); len(records) != 3 {
		t.Fatalf("member export = %v, want header plus two teams", records)
	}

	overview := func(session string) int64 {
		t.Helper()
		rec := h.do("GET", "/v1/organizations/acme/analytics/overview", session, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("overview = %d %s", rec.Code, rec.Body)
		}
		return decode[struct {
			TeamCount int64 `json:"team_count"`
		}](t, rec).TeamCount
	}
	if got := overview(outsider); got != 1 {
		t.Fatalf("non-member team_count = %d, want 1", got)
	}
	if got := overview(member); got != 2 {
		t.Fatalf("member team_count = %d, want 2", got)
	}
	if got := overview(owner); got != 2 {
		t.Fatalf("owner team_count = %d, want 2", got)
	}

	// A privacy change advances no scoring state, but the same viewer must not revalidate a stale board.
	h.exec(`UPDATE teams SET privacy='secret' WHERE installation_id=10 AND github_id=50`)
	rec := h.do("GET", "/v1/organizations/acme/scores?view=teams", outsider, nil, map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusOK {
		t.Fatalf("a cached board survived a team turning secret: %d %s", rec.Code, rec.Body)
	}
	if board := decode[scoreBoard](t, rec); len(board.Data) != 0 || board.Totals.Teams != 0 {
		t.Fatalf("non-member still sees a team that turned secret: %s", rec.Body)
	}
}
