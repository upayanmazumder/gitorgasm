package integration_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
)

const sortedBoardFixture = `{"contributors":[
	{"userId":1,"userLogin":"alice","rank":1,"score":90,"counts":{"commits":5,"pullRequests":3,"reviews":0,"issues":2},"breakdown":{},"additions":10,"deletions":5},
	{"userId":2,"userLogin":"bob","rank":2,"score":80,"counts":{"commits":9,"pullRequests":1,"reviews":4,"issues":0},"breakdown":{},"additions":100,"deletions":0},
	{"userId":3,"userLogin":"carol","rank":3,"score":70,"counts":{"commits":2,"pullRequests":7,"reviews":1,"issues":6},"breakdown":{},"additions":0,"deletions":0},
	{"userId":4,"userLogin":"Dave","rank":4,"score":60,"counts":{"commits":9,"pullRequests":0,"reviews":0,"issues":1},"breakdown":{},"additions":50,"deletions":50}
],"repositories":[],"teams":[]}`

type sortedBoard struct {
	Data []struct {
		Login string `json:"userLogin"`
	} `json:"data"`
	Page pageInfo `json:"page"`
}

func TestScoreBoardSorting(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	h.exec(`INSERT INTO scoring_state(installation_id,generation,scored_generation,last_ingested_at,data_as_of,input_version)
		VALUES(10,1,1,now(),now(),3)`)
	h.exec(`INSERT INTO score_snapshots(installation_id,generation,query_key,result) VALUES(10,1,'default',$1::jsonb)`, sortedBoardFixture)

	logins := func(query string) []string {
		t.Helper()
		rec := h.do("GET", "/v1/organizations/acme/scores?"+query, session, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q = %d %s", query, rec.Code, rec.Body)
		}
		var out []string
		for _, row := range decode[sortedBoard](t, rec).Data {
			out = append(out, row.Login)
		}
		return out
	}
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", []string{"alice", "bob", "carol", "Dave"}},
		{"sort=rank&order=desc", []string{"Dave", "carol", "bob", "alice"}},
		{"sort=name", []string{"alice", "bob", "carol", "Dave"}},
		{"sort=name&order=desc", []string{"Dave", "carol", "bob", "alice"}},
		{"sort=commits", []string{"bob", "Dave", "alice", "carol"}},
		{"sort=commits&order=asc", []string{"carol", "alice", "bob", "Dave"}},
		{"sort=pull_requests", []string{"carol", "alice", "bob", "Dave"}},
		{"sort=reviews", []string{"bob", "carol", "alice", "Dave"}},
		{"sort=issues", []string{"carol", "alice", "Dave", "bob"}},
		{"sort=lines", []string{"bob", "Dave", "alice", "carol"}},
		{"sort=name&order=desc&q=a", []string{"Dave", "carol", "alice"}},
	} {
		if got := logins(tc.query); !slices.Equal(got, tc.want) {
			t.Errorf("%q = %v, want %v", tc.query, got, tc.want)
		}
	}
	// Different sorts of one page must not share an ETag.
	first := h.do("GET", "/v1/organizations/acme/scores?sort=commits", session, nil, nil)
	second := h.do("GET", "/v1/organizations/acme/scores?sort=issues", session, nil, nil)
	if first.Header().Get("ETag") == "" || first.Header().Get("ETag") == second.Header().Get("ETag") {
		t.Fatalf("ETags = %q and %q", first.Header().Get("ETag"), second.Header().Get("ETag"))
	}
	for _, tc := range []struct {
		query, code string
		byContract  bool
	}{
		{"sort=score", "invalid_sort", true},
		{"sort=", "invalid_sort", true},
		{"order=sideways", "invalid_sort", true},
		{"sort=commits&sort=issues", "invalid_query", false},
	} {
		rec := h.sendInvalid(tc.byContract)("GET", "/v1/organizations/acme/scores?"+tc.query, session, nil, nil)
		if rec.Code != http.StatusBadRequest || decode[adminError](t, rec).Error.Code != tc.code {
			t.Errorf("%q = %d %s, want 400 %s", tc.query, rec.Code, rec.Body, tc.code)
		}
	}
	rec := h.do("POST", "/v1/organizations/acme/scores/query?sort=commits", session, []byte(`{}`), map[string]string{"Origin": appOrigin})
	if rec.Code == http.StatusBadRequest {
		t.Fatalf("custom query rejected sort: %s", rec.Body)
	}
}

