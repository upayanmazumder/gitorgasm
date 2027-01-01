package db_test

import (
	"log/slog"
	"sync"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/db"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// The api and worker pods each run migrate at start, often at the same moment.
func TestConcurrentMigrateRunsBothSucceed(t *testing.T) {
	pool := testdb.New(t)
	for round := range 5 {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			wg.Go(func() { errs[i] = db.Migrate(t.Context(), pool, slog.New(slog.DiscardHandler)) })
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d, run %d: %v", round, i, err)
			}
		}
	}
}
