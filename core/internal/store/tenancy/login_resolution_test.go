package tenancy_test

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// seedReusedLogin mirrors two live organizations that match one login and grants both to one user.
func seedReusedLogin(t *testing.T, accountTimes string) (*pgxpool.Pool, int64) {
	t.Helper()
	owner := testdb.New(t)
	ctx := t.Context()
	var userID int64
	if err := owner.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (1, 'alice') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO accounts (github_id, login, type, updated_at) VALUES ` + accountTimes,
		`INSERT INTO installations (github_id, account_id, repository_selection) VALUES (30, 100, 'all'), (10, 300, 'all')`,
		`INSERT INTO user_installations (user_id, installation_id) SELECT id, unnest(ARRAY[10, 30]) FROM users`,
	} {
		if _, err := owner.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	return owner, userID
}

// resolveAll returns the installation that each login lookup picks.
func resolveAll(t *testing.T, owner *pgxpool.Pool, userID int64, login string) (public, private, admin int64) {
	t.Helper()
	ctx := t.Context()
	got, err := tenancy.GetPublicInstallation(ctx, testdb.System(t, owner), login)
	if err != nil {
		t.Fatal(err)
	}
	err = store.WithUser(ctx, testdb.API(t, owner), testdb.Session(t, owner, userID, 10, 30), func(tx pgx.Tx) error {
		var err error
		if private, err = tenancy.AccessibleInstallation(ctx, tx, userID, login); err != nil {
			return err
		}
		inst, err := tenancy.AccessibleAdministrationInstallation(ctx, tx, userID, login)
		if err != nil {
			return err
		}
		admin = inst.InstallationID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got.InstallationID, private, admin
}

func TestPublicLookupOfReusedLoginResolvesToNewestAccount(t *testing.T) {
	// Account 100 renamed away on GitHub and has not resynced; account 300 took the login since.
	owner, userID := seedReusedLogin(t, `(100, 'acme', 'Organization', now() - interval '1 day'), (300, 'ACME', 'Organization', now())`)
	public, private, admin := resolveAll(t, owner, userID, "acme")
	if public != 10 || private != 10 || admin != 10 {
		t.Fatalf("public=%d private=%d administration=%d, want installation 10 of the newest account everywhere", public, private, admin)
	}
}

func TestLoginLookupsBreakUpdateTimeTiesByInstallation(t *testing.T) {
	owner, userID := seedReusedLogin(t, `(300, 'ACME', 'Organization', '2026-01-01T00:00:00Z'), (100, 'acme', 'Organization', '2026-01-01T00:00:00Z')`)
	public, private, admin := resolveAll(t, owner, userID, "acme")
	if public != 30 || private != 30 || admin != 30 {
		t.Fatalf("public=%d private=%d administration=%d, want the highest installation 30 everywhere", public, private, admin)
	}
}
