package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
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
	// The migration reaches a table lock that the open sign-in holds: it waits for users and
	// holds nothing on sessions, which the sign-in writes next.
	waiter := waitForMigrationLockWait(ctx, t, pool, signInPID, migrated)
	var waitsFor string
	var holdsSessions bool
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT string_agg(relation::regclass::text, ',') FROM pg_locks WHERE pid = $1 AND NOT granted),
		EXISTS (SELECT FROM pg_locks WHERE pid = $1 AND granted AND relation = 'public.sessions'::regclass)`, waiter).
		Scan(&waitsFor, &holdsSessions); err != nil {
		t.Fatal(err)
	}
	if waitsFor != "users" || holdsSessions {
		t.Fatalf("migration waits for %q and holds sessions = %t; want it to wait for users before it locks sessions", waitsFor, holdsSessions)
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

// A grant refresh of the previous release locks its user, marks its session verified, then
// upserts the installations it read. When the migration locked users and installations between
// the session update and the upsert, the migration gives up its lock wait before a deadlock,
// the refresh finishes, and the migration applies on its next attempt.
func TestGrantMigrationYieldsToRefreshHoldingSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	pool, provider := openUpgradeDB(t, 6)
	if _, err := provider.UpTo(ctx, 35); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, github_id, login) OVERRIDING SYSTEM VALUE VALUES (1, 1, 'alice');
		INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all');
		INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at)
		    VALUES (decode(repeat('01', 32), 'hex'), 1, 1, '\x01', now() + interval '1 day');`); err != nil {
		t.Fatal(err)
	}
	refresh, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = refresh.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := refresh.Exec(ctx, `SELECT id FROM users WHERE id = 1 FOR NO KEY UPDATE;
		UPDATE sessions SET grants_verified_at = now() WHERE id_hash = decode(repeat('01', 32), 'hex')`); err != nil {
		t.Fatal(err)
	}
	var refreshPID int
	if err := refresh.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&refreshPID); err != nil {
		t.Fatal(err)
	}

	migrated := make(chan error, 1)
	go func() { migrated <- Migrate(ctx, pool, slog.New(slog.DiscardHandler)) }()
	// The migration holds users and installations and waits for the session row's table.
	waitForMigrationLockWait(ctx, t, pool, refreshPID, migrated)

	// The migration ends its wait before PostgreSQL's deadlock check (deadlock_timeout, 1s),
	// so the refresh's upsert goes on without that check choosing a victim.
	started := time.Now()
	if _, err := refresh.Exec(ctx, `INSERT INTO installations (github_id, account_id, repository_selection)
		VALUES (10, 100, 'selected') ON CONFLICT (github_id) DO UPDATE SET repository_selection = EXCLUDED.repository_selection`); err != nil {
		t.Fatalf("refresh installation upsert: %v", err)
	}
	if waited := time.Since(started); waited >= 900*time.Millisecond {
		t.Fatalf("refresh upsert waited %s for the migration; want it released before the deadlock check", waited)
	}
	if err := refresh.Commit(ctx); err != nil {
		t.Fatalf("refresh commit: %v", err)
	}
	if err := <-migrated; err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var version int64
	var selection string
	if err := pool.QueryRow(ctx, `SELECT (SELECT max(version_id) FROM goose_db_version),
		(SELECT repository_selection FROM installations WHERE github_id = 10)`).Scan(&version, &selection); err != nil {
		t.Fatal(err)
	}
	if version < 36 || selection != "selected" {
		t.Fatalf("version %d with repository selection %q; want at least 36 after the refresh", version, selection)
	}
}

// waitForMigrationLockWait returns the pid of a backend other than holder once it waits for a
// lock, and fails if the migration ends first.
func waitForMigrationLockWait(ctx context.Context, t *testing.T, pool *pgxpool.Pool, holder int, migrated <-chan error) int {
	t.Helper()
	for {
		var waiter *int
		if err := pool.QueryRow(ctx, `SELECT min(pid) FROM pg_stat_activity
			WHERE datname = current_database() AND pid <> $1 AND wait_event_type = 'Lock'`, holder).Scan(&waiter); err != nil {
			t.Fatal(err)
		}
		if waiter != nil {
			return *waiter
		}
		select {
		case err := <-migrated:
			t.Fatalf("migration finished while another transaction held its locks: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// Migrate applies a migration again after a lock timeout or a deadlock, and after nothing else.
func TestMigrateRetriesLockTimeoutsAndDeadlocks(t *testing.T) {
	for code, want := range map[string]bool{"55P03": true, "40P01": true, "57014": false, "23505": false} {
		if got := lockTimedOut(fmt.Errorf("apply: %w", &pgconn.PgError{Code: code})); got != want {
			t.Errorf("retry after %s = %t, want %t", code, got, want)
		}
	}
	if lockTimedOut(errors.New("other")) {
		t.Error("retry after a non-PostgreSQL error")
	}
}
