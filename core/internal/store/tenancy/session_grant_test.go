package tenancy

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy/tenancydb"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// The API's sync request checks the session's grant itself, not only through row security.
func TestSessionSyncRequestNeedsTheSessionGrant(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	var userID int64
	if err := owner.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (1, 'owner') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization')`,
		`INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all')`,
	} {
		if _, err := owner.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	p := testdb.Session(t, owner, userID, 10)
	rollback := errors.New("rollback")
	err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if err := store.BindInstallation(ctx, tx, p, 10); err != nil {
			return err
		}
		params := tenancydb.RequestSessionSyncParams{InstallationID: 10, UserID: userID}
		if n, err := queries.RequestSessionSync(ctx, tx, params); err != nil || n != 1 {
			t.Fatalf("request with the grant = %d %v", n, err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM session_installations WHERE user_id = $1`, userID); err != nil {
			return err
		}
		if n, err := queries.RequestSessionSync(ctx, tx, params); err != nil || n != 0 {
			t.Errorf("request without the grant = %d %v", n, err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
