package webhooks

import (
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A sign-out during a user revocation finishes: both lock sessions before their grants.
func TestSignOutDuringRevocationDoesNotDeadlock(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	var actor int64
	for _, s := range []string{
		`INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization')`,
		`INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all')`,
	} {
		if _, err := owner.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := owner.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (1, 'actor') RETURNING id`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	a := testdb.Session(t, owner, actor, 10)
	b := testdb.Session(t, owner, actor, 10)
	insertRevocationDelivery(t, owner, "delivery-1")
	sys := testdb.System(t, owner)
	deliveries := NewSystem(sys)
	ident := identity.NewSystem(sys)

	blocker, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(ctx) }()
	if _, err := blocker.Exec(ctx, `SELECT FROM sessions WHERE id_hash = $1 FOR UPDATE`, a.SessionHash); err != nil {
		t.Fatal(err)
	}
	revocation := make(chan error, 1)
	go func() { revocation <- deliveries.RevokeGitHubUser(ctx, "delivery-1", 1) }()
	waitForLockWaits(t, owner, 1)
	signOut := make(chan error, 1)
	go func() { signOut <- ident.DeleteSession(ctx, b.SessionHash) }()
	var signOutErr error
	done := false
	for i := 0; i < 400 && !done; i++ {
		select {
		case signOutErr = <-signOut:
			done = true
		default:
			var n int
			_ = owner.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
			if n >= 2 {
				i = 400
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if err := blocker.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-revocation; err != nil {
		t.Errorf("revocation = %v", err)
	}
	if !done {
		signOutErr = <-signOut
	}
	if err := signOutErr; err != nil {
		t.Errorf("sign-out = %v", err)
	}
}