func TestMemberAndAuditSorting(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin" })
	h.exec(`INSERT INTO organization_members (installation_id, github_user_id, login, role)
		VALUES (10, 31, 'Zed', 'member'), (10, 32, 'amy', 'admin'), (10, 33, 'Bob', 'member')`)
	members := func(query string) []string {
		t.Helper()
		rec := h.do("GET", "/v1/organizations/acme/administration/members?"+query, alice, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q = %d %s", query, rec.Code, rec.Body)
		}
		var out []string
		for _, m := range decode[struct {
			Data []people.Member `json:"data"`
		}](t, rec).Data {
			out = append(out, m.Login)
		}
		return out
	}
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", []string{"amy", "Bob", "Zed"}},
		{"order=desc", []string{"Zed", "Bob", "amy"}},
		{"sort=role", []string{"amy", "Bob", "Zed"}},
		{"sort=role&order=desc", []string{"Bob", "Zed", "amy"}},
		{"sort=login&order=asc&role=member", []string{"Bob", "Zed"}},
	} {
		if got := members(tc.query); !slices.Equal(got, tc.want) {
			t.Errorf("members %q = %v, want %v", tc.query, got, tc.want)
		}
	}
	for _, tc := range []struct{ query, code string }{
		{"sort=id", "invalid_sort"},
		{"order=none", "invalid_sort"},
	} {
		rec := h.doInvalid("GET", "/v1/organizations/acme/administration/members?"+tc.query, alice, nil, nil)
		if rec.Code != http.StatusBadRequest || decode[adminError](t, rec).Error.Code != tc.code {
			t.Errorf("members %q = %d %s, want 400 %s", tc.query, rec.Code, rec.Body, tc.code)
		}
	}

	h.exec(`INSERT INTO audit_events (installation_id, action, occurred_at) VALUES
		(10, 'organization.administration_requested', '2026-01-01T00:00:00Z'),
		(10, 'organization.administration_confirmed', '2026-01-02T00:00:00Z'),
		(10, 'organization.administration_completed', '2026-01-03T00:00:00Z')`)
	audit := func(query string) []string {
		t.Helper()
		rec := h.do("GET", "/v1/organizations/acme/administration/audit?"+query, alice, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q = %d %s", query, rec.Code, rec.Body)
		}
		var out []string
		for _, e := range decode[administrationAuditPage](t, rec).Data {
			out = append(out, e.Action)
		}
		return out
	}
	newestFirst := []string{"organization.administration_completed", "organization.administration_confirmed", "organization.administration_requested"}
	if got := audit(""); !slices.Equal(got, newestFirst) {
		t.Errorf("default audit order = %v", got)
	}
	if got := audit("order=desc"); !slices.Equal(got, newestFirst) {
		t.Errorf("desc audit order = %v", got)
	}
	if got := audit("order=asc"); !slices.Equal(got, []string{newestFirst[2], newestFirst[1], newestFirst[0]}) {
		t.Errorf("asc audit order = %v", got)
	}
	rec := h.doInvalid("GET", "/v1/organizations/acme/administration/audit?order=newest", alice, nil, nil)
	if rec.Code != http.StatusBadRequest || decode[adminError](t, rec).Error.Code != "invalid_sort" {
		t.Errorf("bad audit order = %d %s", rec.Code, rec.Body)
	}
}
