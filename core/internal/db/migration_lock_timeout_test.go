package db

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// lockWaiters counts backends of this database that wait for a lock on the dirty sources.
func lockWaiters(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock' AND query ILIKE '%contribution_dirty_sources%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// waitFor polls a database condition that another session changes; it fails after a bound instead of sleeping a fixed time.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Migration 29 gives up its table lock quickly while a reader holds the table, so queries do not queue behind it, and Migrate tries again.
func TestDirtySourceMigrationGivesUpItsLockAndRetries(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 4)
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := holder.Exec(ctx, `LOCK TABLE public.contribution_dirty_sources IN ACCESS SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Migrate(ctx, pool, slog.New(slog.DiscardHandler)) }()
	waitFor(t, "the migration to wait for the table lock", func() bool { return lockWaiters(t, pool) > 0 })
	waitFor(t, "the migration to give up the lock while the reader still holds it", func() bool { return lockWaiters(t, pool) == 0 })
	waitFor(t, "the migration to try again", func() bool { return lockWaiters(t, pool) > 0 })
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("migrate after the reader finished: %v", err)
	}
	if version, err := provider.GetDBVersion(ctx); err != nil || version < 30 {
		t.Fatalf("version = %d, %v", version, err)
	}
}
