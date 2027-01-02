package integration_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	analyticsapi "github.com/upayanmazumder/gitorgasm/core/internal/httpapi/analytics"
)

func TestContributorSearchFindsLoginsInAccessibleOrganizations(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	other := h.seedTenant(2, "other", 200, 20, "private")
	h.exec(`INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,source_scope) VALUES
		(10,10000,'a1',11,'alice-old','commit','2026-01-01T00:00:00Z',false,'commits'),
		(10,10000,'a2',11,'alice','commit','2026-02-01T00:00:00Z',false,'commits'),
		(10,10000,'b1',12,'bob','commit','2026-02-01T00:00:00Z',false,'commits'),
		(20,20000,'c1',13,'alicia','commit','2026-02-01T00:00:00Z',false,'commits')`)
	search := func(q string) analyticsapi.ContributorsResponse {
		t.Helper()
		path := "/v1/organizations/acme/contributors"
		if q != "" {
			path += "?q=" + q
		}
		rec := h.do("GET", path, session, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("search %q = %d %s", q, rec.Code, rec.Body)
		}
		return decode[analyticsapi.ContributorsResponse](t, rec)
	}
	if got := search("ali"); len(got.Data) != 1 || got.Data[0].UserID != 11 || got.Data[0].UserLogin != "alice" {
		t.Fatalf("search by login = %+v", got)
	}
	if got := search("old"); len(got.Data) != 1 || got.Data[0].UserLogin != "alice" {
		t.Fatalf("an earlier login should still find the contributor: %+v", got)
	}
	unfiltered := search("")
	if len(unfiltered.Data) != 2 || unfiltered.Data[0].UserID != 11 {
		t.Fatalf("empty search lists the most active contributors: %+v", unfiltered)
	}
	if got := search(url.QueryEscape(" \u2003 ")); !slices.Equal(got.Data, unfiltered.Data) {
		t.Fatalf("whitespace search = %+v, want unfiltered %+v", got, unfiltered)
	}
	if got := search("%25"); len(got.Data) != 0 {
		t.Fatalf("wildcards must be literal: %+v", got)
	}
	if rec := h.do("GET", "/v1/organizations/acme/contributors", other, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant search = %d %s", rec.Code, rec.Body)
	}
	for bad, byContract := range map[string]bool{"?q=a&q=b": false, "?q=": true, "?q=%09": false, "?login=a": false} {
		if rec := h.sendInvalid(byContract)("GET", "/v1/organizations/acme/contributors"+bad, session, nil, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid query %q = %d %s", bad, rec.Code, rec.Body)
		}
	}
}
