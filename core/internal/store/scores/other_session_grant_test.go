package scores

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores/scoresdb"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// Another session of the same user that holds the grant does not let this session change the
// scoring state, also without row security.
func TestRulesGenerationBumpIgnoresAnotherSessionsGrant(t *testing.T) {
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
	testdb.Session(t, owner, userID, 10)
	other := testdb.Session(t, owner, userID)
	params := scoresdb.BumpChangedRulesGenerationParams{InstallationID: 10, UserID: userID, Before: json.RawMessage(`{"changed":true}`)}
	rollback := errors.New("rollback")
	err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if err := store.BindInstallation(ctx, tx, other, 10); err != nil {
			return err
		}
		if _, err := queries.BumpChangedRulesGeneration(ctx, tx, params); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("bump by a session without the grant = %v, want no row", err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
