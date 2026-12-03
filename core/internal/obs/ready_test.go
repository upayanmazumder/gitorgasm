package obs_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/db"
	"github.com/upayanmazumder/gitorgasm/core/internal/obs"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// TestWorkerReadinessRequiresBothPools exercises the worker's readiness policy at the metrics endpoint.
func TestWorkerReadinessRequiresBothPools(t *testing.T) {
	for _, unavailable := range []string{"worker", "system"} {
		t.Run(unavailable, func(t *testing.T) {
			owner := testdb.New(t)
			worker := testdb.Worker(t, owner)
			system := testdb.System(t, owner)
			srv := obs.MetricsServer("", func(r *http.Request) error {
				return db.PingPools(r.Context(), worker, system)
			})
			probe := func(path string, want int) {
				t.Helper()
				rec := httptest.NewRecorder()
				srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
				if rec.Code != want {
					t.Fatalf("%s = %d; want %d", path, rec.Code, want)
				}
			}
			probe("/readyz", http.StatusOK)

			if unavailable == "worker" {
				worker.Close()
			} else {
				system.Close()
			}
			probe("/readyz", http.StatusServiceUnavailable)
			probe("/healthz", http.StatusOK)
		})
	}
}
