package integration_test

import (
	"bytes"
	"net/http"
	"testing"
)

// The harness rejects a status its operation does not list, so each case proves the contract documents it.
func TestNotificationStatusesAreDocumented(t *testing.T) {
	h := newHarness(t)
	alice := h.seedTenant(1, "acme", 100, 10, "api")
	plain := map[string]string{"Origin": appOrigin, "Content-Type": "text/plain"}

	for _, path := range []string{"/v1/notifications", "/v1/notifications/preferences"} {
		first := h.do("GET", path, alice, nil, nil)
		if first.Code != http.StatusOK || first.Header().Get("ETag") == "" {
			t.Fatalf("GET %s = %d with ETag %q", path, first.Code, first.Header().Get("ETag"))
		}
		if rec := h.do("GET", path, alice, nil, map[string]string{"If-None-Match": first.Header().Get("ETag")}); rec.Code != http.StatusNotModified {
			t.Fatalf("revalidated GET %s = %d, want 304", path, rec.Code)
		}
	}
	if rec := h.doInvalid("PUT", "/v1/notifications/preferences", alice, []byte(`{}`), plain); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain preferences = %d, want 415", rec.Code)
	}
	if rec := h.doInvalid("POST", "/v1/announcements", alice, []byte(`{}`), plain); rec.Code != http.StatusUnsupportedMediaType && rec.Code != http.StatusNotFound {
		t.Fatalf("text/plain announcement = %d, want 415 or concealed 404", rec.Code)
	}
	for _, path := range []string{"/v1/notifications/read-all", "/v1/notifications/test"} {
		if rec := h.do("POST", path, alice, nil, map[string]string{"Origin": "https://evil.example.test"}); rec.Code != http.StatusForbidden {
			t.Fatalf("POST %s from another origin = %d, want 403", path, rec.Code)
		}
	}
	if rec := h.doRefused("PUT", "/v1/notifications/preferences", alice, []byte(`{"defaults":[],"organizations":[]}`), map[string]string{"Content-Type": "application/json"}); rec.Code != http.StatusForbidden {
		t.Fatalf("preferences without Origin = %d, want 403", rec.Code)
	}
	big := append([]byte(`{"endpoint":"`), append(bytes.Repeat([]byte("a"), 70<<10), []byte(`"}`)...)...)
	if rec := h.doInvalid("POST", "/v1/notifications/subscriptions/remove", alice, big, jsonHeaders()); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized remove = %d, want 413", rec.Code)
	}
	if rec := h.doInvalid("POST", "/v1/notifications/subscriptions/remove", alice, []byte(`{}`), plain); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain remove = %d, want 415", rec.Code)
	}
}
