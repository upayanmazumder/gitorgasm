package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnroutedRequestsUseTheErrorEnvelope(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		method, path, code string
		status             int
	}{
		{"GET", "/v1/no-such-route", "not_found", http.StatusNotFound},
		{"GET", "/", "not_found", http.StatusNotFound},
		{"PATCH", "/v1/me", "method_not_allowed", http.StatusMethodNotAllowed},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Origin", appOrigin)
		rec := httptest.NewRecorder()
		h.srv.ServeHTTP(rec, req)
		if rec.Code != tc.status || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%s %s = %d %q: %s", tc.method, tc.path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
		var body struct {
			Error struct {
				Code      string `json:"code"`
				RequestID string `json:"request_id"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Code != tc.code || body.Error.RequestID == "" {
			t.Fatalf("%s %s body %s (%v)", tc.method, tc.path, rec.Body.String(), err)
		}
		if tc.status == http.StatusMethodNotAllowed && !strings.Contains(rec.Header().Get("Allow"), "GET") {
			t.Fatalf("405 Allow = %q", rec.Header().Get("Allow"))
		}
	}
	if rec := h.do("GET", "/healthz", "", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("routed request = %d", rec.Code)
	}
}
