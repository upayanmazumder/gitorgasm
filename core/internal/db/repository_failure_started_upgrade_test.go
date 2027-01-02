package db

import (
	"log/slog"
	"testing"
)

// Upgrading a populated version 28 database through migrations 29, 30 and 34 adds an empty failure clock to each
// run repository, and the previous release's cursor writes, which never name it, still clear it.
func TestUpgradeAddsRepositoryFailureClockToAPopulatedDatabase(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 3)
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		    SELECT n, 11, 1, 'repo-' || n, 'acme/repo-' || n, false, false, false, now() FROM generate_series(101, 103) n;
		INSERT INTO contribution_runs (installation_id, window_end, input_version) VALUES (11, now(), 3);
		INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase, next_url)
		    SELECT cr.id, r.github_id, now(), now(), 'commits', '' FROM contribution_runs cr JOIN repositories r ON r.installation_id = 11;`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 30); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	var rows, empty int
	if err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE failure_started_at IS NULL) FROM contribution_run_repositories`).Scan(&rows, &empty); err != nil {
		t.Fatal(err)
	}
	if rows != 3 || empty != 3 {
		t.Fatalf("upgraded rows = %d, without a failure clock = %d; want 3 and 3", rows, empty)
	}
	// The new release starts the clock on all three; the previous release then moves one cursor, skips one,
	// and defers the third without naming the column.
	if _, err := pool.Exec(ctx, `UPDATE contribution_run_repositories SET failure_started_at = now() - interval '2 hours'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE contribution_run_repositories SET next_url = '/commits?page=2' WHERE repository_id = 101;
		UPDATE contribution_run_repositories SET phase = 'skipped' WHERE repository_id = 102;
		UPDATE contribution_run_repositories SET dispatch_not_before = now() + interval '1 minute' WHERE repository_id = 103;`); err != nil {
		t.Fatalf("previous release writes: %v", err)
	}
	var progressed, skipped, deferred bool
	if err := pool.QueryRow(ctx, `SELECT
		bool_or(failure_started_at IS NULL AND checkpoint_at IS NOT NULL) FILTER (WHERE repository_id = 101),
		bool_or(failure_started_at IS NULL) FILTER (WHERE repository_id = 102),
		bool_or(failure_started_at < now() - interval '1 hour') FILTER (WHERE repository_id = 103)
		FROM contribution_run_repositories`).Scan(&progressed, &skipped, &deferred); err != nil {
		t.Fatal(err)
	}
	if !progressed || !skipped || !deferred {
		t.Fatalf("cleared on progress = %v, cleared on skip = %v, kept on defer = %v", progressed, skipped, deferred)
	}
	if _, err := provider.DownTo(ctx, 30); err != nil {
		t.Fatalf("down to 30: %v", err)
	}
	// The restored trigger of the previous release still stamps checkpoints.
	if _, err := pool.Exec(ctx, `UPDATE contribution_run_repositories SET next_url = '/commits?page=3' WHERE repository_id = 103`); err != nil {
		t.Fatalf("cursor write after down: %v", err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM contribution_run_repositories WHERE failure_started_at IS NULL AND checkpoint_at IS NOT NULL`).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("rows after down and up = %d, %v", rows, err)
	}
}
