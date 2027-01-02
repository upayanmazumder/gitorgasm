package scores

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores/scoresdb"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// The API's scoring state change after a preset edit checks the session's grant itself, not only
// through row security.
func TestRulesGenerationBumpNeedsTheSessionGrant(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	var userID int64
	if err := owner.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (1, 'owner') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization')`,
		`INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all')`,
		`INSERT INTO scoring_state (installation_id, generation) VALUES (10, 1)
			ON CONFLICT (installation_id) DO UPDATE SET generation = 1`,
	} {
		if _, err := owner.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	p := testdb.Session(t, owner, userID, 10)
	// Rules that differ from the active preset's.
	params := scoresdb.BumpChangedRulesGenerationParams{InstallationID: 10, UserID: userID, Before: json.RawMessage(`{"changed":true}`)}
	rollback := errors.New("rollback")
	err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if err := store.BindInstallation(ctx, tx, p, 10); err != nil {
			return err
		}
		if _, err := queries.BumpChangedRulesGeneration(ctx, tx, params); err != nil {
			t.Fatalf("bump with the grant = %v", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM session_installations WHERE user_id = $1`, userID); err != nil {
			return err
		}
		if _, err := queries.BumpChangedRulesGeneration(ctx, tx, params); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("bump without the grant = %v, want no row", err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
