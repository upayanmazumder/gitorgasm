package db

import (
	"log/slog"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Upgrading a populated version 28 database copies no user-wide grant into any session, so every
// existing session re-verifies with its own token. The previous release keeps working beside the
// new one: its session and grant writes succeed and its reads, which bind no session, still use
// the user-wide grants.
func TestUpgradeBindsNoExistingSessionToUserWideGrants(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 3)
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, github_id, login) OVERRIDING SYSTEM VALUE VALUES (1, 1, 'alice');
		INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization'), (200, 'globex', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all'), (20, 200, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		    VALUES (101, 10, 100, 'tool', 'acme/tool', true, false, false, now());
		INSERT INTO user_installations (user_id, installation_id) VALUES (1, 10), (1, 20);
		INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at)
		    VALUES (decode(repeat('01', 32), 'hex'), 1, 1, '\x01', now() + interval '1 day');`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	var copied, revocations int
	var unverified bool
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM session_installations), (SELECT count(*) FROM github_user_revocations),
		(SELECT session_grants_verified_at IS NULL AND grants_read_at IS NULL AND grants_generation = 0 FROM sessions)`).Scan(&copied, &revocations, &unverified); err != nil {
		t.Fatal(err)
	}
	if copied != 0 || revocations != 0 || !unverified {
		t.Fatalf("upgrade copied %d grants into sessions, wrote %d revocations or marked sessions verified (%v)", copied, revocations, unverified)
	}

	// The previous release's session creation, grant replacement, verification and expiry.
	if _, err := pool.Exec(ctx, `
		INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, github_refresh_sealed,
		    github_token_expires_at, expires_at, github_refresh_expires_at, token_refreshed_at)
		VALUES (decode(repeat('02', 32), 'hex'), 1, 1, '\x02', NULL, NULL, now() + interval '1 day', NULL, now());
		DELETE FROM user_installations WHERE user_id = 1 AND NOT (installation_id = ANY('{10}'::bigint[]));
		INSERT INTO user_installations (user_id, installation_id) SELECT 1, unnest('{10}'::bigint[])
		    ON CONFLICT (user_id, installation_id) DO UPDATE SET verified_at = now();
		SELECT id FROM users WHERE id = 1 FOR NO KEY UPDATE;
		UPDATE sessions SET grants_verified_at = now() WHERE id_hash = decode(repeat('02', 32), 'hex') AND expires_at > now();
		UPDATE sessions SET grants_verified_at = '-infinity' WHERE user_id = (SELECT id FROM users WHERE github_id = 1);
		DELETE FROM sessions WHERE id_hash = decode(repeat('09', 32), 'hex') AND user_id = 1;`); err != nil {
		t.Fatalf("previous release write: %v", err)
	}

	// The previous release's revocation also ends a session of the new release, with its grants.
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, github_id, login) OVERRIDING SYSTEM VALUE VALUES (2, 2, 'bob');
		INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at, session_grants_verified_at, grants_read_at)
		    VALUES (decode(repeat('03', 32), 'hex'), 2, 1, '\x03', now() + interval '1 day', now(), now());
		INSERT INTO session_installations (session_id_hash, user_id, installation_id) VALUES (decode(repeat('03', 32), 'hex'), 2, 10);
		SELECT id FROM users WHERE github_id = 2 FOR NO KEY UPDATE;
		DELETE FROM user_installations WHERE user_id = (SELECT id FROM users WHERE github_id = 2);
		DELETE FROM sessions WHERE user_id = (SELECT id FROM users WHERE github_id = 2);`); err != nil {
		t.Fatalf("previous release revocation: %v", err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM session_installations WHERE user_id = 2`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("revoked session left %d grants: %v", left, err)
	}
	// A grant row cannot name another user than its session's.
	if _, err := pool.Exec(ctx, `INSERT INTO session_installations (session_id_hash, user_id, installation_id)
		VALUES (decode(repeat('02', 32), 'hex'), 2, 10)`); err == nil {
		t.Fatal("a grant row for another user's session was accepted")
	}

	// The previous release's read, through a real API login that binds no session.
	admin, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if err := ProvisionRoles(ctx, admin, RolePasswords{API: "gitorgasm_api", Worker: "gitorgasm_worker", System: "gitorgasm_system"}); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("gitorgasm_api", "gitorgasm_api")
	api, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = api.Close(ctx) }()
	tx, err := api.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.user_id', '1', true), set_config('app.installation_id', '10', true)`); err != nil {
		t.Fatal(err)
	}
	var repositories int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM repositories`).Scan(&repositories); err != nil || repositories != 1 {
		t.Fatalf("previous release read = %d, %v", repositories, err)
	}
	// The new release's read of the same session finds no grant until the session verifies.
	if _, err := tx.Exec(ctx, `SELECT set_config('app.session_id_hash', repeat('01', 32), true)`); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM repositories`).Scan(&repositories); err != nil || repositories != 0 {
		t.Fatalf("unverified session read = %d, %v", repositories, err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := provider.DownTo(ctx, 28); err != nil {
		t.Fatalf("down to 28: %v", err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("up again: %v", err)
	}
	var sessions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE session_grants_verified_at IS NULL`).Scan(&sessions); err != nil || sessions != 2 {
		t.Fatalf("sessions after down and up = %d, %v", sessions, err)
	}
}
