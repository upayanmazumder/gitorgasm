package github

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

func TestLinksStayUnderAPIBasePath(t *testing.T) {
	cases := []struct {
		base, link string
		ok         bool
	}{
		{"https://ghe.example/api/v3", "/installation/repositories", true},
		{"https://ghe.example/api/v3", "https://ghe.example/api/v3/installation/repositories?page=2", true},
		{"https://ghe.example/api/v3", "https://GHE.example/api/v3/user", true},
		{"https://ghe.example/api/v3", "https://ghe.example/api/v3", true},
		{"https://ghe.example/api/v3", "https://ghe.example/login/oauth/access_token", false},
		{"https://ghe.example/api/v3", "https://ghe.example/api/v30/user", false},
		{"https://ghe.example/api/v3", "https://ghe.example/api", false},
		{"https://ghe.example/api/v3", "https://ghe.example/api/v3/../../login", false},
		{"https://ghe.example/api/v3", "https://ghe.example/api/v3/%2e%2e/login", false},
		{"https://ghe.example/api/v3", "https://ghe.example/api%2Fv3/user", false},
		{"https://ghe.example/api/v3", "/../login", false},
		{"https://ghe.example/api/v3", "/./user", false},
		{"https://api.github.com", "/installation/repositories", true},
		{"https://api.github.com", "https://api.github.com/user/installations?page=2", true},
		{"https://api.github.com", "https://api.github.com/a/../b", false},
		{"https://api.github.com", "http://api.github.com/user", false},
	}
	for _, tc := range cases {
		c := New(&config.GitHub{APIBaseURL: tc.base, RequestTimeout: time.Second})
		_, err := c.newRequest(t.Context(), http.MethodGet, tc.link, nil)
		if (err == nil) != tc.ok || (err != nil && !errors.Is(err, ErrInvalidLink)) {
			t.Errorf("base %q, link %q: err = %v, want followed = %v", tc.base, tc.link, err, tc.ok)
		}
	}
}

func TestPageLinksStayUnderAPIBasePath(t *testing.T) {
	for _, tc := range []struct {
		name, basePath, nextPath string
		ok                       bool
	}{
		{"under the base path", "/api/v3", "/api/v3/items?page=2", true},
		{"another path on the host", "/api/v3", "/other/items?page=2", false},
		{"no base path", "", "/other/items?page=2", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Link", "<"+srv.URL+tc.nextPath+`>; rel="next"`)
				_, _ = w.Write([]byte(`[]`))
			}))
			defer srv.Close()
			c := New(&config.GitHub{APIBaseURL: srv.URL + tc.basePath, RequestTimeout: time.Second})
			api := c.WithToken("t")
			var page []any
			next, err := api.GetPage(t.Context(), "/items", "test/items", &page)
			if err != nil {
				t.Fatal(err)
			}
			_, err = api.GetPage(t.Context(), next, "test/items", &page)
			if (err == nil) != tc.ok {
				t.Fatalf("next page %q: err = %v, want followed = %v", next, err, tc.ok)
			}
		})
	}
}

func TestRedirectsStayUnderAPIBasePath(t *testing.T) {
	for _, tc := range []struct {
		name, basePath, target string
		ok                     bool
	}{
		{"under the base path", "/api/v3", "/api/v3/moved", true},
		{"another path on the host", "/api/v3", "/moved", false},
		{"a prefix that is not a whole segment", "/api/v3", "/api/v30/moved", false},
		{"an encoded dot segment", "/api/v3", "/api/v3/%2e%2e/moved", false},
		{"no base path", "", "/moved", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tc.basePath+"/start" {
					w.Header().Set("Location", tc.target)
					w.WriteHeader(http.StatusFound)
					return
				}
				_, _ = w.Write([]byte(`{}`))
			}))
			defer srv.Close()
			c := New(&config.GitHub{APIBaseURL: srv.URL + tc.basePath, RequestTimeout: time.Second})
			req, err := c.newRequest(t.Context(), http.MethodGet, "/start", nil)
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.do(t.Context(), "test", "app", req, nil)
			if tc.ok && err != nil {
				t.Fatalf("redirect to %q: %v, want it followed", tc.target, err)
			}
			if !tc.ok && !errors.Is(err, ErrRedirectRefused) {
				t.Fatalf("redirect to %q: %v, want ErrRedirectRefused", tc.target, err)
			}
		})
	}
}

// The OAuth endpoint is configured by the web base URL, so a redirect on its origin is still followed.
func TestSeparateEndpointRedirectStaysAllowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/oauth/access_token" {
			w.Header().Set("Location", "/login/oauth/access_token/moved")
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"t","token_type":"bearer"}`))
	}))
	defer srv.Close()
	c := New(&config.GitHub{APIBaseURL: srv.URL + "/api/v3", WebBaseURL: srv.URL, RequestTimeout: time.Second})
	tok, err := c.ExchangeCode(t.Context(), "code", "verifier")
	if err != nil || tok.AccessToken != "t" {
		t.Fatalf("token = %+v, err = %v, want the redirected exchange to succeed", tok, err)
	}
}
