package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrScoringInputBusy means another transaction held the installation's scoring input lock past lock_timeout.
var ErrScoringInputBusy = errors.New("scoring input is busy")

var likeEscapes = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// LikePattern returns a substring LIKE/ILIKE pattern for s with backslash escapes,
// or "" when s is empty. Use it with ESCAPE '\'.
func LikePattern(s string) string {
	if s == "" {
		return ""
	}
	return "%" + likeEscapes.Replace(s) + "%"
}

// LockScoringInput serializes every change to an installation's scoring input (contributions,
// membership and rules) for the rest of the transaction.
func LockScoringInput(ctx context.Context, tx pgx.Tx, installationID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:scoring_input:' || $1::bigint::text, 0))`, installationID)
	if postgres, ok := errors.AsType[*pgconn.PgError](err); ok && postgres.Code == "55P03" {
		return fmt.Errorf("%w: %w", ErrScoringInputBusy, err)
	}
	return err
}
