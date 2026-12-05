// Package githubbudget coordinates GitHub installation request budgets through PostgreSQL.
package githubbudget

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/githubbudget/githubbudgetdb"
)

// Store maintains one budget row per installation and rate-limit resource using the system pool.
type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

var queries = githubbudgetdb.New()

// Each resource has its own primary window and cooldowns, so each has its own table and generated query pair.

// Reserve atomically charges a known primary window or counts an outstanding request in an unknown window.
// No database transaction spans the HTTP request.
func (s *Store) Reserve(ctx context.Context, id int64, resource github.RateResource) (int64, time.Duration, error) {
	var generation int64
	var blockedUntil any
	var now time.Time
	switch resource {
	case github.ResourceCore:
		row, err := queries.ReserveCoreBudget(ctx, s.pool, id)
		if err != nil {
			return 0, 0, err
		}
		generation, blockedUntil, now = row.Generation, row.BlockedUntil, row.DbNow
	case github.ResourceGraphQL:
		row, err := queries.ReserveGraphQLBudget(ctx, s.pool, id)
		if err != nil {
			return 0, 0, err
		}
		generation, blockedUntil, now = row.Generation, row.BlockedUntil, row.DbNow
	default:
		return 0, 0, fmt.Errorf("unknown GitHub rate resource %q", resource)
	}
	// sqlc types greatest() over nullable timestamps as interface{}; pgx yields time.Time or nil.
	if until, ok := blockedUntil.(time.Time); ok && until.After(now) {
		return generation, until.Sub(now), nil
	}
	return generation, 0, nil
}

// Observe lowers the known allowance, or seeds it once while protecting outstanding reservations.
// Primary observations only apply to the originating generation; the same window never gains capacity.
func (s *Store) Observe(ctx context.Context, id int64, resource github.RateResource, generation int64, observed github.BudgetObservation) error {
	var resetAt, retryUntil *time.Time
	if !observed.ResetAt.IsZero() {
		resetAt = &observed.ResetAt
	}
	if !observed.RetryUntil.IsZero() {
		retryUntil = &observed.RetryUntil
	}
	// A differing reset cannot replace an active window. A reported exhaustion at that reset can still pause requests.
	switch resource {
	case github.ResourceCore:
		_, err := queries.ObserveCoreBudget(ctx, s.pool, githubbudgetdb.ObserveCoreBudgetParams{
			InstallationID: id, Generation: generation, ResetAt: resetAt, Remaining: observed.Remaining, RetryUntil: retryUntil})
		return err
	case github.ResourceGraphQL:
		_, err := queries.ObserveGraphQLBudget(ctx, s.pool, githubbudgetdb.ObserveGraphQLBudgetParams{
			InstallationID: id, Generation: generation, ResetAt: resetAt, Remaining: observed.Remaining, RetryUntil: retryUntil})
		return err
	default:
		return fmt.Errorf("unknown GitHub rate resource %q", resource)
	}
}
