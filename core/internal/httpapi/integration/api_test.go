package integration_test

import (
	"maps"
	"net/http"
	"testing"
)

func TestHealthAndReadiness(t *testing.T) {
	for _, tt := range []struct {
		name      string
		closePool func(*harness)
	}{
		{"api pool unavailable", func(h *harness) { h.api.Close() }},
		{"system pool unavailable", func(h *harness) { h.system.Close() }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			assertProbe := func(path string, status int, body map[string]string) {
				t.Helper()
				rec := h.do(http.MethodGet, path, "", nil, nil)
				if got := decode[map[string]string](t, rec); rec.Code != status || !maps.Equal(got, body) {
					t.Fatalf("%s = %d %v; want %d %v", path, rec.Code, got, status, body)
				}
			}
			assertProbe("/readyz", http.StatusOK, map[string]string{"status": "ready", "database": "ok"})

			tt.closePool(h)
			assertProbe("/readyz", http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "database": "unreachable"})
			assertProbe("/healthz", http.StatusOK, map[string]string{"status": "ok"})
		})
	}
}
