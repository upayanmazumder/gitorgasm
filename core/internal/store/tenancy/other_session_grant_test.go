package tenancy

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy/tenancydb"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// Another session of the same user that holds the grant does not let this session request a sync,
// also without row security.
func TestSessionSyncRequestIgnoresAnotherSessionsGrant(t *testing.T) {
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
	testdb.Session(t, owner, userID, 10)
	other := testdb.Session(t, owner, userID)
	rollback := errors.New("rollback")
	err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if err := store.BindInstallation(ctx, tx, other, 10); err != nil {
			return err
		}
		n, err := queries.RequestSessionSync(ctx, tx, tenancydb.RequestSessionSyncParams{InstallationID: 10, UserID: userID})
		if err != nil || n != 0 {
			t.Errorf("sync request by a session without the grant = %d %v", n, err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
