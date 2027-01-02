package webhooks

import (
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// An app removal and a user's authorization revocation that overlap both finish: neither waits for
// the other while holding a grant row that the other needs.
func TestInstallationRemovalAndUserRevocationDoNotDeadlock(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	var actor, colleague int64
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
	if err := owner.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (2, 'colleague') RETURNING id`).Scan(&colleague); err != nil {
		t.Fatal(err)
	}
	// The colleague's grant is stored first, so the removal reaches it before the actor's.
	held := testdb.Session(t, owner, colleague, 10)
	testdb.Session(t, owner, actor, 10)
	if _, err := owner.Exec(ctx, `INSERT INTO user_installations (user_id, installation_id) VALUES ($1, 10), ($2, 10)`, actor, colleague); err != nil {
		t.Fatal(err)
	}
	insertRevocationDelivery(t, owner, "delivery-1")
	deliveries := NewSystem(testdb.System(t, owner))

	// Another transaction holds the colleague's session grant, so the removal pauses after it
	// deleted the user-wide grants and before it deleted the actor's session grant.
	blocker, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(ctx) }()
	if _, err := blocker.Exec(ctx, `SELECT FROM session_installations WHERE session_id_hash = $1 FOR UPDATE`, held.SessionHash); err != nil {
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
