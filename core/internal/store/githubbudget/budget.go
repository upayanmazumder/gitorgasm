// Package githubbudget coordinates GitHub installation request budgets through PostgreSQL.
package githubbudget

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
)

// Store maintains one budget row per installation and rate-limit resource using the system pool.
type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Each resource has its own primary window and cooldowns, so each has its own table.
var budgetTables = map[github.RateResource]string{
	github.ResourceCore:    "installation_request_budgets",
	github.ResourceGraphQL: "installation_graphql_budgets",
}

// Both statements are written once. Their only variable part is the table name above, never a caller value.
var reserveSQL, observeSQL = budgetStatements()

func budgetStatements() (reserve, observe map[github.RateResource]string) {
	reserve = make(map[github.RateResource]string, len(budgetTables))
	observe = make(map[github.RateResource]string, len(budgetTables))
	for resource, table := range budgetTables {
		reserve[resource] = fmt.Sprintf(reserveTemplate, table)
		observe[resource] = fmt.Sprintf(observeTemplate, table)
	}
	return reserve, observe
}

const reserveTemplate = `
		INSERT INTO %s AS b (installation_id, pending) VALUES ($1, 1)
		ON CONFLICT (installation_id) DO UPDATE
		SET (generation, reset_at, remaining, pending) = (
			SELECT CASE WHEN expired THEN b.generation + 1 ELSE b.generation END,
			       CASE WHEN expired THEN NULL ELSE b.reset_at END,
			       CASE WHEN expired THEN NULL WHEN blocked THEN b.remaining ELSE b.remaining - 1 END,
			       CASE WHEN expired AND blocked THEN 0 WHEN expired THEN 1
			            WHEN blocked OR b.reset_at IS NOT NULL THEN b.pending ELSE b.pending + 1 END
			FROM (SELECT b.reset_at <= statement_timestamp() AS expired,
			             greatest(b.retry_until, CASE WHEN b.remaining = 0 THEN b.reset_at END)
			                 > statement_timestamp() AS blocked) AS state
		)
		RETURNING b.generation, greatest(old.retry_until, CASE WHEN old.remaining = 0 THEN old.reset_at END),
		          statement_timestamp()`

const observeTemplate = `
		UPDATE %s AS b
		SET (reset_at, remaining, pending, retry_until) = (
			SELECT CASE WHEN seed THEN $3 ELSE b.reset_at END,
			       CASE WHEN seed THEN greatest(0, $4 - (b.pending - 1))
			            WHEN same_window THEN least(b.remaining, $4) ELSE b.remaining END,
			       CASE WHEN seed THEN 0 WHEN current_generation AND b.reset_at IS NULL THEN b.pending - 1
			            ELSE b.pending END,
			       greatest(b.retry_until, CASE WHEN $5 > statement_timestamp() THEN $5 END,
			                CASE WHEN current_generation AND b.reset_at > statement_timestamp()
			                          AND b.reset_at <> $3 AND $4 = 0 AND $3 > statement_timestamp() THEN $3 END)
			FROM (SELECT b.generation = $2 AS current_generation,
			             b.generation = $2 AND b.reset_at IS NULL AND $3 > statement_timestamp() AS seed,
			             b.generation = $2 AND b.reset_at = $3 AND $3 > statement_timestamp() AS same_window) AS state
		)
		WHERE b.installation_id = $1
		  AND ((b.generation = $2 AND (b.reset_at IS NULL OR
		          (b.reset_at > statement_timestamp() AND $3 > statement_timestamp() AND (
		           (b.reset_at = $3 AND $4 < b.remaining) OR
		           (b.reset_at <> $3 AND $4 = 0 AND (b.retry_until IS NULL OR $3 > b.retry_until))))))
		       OR ($5 > statement_timestamp() AND (b.retry_until IS NULL OR $5 > b.retry_until)))`

// Reserve atomically charges a known primary window or counts an outstanding request in an unknown window.
// No database transaction spans the HTTP request.
func (s *Store) Reserve(ctx context.Context, id int64, resource github.RateResource) (int64, time.Duration, error) {
	statement, ok := reserveSQL[resource]
	if !ok {
		return 0, 0, fmt.Errorf("unknown GitHub rate resource %q", resource)
	}
	var generation int64
	var until *time.Time
	var now time.Time
	err := s.pool.QueryRow(ctx, statement, id).Scan(&generation, &until, &now)
	if err != nil {
		return 0, 0, err
	}
	if until != nil && until.After(now) {
		return generation, until.Sub(now), nil
	}
	return generation, 0, nil
}

// Observe lowers the known allowance, or seeds it once while protecting outstanding reservations.
// Primary observations only apply to the originating generation; the same window never gains capacity.
func (s *Store) Observe(ctx context.Context, id int64, resource github.RateResource, generation int64, observed github.BudgetObservation) error {
	statement, ok := observeSQL[resource]
	if !ok {
		return fmt.Errorf("unknown GitHub rate resource %q", resource)
	}
	resetAt := pgtype.Timestamptz{Time: observed.ResetAt, Valid: !observed.ResetAt.IsZero()}
	retryUntil := pgtype.Timestamptz{Time: observed.RetryUntil, Valid: !observed.RetryUntil.IsZero()}
	// A differing reset cannot replace an active window. A reported exhaustion at that reset can still pause requests.
	_, err := s.pool.Exec(ctx, statement, id, generation, resetAt, observed.Remaining, retryUntil)
	return err
}
