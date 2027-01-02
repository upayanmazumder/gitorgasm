package webhooks

import (
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// The expired-session purge and an installation removal that overlap both finish: the purge locks
// its grants in session order, as the removal does, even when the table stores them in another order.
func TestPurgeDuringInstallationRemovalDoesNotDeadlock(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	for _, s := range []string{
		`INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization')`,
		`INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all')`,
		`INSERT INTO users (id, github_id, login) OVERRIDING SYSTEM VALUE VALUES (7, 1, 'actor')`,
		// s2 is stored before s1, so a scan of the heap meets it first.
		`INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at) VALUES (decode(repeat('02',32),'hex'), 7, 1, '\x00', now() - interval '1 hour')`,
		`INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at) VALUES (decode(repeat('01',32),'hex'), 7, 1, '\x00', now() - interval '1 hour')`,
		`INSERT INTO session_installations (session_id_hash, user_id, installation_id) VALUES (decode(repeat('01',32),'hex'), 7, 10), (decode(repeat('02',32),'hex'), 7, 10)`,
	} {
		if _, err := owner.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	sys := testdb.System(t, owner)
	blocker, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(ctx) }()
	if _, err := blocker.Exec(ctx, `SELECT FROM session_installations WHERE session_id_hash = decode(repeat('02',32),'hex') FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	purge := make(chan error, 1)
	go func() { _, err := maintenance.NewSystem(sys).PurgeExpiredSessions(ctx, time.Now()); purge <- err }()
	waitForLockWaits(t, owner, 1)
	removal := make(chan error, 1)
	go func() { removal <- NewSystem(sys).RevokeInstallation(ctx, 10) }()
	waitForLockWaits(t, owner, 2)
	if err := blocker.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-purge; err != nil {
		t.Errorf("purge = %v", err)
	}
	if err := <-removal; err != nil {
		t.Errorf("removal = %v", err)
	}
}
