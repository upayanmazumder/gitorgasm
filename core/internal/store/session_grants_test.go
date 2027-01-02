package store_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// User 3 has grants on installations 10 and 20. Its second session verified only installation 10.
func TestRowSecurityAuthorizesThroughTheBoundSessionsGrants(t *testing.T) {
	owner := testdb.New(t)
	seedIsolation(t, owner)
	api := testdb.API(t, owner)
	ctx := t.Context()
	narrow := testdb.Session(t, owner, 3, 10)
	wide := principal(3)
	if err := store.WithUser(ctx, api, narrow, func(tx pgx.Tx) error {
		assertCount(t, tx, "SELECT count(*) FROM installations", 1)
		assertCount(t, tx, "SELECT count(*) FROM accounts WHERE login = 'beta'", 0)
		assertCount(t, tx, "SELECT count(*) FROM session_installations", 1)
		orgs, err := tenancy.ListOrganizations(ctx, tx, narrow)
		if err != nil || len(orgs) != 1 || orgs[0].Login != "alpha" {
			t.Fatalf("narrow session organizations = %+v %v", orgs, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		session store.Principal
		want    int
	}{{narrow, 0}, {wide, 1}} {
		if err := store.WithInstallation(ctx, api, tc.session, 20, func(tx pgx.Tx) error {
			for _, table := range []string{"installations", "repositories", "score_snapshots", "teams"} {
				assertCount(t, tx, "SELECT count(*) FROM public."+table, tc.want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	// The user-wide set is what another session wrote last; it does not widen or narrow a session.
	if _, err := owner.Exec(ctx, `DELETE FROM user_installations WHERE user_id = 3 AND installation_id = 20`); err != nil {
		t.Fatal(err)
	}
	if err := store.WithInstallation(ctx, api, wide, 20, func(tx pgx.Tx) error {
		assertCount(t, tx, "SELECT count(*) FROM repositories", 1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// An expired session authorizes nothing, even though its grant rows remain.
	if _, err := owner.Exec(ctx, `UPDATE sessions SET expires_at = now() - interval '1 second' WHERE id_hash = $1`, wide.SessionHash); err != nil {
		t.Fatal(err)
	}
	if err := store.WithInstallation(ctx, api, wide, 20, func(tx pgx.Tx) error {
		assertCount(t, tx, "SELECT count(*) FROM repositories", 0)
		assertCount(t, tx, "SELECT count(*) FROM installations", 0)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.WithUser(ctx, api, store.Principal{UserID: 3}, func(pgx.Tx) error { return nil }); err == nil {
		t.Fatal("a user was bound without a session")
	}
}

// The previous release binds only app.user_id and app.installation_id; its reads keep using the
// user-wide grants while both releases run.
func TestPreviousReleaseBindingKeepsUserWideGrants(t *testing.T) {
	owner := testdb.New(t)
	seedIsolation(t, owner)
	api := testdb.API(t, owner)
	ctx := t.Context()
	if _, err := owner.Exec(ctx, `DELETE FROM session_installations`); err != nil {
		t.Fatal(err)
	}
	tx, err := api.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.user_id', '3', true), set_config('app.installation_id', '20', true)`); err != nil {
		t.Fatal(err)
	}
	assertCount(t, tx, "SELECT count(*) FROM repositories", 1)
	assertCount(t, tx, "SELECT count(*) FROM installations", 1)
	assertCount(t, tx, "SELECT count(*) FROM user_installations", 2)
	if _, err := tx.Exec(ctx, `SELECT set_config('app.user_id', '1', true)`); err != nil {
		t.Fatal(err)
	}
	assertCount(t, tx, "SELECT count(*) FROM repositories", 0)
}
