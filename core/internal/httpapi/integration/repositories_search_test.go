package integration_test

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type repositorySearchPage struct {
	Data       []tenancy.Repository `json:"data"`
	NextCursor *string              `json:"next_cursor"`
}

func TestRepositorySearchLiteralSubstrings(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "API", "api", "percent%repo", "under_score", `back\slash`, "ordinary", "removed")
	h.exec(`UPDATE repositories SET deleted_at = now() WHERE name = 'removed'`)

	for _, tc := range []struct {
		name  string
		query string
		want  []string
	}{
		{name: "case and trim", query: "  ApI  ", want: []string{"API", "api"}},
		{name: "percent is literal", query: "%", want: []string{"percent%repo"}},
		{name: "underscore is literal", query: "_", want: []string{"under_score"}},
		{name: "backslash is literal", query: `\`, want: []string{`back\slash`}},
		{name: "short query", query: "p", want: []string{"API", "api", "percent%repo"}},
		{name: "qualified full name", query: "ACME/ord", want: []string{"ordinary"}},
		{name: "empty is unchanged", query: "", want: []string{"API", "api", `back\slash`, "ordinary", "percent%repo", "under_score"}},
		{name: "whitespace is unchanged", query: "   ", want: []string{"API", "api", `back\slash`, "ordinary", "percent%repo", "under_score"}},
		{name: "deleted repository", query: "removed", want: []string{}},
		{name: "no matches", query: "absent", want: []string{}},
		{name: "one hundred Unicode characters", query: strings.Repeat("界", 100), want: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := h.do("GET", "/v1/organizations/acme/repositories?q="+url.QueryEscape(tc.query), session, nil, nil)
			if rec.Code != 200 {
				t.Fatalf("search = %d %s", rec.Code, rec.Body)
			}
			page := decode[repositorySearchPage](t, rec)
			names := make([]string, len(page.Data))
			for i, repo := range page.Data {
				names[i] = repo.Name
			}
			if !slices.Equal(names, tc.want) || page.NextCursor != nil {
				t.Fatalf("repositories = %v, cursor = %v; want %v with no cursor", names, page.NextCursor, tc.want)
			}
		})
	}
}

func TestRepositorySearchQueryValidation(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	for _, tc := range []struct {
		name  string
		query string
	}{
		{name: "unknown", query: "unknown=value"},
		{name: "repeated search", query: "q=api&q=api"},
		{name: "repeated limit", query: "limit=1&limit=2"},
		{name: "repeated cursor", query: "cursor=&cursor="},
		{name: "too long", query: "q=" + strings.Repeat("a", 101)},
		{name: "too many Unicode characters", query: "q=" + url.QueryEscape(strings.Repeat("界", 101))},
		{name: "embedded control", query: "q=a%00b"},
		{name: "trimmed control", query: "q=%0Aapi"},
		{name: "Unicode control", query: "q=" + url.QueryEscape("a\u0085b")},
		{name: "invalid UTF-8", query: "q=%FF"},
		{name: "malformed escape", query: "q=%ZZ"},
		{name: "semicolon", query: "q=api;other=x"},
		{name: "empty limit", query: "limit="},
		{name: "zero limit", query: "limit=0"},
		{name: "large limit", query: "limit=101"},
		{name: "malformed limit", query: "limit=x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := h.do("GET", "/v1/organizations/acme/repositories?"+tc.query, session, nil, nil)
			if rec.Code != 400 || decode[adminError](t, rec).Error.Code != "invalid_query" {
				t.Fatalf("invalid query = %d %s, want 400 invalid_query", rec.Code, rec.Body)
			}
		})
	}
}

func TestRepositorySearchStablePagingAndCursorBinding(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "z-api", "API", "api", "api-b", "not-a-match")
	foreign := h.seedTenant(2, "globex", 200, 20, "API", "api")

	first := h.do("GET", "/v1/organizations/acme/repositories?q=%20ApI%20&limit=1", session, nil, nil)
	if first.Code != 200 {
		t.Fatalf("first page = %d %s", first.Code, first.Body)
	}
	page := decode[repositorySearchPage](t, first)
	if len(page.Data) != 1 || page.Data[0].Name != "API" || page.NextCursor == nil {
		t.Fatalf("first page = %s", first.Body)
	}
	cursor := *page.NextCursor
	ids := []int64{page.Data[0].GitHubID}
	for range 4 {
		rec := h.do("GET", "/v1/organizations/ACME/repositories?q=api&limit=1&cursor="+url.QueryEscape(cursor), session, nil, nil)
		if rec.Code != 200 {
			t.Fatalf("next page = %d %s", rec.Code, rec.Body)
		}
		page = decode[repositorySearchPage](t, rec)
		for _, repo := range page.Data {
			ids = append(ids, repo.GitHubID)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if want := []int64{10001, 10002, 10003, 10000}; !slices.Equal(ids, want) {
		t.Fatalf("paged IDs = %v, want %v", ids, want)
	}

	firstCursor := *decode[repositorySearchPage](t, first).NextCursor
	for _, tc := range []struct {
		name    string
		path    string
		session string
	}{
		{name: "changed query", path: "/v1/organizations/acme/repositories?q=other&cursor=" + firstCursor, session: session},
		{name: "omitted query", path: "/v1/organizations/acme/repositories?cursor=" + firstCursor, session: session},
		{name: "other installation", path: "/v1/organizations/globex/repositories?q=api&cursor=" + firstCursor, session: foreign},
		{name: "unscoped old cursor", path: "/v1/organizations/acme/repositories?q=api&cursor=eyJuIjoiYXBpIiwiaSI6MTAwMDF9", session: session},
		{name: "empty cursor", path: "/v1/organizations/acme/repositories?cursor=", session: session},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := h.do("GET", tc.path, tc.session, nil, nil)
			if rec.Code != 400 || decode[adminError](t, rec).Error.Code != "invalid_cursor" {
				t.Fatalf("mismatched cursor = %d %s, want 400 invalid_cursor", rec.Code, rec.Body)
			}
		})
	}
}

func TestRepositorySearchHidesInaccessibleTenants(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api", "api-next")
	h.seedTenant(2, "globex", 200, 20, "private-api")
	for _, login := range []string{"globex", "absent"} {
		rec := h.do("GET", "/v1/organizations/"+login+"/repositories?q=api", session, nil, nil)
		if rec.Code != 404 {
			t.Fatalf("inaccessible search = %d %s, want 404", rec.Code, rec.Body)
		}
	}
	first := h.do("GET", "/v1/organizations/acme/repositories?q=api&limit=1", session, nil, nil)
	if first.Code != 200 {
		t.Fatalf("first page = %d %s", first.Code, first.Body)
	}
	page := decode[repositorySearchPage](t, first)
	if page.NextCursor == nil {
		t.Fatal("missing next cursor")
	}
	h.exec(`DELETE FROM user_installations WHERE installation_id = 10`)
	rec := h.do("GET", "/v1/organizations/acme/repositories?q=api&cursor="+url.QueryEscape(*page.NextCursor), session, nil, nil)
	if rec.Code != 404 {
		t.Fatalf("grant loss = %d %s, want 404", rec.Code, rec.Body)
	}
}
