package db

import (
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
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
	// The new worker quarantines issue:5 and backs off pull:6.
	if _, err := pool.Exec(ctx, `UPDATE contribution_dirty_sources SET attempts = 3, last_attempt_at = now(), last_error_code = 'invalid_object',
		quarantined_at = now() WHERE source_scope = 'issue:5';
		UPDATE contribution_dirty_sources SET attempts = 2, last_attempt_at = now(), last_error_code = 'github_not_found',
		retry_at = now() + interval '1 hour' WHERE source_scope = 'pull:6'`); err != nil {
		t.Fatal(err)
	}
	// The previous release's insert and re-mark name none of the new columns.
	if _, err := pool.Exec(ctx, `INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, event_time, is_deleted, full_history)
		VALUES (11, 101, 'issue:5', now(), false, false), (11, 101, 'comment:7', now(), false, false)
		ON CONFLICT (installation_id, repository_id, source_scope) DO UPDATE SET revision = contribution_dirty_sources.revision + 1,
		requested_at = now(), event_time = GREATEST(contribution_dirty_sources.event_time, EXCLUDED.event_time)`); err != nil {
		t.Fatalf("previous release write: %v", err)
	}
	// Its re-mark is a new revision, so the quarantine it cannot see is cleared; the queue age stays.
	var revision int64
	if err := pool.QueryRow(ctx, `SELECT revision, first_requested_at, attempts,
		retry_at IS NULL AND quarantined_at IS NULL AND last_error_code IS NULL AND last_attempt_at IS NULL
		FROM contribution_dirty_sources WHERE source_scope = 'issue:5'`).Scan(&revision, &first, &attempts, &clean); err != nil {
		t.Fatal(err)
	}
	if revision != 2 || !first.Equal(queued) || attempts != 0 || !clean {
		t.Fatalf("re-marked quarantined source: revision=%d first_requested_at=%v attempts=%d clean=%v", revision, first, attempts, clean)
	}
	// A write that keeps the revision, such as the previous release moving a source back in the queue, keeps the backoff.
	if _, err := pool.Exec(ctx, `UPDATE contribution_dirty_sources SET requested_at = now() WHERE source_scope = 'pull:6'`); err != nil {
		t.Fatal(err)
	}
	var backedOff bool
	if err := pool.QueryRow(ctx, `SELECT retry_at > now() AND attempts = 2 FROM contribution_dirty_sources WHERE source_scope = 'pull:6'`).Scan(&backedOff); err != nil || !backedOff {
		t.Fatalf("backoff kept = %v, %v", backedOff, err)
	}
	requireClaimIndex(t, pool)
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

// requireClaimIndex checks that the claim index is valid, ready and the one migration 30 defines.
func requireClaimIndex(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var ok bool
	var def string
	if err := pool.QueryRow(t.Context(), `SELECT i.indisvalid AND i.indisready AND NOT i.indisunique, pg_get_indexdef(i.indexrelid)
		FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE c.relname = 'contribution_dirty_sources_claim_idx'`).Scan(&ok, &def); err != nil {
		t.Fatal(err)
	}
	const want = "CREATE INDEX contribution_dirty_sources_claim_idx ON public.contribution_dirty_sources USING btree " +
		"(installation_id, first_requested_at, repository_id, source_scope) WHERE (quarantined_at IS NULL)"
	if !ok || def != want {
		t.Fatalf("claim index valid=%v definition %q", ok, def)
	}
}

// An earlier attempt of migration 30 that was interrupted leaves an invalid index; a retry rebuilds it.
func TestClaimIndexMigrationRebuildsAnInvalidIndex(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 3)
	if _, err := provider.UpTo(ctx, 29); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		    VALUES (101, 11, 1, 'repo', 'acme/repo', false, false, false, now());
		INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, event_time)
		    VALUES (11, 101, 'issue:5', now()), (11, 101, 'issue:6', now());`); err != nil {
		t.Fatal(err)
	}
	// A concurrent build that fails leaves its index behind, marked invalid.
	if _, err := pool.Exec(ctx, `CREATE UNIQUE INDEX CONCURRENTLY contribution_dirty_sources_claim_idx
		ON public.contribution_dirty_sources (installation_id)`); err == nil {
		t.Fatal("the failing build succeeded")
	}
	var valid bool
	if err := pool.QueryRow(ctx, `SELECT i.indisvalid FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE c.relname = 'contribution_dirty_sources_claim_idx'`).Scan(&valid); err != nil || valid {
		t.Fatalf("setup left valid=%v, %v; want an invalid index", valid, err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("retry of migration 30: %v", err)
	}
	requireClaimIndex(t, pool)
}
