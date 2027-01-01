package db

import (
	"log/slog"
	"testing"
	"time"
)

// Upgrading a populated version 28 database keeps each queued source's age, and the previous
// release's dirty-source writes keep working against the new columns.
func TestUpgradeAddsDirtySourceFailureStateToAPopulatedDatabase(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 3)
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatal(err)
	}
	queued := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		    VALUES (101, 11, 1, 'repo', 'acme/repo', false, false, false, now());`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, requested_at, event_time)
		VALUES (11, 101, 'issue:5', $1, $1), (11, 101, 'pull:6', $1, $1)`, queued); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	var first time.Time
	var attempts int
	var clean bool
	if err := pool.QueryRow(ctx, `SELECT first_requested_at, attempts, retry_at IS NULL AND quarantined_at IS NULL AND last_error_code IS NULL
		FROM contribution_dirty_sources WHERE source_scope = 'issue:5'`).Scan(&first, &attempts, &clean); err != nil {
		t.Fatal(err)
	}
	if !first.Equal(queued) || attempts != 0 || !clean {
		t.Fatalf("upgraded source: first_requested_at=%v attempts=%d clean=%v", first, attempts, clean)
	}
	// The previous release's insert and re-mark name none of the new columns.
	if _, err := pool.Exec(ctx, `INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, event_time, is_deleted, full_history)
		VALUES (11, 101, 'issue:5', now(), false, false), (11, 101, 'comment:7', now(), false, false)
		ON CONFLICT (installation_id, repository_id, source_scope) DO UPDATE SET revision = contribution_dirty_sources.revision + 1,
		requested_at = now(), event_time = GREATEST(contribution_dirty_sources.event_time, EXCLUDED.event_time)`); err != nil {
		t.Fatalf("previous release write: %v", err)
	}
	var valid bool
	if err := pool.QueryRow(ctx, `SELECT i.indisvalid FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE c.relname = 'contribution_dirty_sources_claim_idx'`).Scan(&valid); err != nil || !valid {
		t.Fatalf("claim index valid=%v err=%v", valid, err)
	}
	if _, err := provider.DownTo(ctx, 28); err != nil {
		t.Fatalf("down to 28: %v", err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("up again: %v", err)
	}
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM contribution_dirty_sources WHERE first_requested_at IS NOT NULL`).Scan(&rows); err != nil || rows != 3 {
		t.Fatalf("rows after down and up = %d, %v", rows, err)
	}
}
