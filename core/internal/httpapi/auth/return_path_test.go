package auth

import (
	"net/url"
	"testing"
)

func TestValidReturnPathChecksTheResolvedDestination(t *testing.T) {
	origin := &url.URL{Scheme: "https", Host: "app.example.test"}
	cases := []struct {
		raw, want string
	}{
		{"/organizations", "https://app.example.test/organizations"},
		{"/organizations/acme?tab=scores&page=2", "https://app.example.test/organizations/acme?tab=scores&page=2"},
		{"/organizations/./acme/", "https://app.example.test/organizations/acme/"},
		{"/organizations/../settings", "https://app.example.test/settings"},
		{"/apiary", "https://app.example.test/apiary"},
		{"/api", ""},
		{"/api/", ""},
		{"/api/v1/me", ""},
		{"/organizations/../api/v1/me", ""},
		{"/./api/v1/me", ""},
		{"/../api/v1/me", ""},
		{"/organizations/..", "https://app.example.test/"},
		{"/organizations/../api", ""},
		{"/%2e%2e/api/v1/me", ""},
		{"/organizations/%2E%2E/api/v1/me", ""},
		{"/organizations/%2e/../api/", ""},
		{"/organizations%2F..%2Fapi%2Fv1%2Fme", ""},
		{"/.//evil.test", ""},
		{"/organizations/..//evil.test", "https://app.example.test/evil.test"},
		{"/%5Cevil.test", ""},
		{"//evil.test", ""},
		{"https://evil.test/organizations", ""},
	}
	for _, tc := range cases {
		p, ok := validReturnPath(tc.raw)
		if tc.want == "" {
			if ok {
				t.Errorf("%q accepted as %s", tc.raw, p)
			}
			continue
		}
		if !ok {
			t.Errorf("%q rejected, want %s", tc.raw, tc.want)
			continue
		}
		if got := origin.ResolveReference(p).String(); got != tc.want {
			t.Errorf("%q redirects to %s, want %s", tc.raw, got, tc.want)
		}
	}
}
