package integration_test

import (
	"slices"
	"testing"
)

func repositoryNames(t *testing.T, h *harness, session, query string) []string {
	t.Helper()
	rec := h.do("GET", "/v1/organizations/acme/repositories?"+query, session, nil, nil)
	if rec.Code != 200 {
		t.Fatalf("%s = %d %s", query, rec.Code, rec.Body)
	}
	var names []string
	for _, repo := range decode[repositorySearchPage](t, rec).Data {
		names = append(names, repo.Name)
	}
	return names
}

func TestRepositorySortAndFilters(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "alpha", "Beta", "gamma", "delta", "epsilon")
	h.exec(`UPDATE repositories SET private = false, visibility = 'public'`)
	h.exec(`UPDATE repositories SET stargazers = 5, pushed_at = '2026-01-03T00:00:00Z' WHERE name = 'alpha'`)
	h.exec(`UPDATE repositories SET stargazers = 50, pushed_at = '2026-01-01T00:00:00Z', private = true, visibility = 'private' WHERE name = 'Beta'`)
	h.exec(`UPDATE repositories SET stargazers = 20, pushed_at = NULL, fork = true WHERE name = 'gamma'`)
	h.exec(`UPDATE repositories SET stargazers = 20, pushed_at = '2026-01-02T00:00:00Z', archived = true WHERE name = 'delta'`)
	h.exec(`UPDATE repositories SET stargazers = 1, pushed_at = '2026-01-04T00:00:00Z' WHERE name = 'epsilon'`)
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", []string{"alpha", "Beta", "delta", "epsilon", "gamma"}},
		{"order=desc", []string{"gamma", "epsilon", "delta", "Beta", "alpha"}},
		{"sort=stars", []string{"Beta", "gamma", "delta", "alpha", "epsilon"}},
		{"sort=stars&order=asc", []string{"epsilon", "alpha", "gamma", "delta", "Beta"}},
		{"sort=pushed", []string{"epsilon", "alpha", "delta", "Beta", "gamma"}},
		{"sort=pushed&order=asc", []string{"Beta", "delta", "alpha", "epsilon", "gamma"}},
		{"visibility=private", []string{"Beta"}},
		{"visibility=public&sort=stars", []string{"gamma", "delta", "alpha", "epsilon"}},
		{"kind=source", []string{"alpha", "Beta", "epsilon"}},
		{"kind=fork", []string{"gamma"}},
		{"kind=archived", []string{"delta"}},
		{"kind=source&visibility=public", []string{"alpha", "epsilon"}},
		{"sort=name&order=desc&per_page=10&page=1&kind=all&visibility=all", []string{"gamma", "epsilon", "delta", "Beta", "alpha"}},
	} {
		if got := repositoryNames(t, h, session, tc.query); !slices.Equal(got, tc.want) {
			t.Errorf("%q = %v, want %v", tc.query, got, tc.want)
		}
	}
	// Filtered totals feed pagination.
	rec := h.do("GET", "/v1/organizations/acme/repositories?kind=source&per_page=10", session, nil, nil)
	if p := decode[repositorySearchPage](t, rec); p.Page.TotalItems != 3 || p.Page.TotalPages != 1 {
		t.Fatalf("filtered page = %+v", p.Page)
	}
}

func TestRepositorySortAndFilterValidation(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	for _, tc := range []struct {
		query, code string
		byContract  bool
	}{
		{"sort=stargazers", "invalid_sort", true},
		{"sort=", "invalid_sort", true},
		{"order=up", "invalid_sort", true},
		{"visibility=internal", "invalid_filter", true},
		{"kind=template", "invalid_filter", true},
		{"sort=name&sort=stars", "invalid_query", false},
		{"kind=fork&kind=source", "invalid_query", false},
	} {
		rec := h.sendInvalid(tc.byContract)("GET", "/v1/organizations/acme/repositories?"+tc.query, session, nil, nil)
		if rec.Code != 400 || decode[adminError](t, rec).Error.Code != tc.code {
			t.Errorf("%q = %d %s, want 400 %s", tc.query, rec.Code, rec.Body, tc.code)
		}
	}
}
