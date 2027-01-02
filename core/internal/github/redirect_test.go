package github

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

// GetObject returns a redirect to its caller with the target relative to the API base; GetPage still follows it.
func TestGetObjectReturnsRedirectsInsteadOfFollowingThem(t *testing.T) {
	var followed int
	var location, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/repositories/5/issues/3" {
			followed++
			_, _ = fmt.Fprint(w, `{"id":1}`)
			return
		}
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(http.StatusMovedPermanently)
		_, _ = fmt.Fprint(w, body)
	}))
	defer srv.Close()
	c := New(&config.GitHub{APIBaseURL: srv.URL + "/api/v3", RequestTimeout: time.Second})
	api := c.WithToken("token")
	for _, tc := range []struct{ name, location, body, path string }{
		{"absolute", srv.URL + "/api/v3/repositories/5/issues/3", "", "/repositories/5/issues/3"},
		{"relative", "/api/v3/repositories/5/issues/3", "", "/repositories/5/issues/3"},
		{"body only", "", fmt.Sprintf(`{"message":"Moved Permanently","url":%q}`, srv.URL+"/api/v3/repositories/5/issues/3"), "/repositories/5/issues/3"},
		{"other origin", "https://elsewhere.example/api/v3/repositories/5/issues/3", "", ""},
		{"outside the base path", "/repositories/5/issues/3", "", ""},
		{"with a query", "/api/v3/repositories/5/issues/3?x=1", "", ""},
		{"no target", "", `{"message":"Moved Permanently"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			location, body = tc.location, tc.body
			var dst struct{ ID int64 }
			err := api.GetObject(t.Context(), "/repos/o/r/issues/7", "issues/get", &dst)
			redirect, ok := errors.AsType[*RedirectError](err)
			if !ok || redirect.Status != http.StatusMovedPermanently || redirect.Operation != "issues/get" || redirect.Path != tc.path {
				t.Fatalf("GetObject = %v (%+v), want a redirect to %q", err, redirect, tc.path)
			}
			if dst.ID != 0 || followed != 0 {
				t.Fatalf("redirect was followed: decoded %d, requests %d", dst.ID, followed)
			}
		})
	}
	location = "/api/v3/repositories/5/issues/3"
	var dst struct{ ID int64 }
	if _, err := api.GetPage(t.Context(), "/repos/o/r/issues/7", "issues/get", &dst); err != nil || dst.ID != 1 || followed != 1 {
		t.Fatalf("GetPage = %v, decoded %d after %d follows; want the guarded redirect followed", err, dst.ID, followed)
	}
}
