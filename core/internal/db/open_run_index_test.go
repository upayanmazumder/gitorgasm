package db

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

// openRunIndexVersion is the migration that adds the open-run index.
const openRunIndexVersion = 34

// Open-run lookups as the contributions store and the processing status read them.
var openRunLookups = map[string]struct {
	query  string
	params int
}{
	"pending run kind": {`SELECT (CASE WHEN cr.source_scope IS NULL THEN 'full' ELSE 'scoped' END)::text AS kind
FROM contribution_runs cr
WHERE cr.installation_id = $1 AND cr.input_version = $2::smallint
  AND cr.completed_at IS NULL AND cr.started_at >= $3::timestamptz
  AND (cr.source_repository_id IS NULL OR EXISTS (
      SELECT 1 FROM repositories r
      WHERE r.github_id = cr.source_repository_id AND r.installation_id = cr.installation_id AND r.deleted_at IS NULL))
  AND (cr.source_scope IS NULL OR NOT EXISTS (
      SELECT 1 FROM contribution_runs f
      WHERE f.installation_id = cr.installation_id AND f.source_scope IS NULL AND f.id > cr.id))
ORDER BY cr.id LIMIT 1`, 3},
	"open full run": {`SELECT id, installation_id, window_end, input_version, full_history FROM contribution_runs
WHERE installation_id = $1 AND completed_at IS NULL AND source_scope IS NULL ORDER BY id DESC LIMIT 1`, 1},
	"processing owner": {`SELECT cr.id FROM contribution_runs cr
WHERE cr.installation_id = $1 AND cr.input_version = $2 AND cr.completed_at IS NULL
ORDER BY cr.id LIMIT 1`, 2},
}

// Upgrading a populated version 28 database adds the open-run index, and tenants with no open run or one
// open run among thousands of completed runs find it through that index, not through their history.
func TestUpgradeAddsOpenRunIndexThatServesOpenRunLookups(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 3)
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatal(err)
	}
	// Tenant 11 has only completed runs; tenant 12 has one open run after its completed ones.
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization'), (2, 'org', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all'), (12, 2, 'all');
		INSERT INTO contribution_runs (installation_id, window_end, input_version, started_at, completed_at)
		    SELECT i, now(), 3, now() - interval '1 day', now() - interval '1 day' FROM generate_series(1, 4000), unnest(ARRAY[11, 12]) i;
		INSERT INTO contribution_runs (installation_id, window_end, input_version) VALUES (12, now(), 3);`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	requireListedIndexes(t, pool)
	if _, usable, _ := indexState(t, pool, "contribution_runs_installation_idx"); !usable {
		t.Fatal("the history index is gone")
	}
	if _, err := pool.Exec(ctx, `ANALYZE contribution_runs`); err != nil {
		t.Fatal(err)
	}
	for name, lookup := range openRunLookups {
		for _, tenant := range []int64{11, 12} {
			var plan []string
			args := []any{tenant, int16(3), time.Now().Add(-7 * 24 * time.Hour)}[:lookup.params]
			rows, err := pool.Query(ctx, "EXPLAIN (COSTS OFF) "+lookup.query, args...)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for rows.Next() {
				var line string
				if err := rows.Scan(&line); err != nil {
					t.Fatal(err)
				}
				plan = append(plan, line)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			// The outer lookup is the plan's first scan of contribution_runs.
			var first string
			for _, line := range plan {
				if strings.Contains(line, "on contribution_runs") || strings.Contains(line, "using contribution_runs") {
					first = line
					break
				}
			}
			if !strings.Contains(first, "contribution_runs_open_idx") {
				t.Fatalf("%s for tenant %d scans %q:\n%s", name, tenant, first, strings.Join(plan, "\n"))
			}
		}
	}
	var open int64
	if err := pool.QueryRow(ctx, openRunLookups["processing owner"].query, int64(12), int16(3)).Scan(&open); err != nil || open == 0 {
		t.Fatalf("open run of tenant 12 = %d, %v", open, err)
	}
	if _, err := provider.DownTo(ctx, openRunIndexVersion-1); err != nil {
		t.Fatalf("down to %d: %v", openRunIndexVersion-1, err)
	}
	var left bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.contribution_runs_open_idx') IS NOT NULL`).Scan(&left); err != nil || left {
		t.Fatalf("index after down = %v, %v", left, err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("up again: %v", err)
	}
	requireListedIndexes(t, pool)
}

// An empty database migrates to a valid open-run index.
func TestEmptyDatabaseHasValidConcurrentIndexes(t *testing.T) {
	pool, provider := openUpgradeDB(t, 3)
	if err := Migrate(t.Context(), pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	requireListedIndexes(t, pool)
	// Later migrations run after the open-run index, so the database ends at the newest one.
	if current, target, err := provider.GetVersions(t.Context()); err != nil || current != target || current < openRunIndexVersion {
		t.Fatalf("version = %d of %d, %v; want at least %d", current, target, err, openRunIndexVersion)
	}
}
