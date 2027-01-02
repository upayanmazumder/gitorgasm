package identity

import (
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A grant refresh whose GitHub read came before an app removal publishes no grant for the
// removed installation, in the session set as in the user-wide set.
func TestRefreshAfterRemovalPublishesNoRemovedGrant(t *testing.T) {
	owner, system, userID, installs := grantFixture(t)
	ctx := t.Context()
	p := testdb.Session(t, owner, userID, 10)
	readAt := dbNow(t, system)
	if _, err := owner.Exec(ctx, `UPDATE installations SET deleted_at = now() WHERE github_id = 10;
		DELETE FROM user_installations WHERE installation_id = 10; DELETE FROM session_installations WHERE installation_id = 10`); err != nil {
		t.Fatal(err)
	}
	if err := system.RefreshGrants(ctx, p, 0, readAt, installs[:1]); err != nil {
		t.Fatal(err)
	}
	var userWide, session int
	if err := owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM user_installations WHERE installation_id = 10),
		(SELECT count(*) FROM session_installations WHERE installation_id = 10)`).Scan(&userWide, &session); err != nil {
		t.Fatal(err)
	}
	if userWide != 0 || session != 0 {
		t.Fatalf("grants for the removed installation: user-wide %d, session %d", userWide, session)
	}
}
