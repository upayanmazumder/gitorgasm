package webhooks

import (
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// An app removal and a user's authorization revocation that overlap both finish also when two
// sessions of the user hold the installation and the user-wide set no longer lists it (another
// session of the user verified a narrower set last).
func TestRemovalAndRevocationWithoutUserWideGrantDoNotDeadlock(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	var actor int64
	for _, statement := range []string{
		`INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization')`,
		`INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all')`,
	} {
		if _, err := owner.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := owner.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (1, 'actor') RETURNING id`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	// Session rows in one order, their grant rows in the other.
	second := testdb.Session(t, owner, actor)
	first := testdb.Session(t, owner, actor)
	testdb.Session(t, owner, actor) // the narrower session; user_installations has no row for 10
	if _, err := owner.Exec(ctx, `INSERT INTO session_installations (session_id_hash, user_id, installation_id)
		VALUES ($1, $3, 10), ($2, $3, 10)`, first.SessionHash, second.SessionHash, actor); err != nil {
		t.Fatal(err)
	}
	insertRevocationDelivery(t, owner, "delivery-1")
	deliveries := NewSystem(testdb.System(t, owner))

	blocker, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(ctx) }()
	if _, err := blocker.Exec(ctx, `SELECT FROM session_installations WHERE session_id_hash = $1 FOR UPDATE`, first.SessionHash); err != nil {
		t.Fatal(err)
	}
	removal := make(chan error, 1)
	go func() { removal <- deliveries.RevokeInstallation(ctx, 10) }()
	waitForLockWaits(t, owner, 1)
	revocation := make(chan error, 1)
	go func() { revocation <- deliveries.RevokeGitHubUser(ctx, "delivery-1", 1) }()
	waitForLockWaits(t, owner, 2)
	if err := blocker.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-removal; err != nil {
		t.Errorf("installation removal = %v", err)
	}
	if err := <-revocation; err != nil {
		t.Errorf("user revocation = %v", err)
	}
}
