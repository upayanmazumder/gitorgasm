package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PingPools verifies every pool accepts a query under the caller's deadline.
// It returns the first failure so readiness fails when any runtime pool is unreachable.
func PingPools(ctx context.Context, pools ...*pgxpool.Pool) error {
	for _, pool := range pools {
		if err := pool.Ping(ctx); err != nil {
			return err
		}
	}
	return nil
}
