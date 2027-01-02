package db

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

// A sign-in of the previous release upserts its user, then creates its session. The grant
// migration waits for that user row lock before it locks sessions, so the sign-in finishes
// and the migration applies after it, with neither ending in a deadlock.
func TestGrantMigrationWaitsForSignInHoldingUser(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	pool, provider := openUpgradeDB(t, 6)
	if _, err := provider.UpTo(ctx, 35); err != nil {
		t.Fatal(err)
	}
	signIn, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = signIn.Rollback(context.WithoutCancel(ctx)) }()
	var userID int64
	if err := signIn.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (1, 'alice')
		ON CONFLICT (github_id) DO UPDATE SET login = EXCLUDED.login, updated_at = now() RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	var signInPID int
	if err := signIn.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&signInPID); err != nil {
		t.Fatal(err)
	}

	migrated := make(chan error, 1)
	go func() { migrated <- Migrate(ctx, pool, slog.New(slog.DiscardHandler)) }()
	// The migration reaches a table lock that the open sign-in holds.
	for {
		var waiting bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity
			WHERE datname = current_database() AND pid <> $1 AND wait_event_type = 'Lock')`, signInPID).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case err := <-migrated:
			t.Fatalf("migration finished while the sign-in held its user row: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}

	if _, err := signIn.Exec(ctx, `INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at)
		VALUES (decode(repeat('01', 32), 'hex'), $1, 1, '\x01', now() + interval '1 day')`, userID); err != nil {
		t.Fatalf("sign-in session: %v", err)
	}
	if err := signIn.Commit(ctx); err != nil {
		t.Fatalf("sign-in commit: %v", err)
	}
	if err := <-migrated; err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var version int64
	var sessions int
	if err := pool.QueryRow(ctx, `SELECT (SELECT max(version_id) FROM goose_db_version), (SELECT count(*) FROM sessions
		WHERE session_grants_verified_at IS NULL)`).Scan(&version, &sessions); err != nil {
		t.Fatal(err)
	}
	if version < 36 || sessions != 1 {
		t.Fatalf("version %d with %d unverified sessions; want at least 36 with the sign-in's session", version, sessions)
	}
}
