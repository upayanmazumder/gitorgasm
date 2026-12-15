package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
)

func TestUpgradePreservesDeployedData(t *testing.T) {
	for _, version := range []int64{1, 6, 13, 14} {
		t.Run(fmt.Sprintf("version_%d", version), func(t *testing.T) {
			testUpgradeFromVersion(t, version)
		})
	}
}

func openUpgradeDB(t *testing.T, maxConns int32) (*pgxpool.Pool, *goose.Provider) {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL is required in CI")
		}
		t.Skip("TEST_DATABASE_URL is not set; run make test")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if err := ProvisionRoles(ctx, admin, RolePasswords{}); err != nil {
		_ = admin.Close(ctx)
		t.Fatal(err)
	}
	name := "gitorgasm_upgrade_" + strings.ToLower(strings.ReplaceAll(secure.RandomToken()[:12], "-", "_"))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		_ = admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 30*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanupCtx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop test database: %v", err)
		}
		_ = admin.Close(cleanupCtx)
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := Open(ctx, u.String(), Limits{MaxConns: maxConns})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, files, goose.WithSessionLocker(locker))
	if err != nil {
		t.Fatal(err)
	}
	return pool, provider
}

func testUpgradeFromVersion(t *testing.T, version int64) {
	t.Helper()
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 2)
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("apply deployed migration: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO accounts (github_id, login, type) VALUES (101, 'old-login', 'Organization')`); err != nil {
		t.Fatal(err)
	}
	if version == 6 {
		if _, err := pool.Exec(ctx, `
			INSERT INTO users (github_id, login) VALUES (201, 'existing-user');
			INSERT INTO installations (github_id, account_id, repository_selection) VALUES (301, 101, 'all');
			INSERT INTO user_installations (user_id, installation_id) VALUES (1, 301);
			INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at)
			    VALUES (decode(repeat('ab', 32), 'hex'), 1, 1, decode('ab', 'hex'), now() + interval '1 day');
			INSERT INTO scoring_presets (installation_id, name, query) VALUES (301, 'Default', '{"period":{"kind":"all"}}');
			INSERT INTO scoring_state (installation_id, generation, scored_generation, last_ingested_at)
			    VALUES (301, 1, 1, '2026-01-01T00:00:00Z');
			INSERT INTO score_snapshots (installation_id, generation, query_key, result) VALUES (301, 1, 'default', '{}');
			INSERT INTO administration_operations (id, installation_id, account_id, actor_user_id, session_hash,
			    idempotency_key, fingerprint, kind, target_count)
			    VALUES ('historical', 301, 101, 1, decode(repeat('ab', 32), 'hex'),
			        '12345678-1234-1234-1234-123456789abc', decode(repeat('cd', 32), 'hex'), 'invite', 1);
			INSERT INTO administration_targets (operation_id, position, login) VALUES ('historical', 0, 'target-user');
		`); err != nil {
			t.Fatal(err)
		}
	}
	if version >= 13 {
		seedRepositoryCheckpointUpgrade(t, pool)
	}
	if version == 14 {
		if _, err := pool.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation, data_as_of, input_version)
			VALUES (301, 1, 1, now(), 2);
			INSERT INTO score_snapshots (installation_id, generation, query_key, result) VALUES (301, 1, 'default', '{"legacy":true}');`); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("upgrade deployed schema: %v", err)
	}
	if version == 6 {
		var preserved bool
		if err := pool.QueryRow(ctx, `
			SELECT
			    EXISTS (SELECT FROM sessions WHERE user_id = 1 AND github_token_sealed = decode('ab', 'hex'))
			    AND EXISTS (SELECT FROM scoring_presets WHERE installation_id = 301 AND name = 'Default'
			        AND query = '{"period":{"kind":"all"}}'::jsonb AND is_active)
			    AND EXISTS (SELECT FROM score_snapshots WHERE installation_id = 301 AND generation = 1)
			    AND EXISTS (SELECT FROM administration_targets WHERE operation_id = 'historical' AND login = 'target-user')
			    AND EXISTS (SELECT FROM scoring_state WHERE installation_id = 301 AND input_version = 0
			        AND data_as_of = last_ingested_at AND generation = 1)
		`).Scan(&preserved); err != nil {
			t.Fatal(err)
		}
		if !preserved {
			t.Fatal("upgrade did not preserve deployed sessions, presets, snapshots, receipts, or coverage")
		}
	}
	if version == 13 {
		assertRepositoryCheckpointUpgrade(t, pool)
	}
	if version == 14 {
		assertRepositoryPublicationUpgrade(t, pool)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO accounts (github_id, login, type) VALUES (102, 'old-login', 'Organization')`); err != nil {
		t.Fatalf("login reuse after upgrade: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE login = 'old-login'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("want both GitHub accounts after upgrade, got %d", count)
	}
}

func seedRepositoryCheckpointUpgrade(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (301, 101, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
			SELECT n, 301, 101, 'repo-' || n, 'old-login/repo-' || n, true, false, false, now()
			FROM generate_series(401, 404) n;
		INSERT INTO contribution_runs (installation_id, window_end, input_version) VALUES (301, now(), 2);
		INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase, next_url)
			SELECT cr.id, r.github_id, now(), now(),
			       CASE r.github_id WHEN 404 THEN 'done' ELSE 'commits' END,
			       CASE r.github_id WHEN 402 THEN '/legacy-cursor' ELSE '' END
			FROM contribution_runs cr JOIN repositories r ON r.installation_id = cr.installation_id;
		INSERT INTO staged_contributions (run_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot)
			SELECT cr.id, v.repo, v.event_id, 501, 'actor', 'commit', now(), false
			FROM contribution_runs cr CROSS JOIN (VALUES (401, 'one'), (401, 'two'), (404, 'finished')) v(repo, event_id);
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func assertRepositoryCheckpointUpgrade(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	assertCheckpoint := func(repo int, count *int64, timestampKnown bool) {
		t.Helper()
		var gotCount *int64
		var at *time.Time
		err := pool.QueryRow(ctx, `SELECT events_collected, checkpoint_at
			FROM contribution_run_repositories WHERE repository_id = $1`, repo).Scan(&gotCount, &at)
		if err != nil {
			t.Fatal(err)
		}
		if (gotCount == nil) != (count == nil) || count != nil && *gotCount != *count || (at != nil) != timestampKnown {
			t.Fatalf("repo %d: count = %v, checkpoint = %v; want count %v, known time = %t",
				repo, gotCount, at, count, timestampKnown)
		}
	}
	two, zero := int64(2), int64(0)
	assertCheckpoint(401, &two, false)
	assertCheckpoint(402, &zero, false)
	assertCheckpoint(403, nil, false)
	assertCheckpoint(404, nil, false)
	var staged int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM staged_contributions`).Scan(&staged); err != nil || staged != 3 {
		t.Fatalf("upgrade retained %d staged rows; want 3 (err = %v)", staged, err)
	}

	// Version 13 workers do not write either checkpoint column.
	if _, err := pool.Exec(ctx, `
		INSERT INTO staged_contributions (run_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot)
			SELECT cr.id, 401, v.event_id, 501, 'actor-updated', 'commit', now(), false
			FROM contribution_runs cr CROSS JOIN (VALUES ('one'), ('three')) v(event_id)
			ON CONFLICT (run_id, repository_id, event_id) DO UPDATE SET user_login = EXCLUDED.user_login;
		UPDATE contribution_run_repositories SET next_url = '/later-cursor' WHERE repository_id = 401;
	`); err != nil {
		t.Fatal(err)
	}
	three := int64(3)
	assertCheckpoint(401, &three, true)
	if _, err := pool.Exec(ctx, `
		DELETE FROM staged_contributions WHERE repository_id = 401;
		UPDATE contribution_run_repositories SET phase = 'skipped', next_url = '' WHERE repository_id = 401;
	`); err != nil {
		t.Fatal(err)
	}
	assertCheckpoint(401, nil, false)
}

func assertRepositoryPublicationUpgrade(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	var preserved bool
	if err := pool.QueryRow(ctx, `SELECT
		EXISTS (SELECT FROM contribution_run_repositories rr
			JOIN contribution_runs cr ON cr.id = rr.run_id
			JOIN staged_contributions s ON s.run_id = rr.run_id AND s.repository_id = rr.repository_id
			WHERE rr.repository_id = 404 AND rr.phase = 'done' AND rr.events_collected = 1 AND rr.published_at IS NULL
			AND cr.completed_at IS NULL AND cr.input_version = 2 AND s.event_id = 'finished')
		AND EXISTS (SELECT FROM score_snapshots
			WHERE installation_id = 301 AND generation = 1 AND query_key = 'default' AND result = '{"legacy":true}'
			AND NOT provisional AND data_as_of IS NULL)
		AND EXISTS (SELECT FROM scoring_state WHERE installation_id = 301 AND NOT input_provisional AND provisional_bucket IS NULL)`).
		Scan(&preserved); err != nil || !preserved {
		t.Fatalf("publication upgrade guessed coverage or changed existing checkpoint/snapshot data: preserved=%t err=%v", preserved, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE contribution_runs SET completed_at = now() WHERE installation_id = 301`); err != nil {
		t.Fatalf("old writer cannot close a run with no publication markers: %v", err)
	}
}

// concurrentWriter is what an old API pod is doing on administration_operations when the upgrade starts.
type concurrentWriter int

const (
	// It inserted a duplicate confirmation and has not committed yet.
	insertPending concurrentWriter = iota
	// It locked the plan with LockPlanForConfirmation and inserts the duplicate only after the upgrade waits.
	planLockedBeforeInsert
	// It locked the committed duplicate with LockOperationForCancel and runs RequestCancellation's
	// UPDATE only after the upgrade waits.
	cancelLockedBeforeUpdate
)

func TestUpgradeDeduplicatesConcurrentPlanConfirmation(t *testing.T) {
	writers := []struct {
		name   string
		writer concurrentWriter
	}{
		{"insert pending", insertPending},
		{"plan locked before insert", planLockedBeforeInsert},
		{"cancel locked before update", cancelLockedBeforeUpdate},
	}
	// From 24 the writer meets migration 25 first. From 25 it meets migration 26 directly.
	for _, from := range []int64{24, 25} {
		for _, w := range writers {
			t.Run(fmt.Sprintf("%s from %d", w.name, from), func(t *testing.T) {
				testConcurrentPlanConfirmation(t, from, w.writer)
			})
		}
	}
}

func testConcurrentPlanConfirmation(t *testing.T, from int64, writer concurrentWriter) {
	t.Helper()
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 6)
	if _, err := provider.UpTo(ctx, from); err != nil {
		t.Fatalf("apply migration %d: %v", from, err)
	}

	var userID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (201, 'existing-user') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO accounts (github_id, login, type) VALUES (101, 'old-login', 'Organization')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO installations (github_id, account_id, repository_selection) VALUES (301, 101, 'all')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_installations (user_id, installation_id) VALUES ($1, 301)`, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO administration_operations (
			id, installation_id, account_id, actor_user_id, session_hash, idempotency_key, fingerprint,
			kind, mode, status, target_count, created_at, started_at, completed_at, plan_expires_at
		) VALUES (
			'plan-1', 301, 101, $1, decode(repeat('ab', 32), 'hex'),
			'10000000-0000-4000-8000-000000000001', decode(repeat('cd', 32), 'hex'),
			'invite', 'plan', 'ready', 1,
			now() - interval '2 minutes', now() - interval '2 minutes', now() - interval '1 minute', now() + interval '1 hour'
		)
	`, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO administration_operations (
			id, installation_id, account_id, actor_user_id, session_hash, idempotency_key, fingerprint,
			kind, mode, plan_of, status, target_count, created_at
		) VALUES (
			'confirm-1', 301, 101, $1, decode(repeat('ab', 32), 'hex'),
			'10000000-0000-4000-8000-000000000002', decode(repeat('cd', 32), 'hex'),
			'invite', 'execute', 'plan-1', 'queued', 1, now() - interval '30 seconds'
		)
	`, userID); err != nil {
		t.Fatal(err)
	}

	const duplicateSQL = `
			INSERT INTO administration_operations (
				id, installation_id, account_id, actor_user_id, session_hash, idempotency_key, fingerprint,
				kind, mode, plan_of, status, target_count, created_at
			) VALUES (
				'confirm-2', 301, 101, $1, decode(repeat('ab', 32), 'hex'),
				'10000000-0000-4000-8000-000000000003', decode(repeat('cd', 32), 'hex'),
				'invite', 'execute', 'plan-1', 'queued', 1, now()
			)`
	if writer == cancelLockedBeforeUpdate {
		// Before the unique index, a second confirmation of the same plan was committed.
		if _, err := pool.Exec(ctx, duplicateSQL, userID); err != nil {
			t.Fatal(err)
		}
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	insertDuplicate := func(ctx context.Context) error {
		_, err := tx.Exec(ctx, duplicateSQL, userID)
		return err
	}
	requestCancellation := func(ctx context.Context) error {
		_, err := tx.Exec(ctx, `
			UPDATE administration_operations SET cancel_requested_at = now()
			WHERE id = 'confirm-2' AND cancel_requested_at IS NULL
		`)
		return err
	}
	switch writer {
	case cancelLockedBeforeUpdate:
		// LockOperationForCancel holds a row lock on the duplicate execution.
		var status string
		err = tx.QueryRow(ctx, `
			SELECT o.status FROM administration_operations o
			JOIN installations i ON i.github_id = o.installation_id AND i.account_id = o.account_id AND i.deleted_at IS NULL
			JOIN user_installations ui ON ui.installation_id = o.installation_id AND ui.user_id = o.actor_user_id
			WHERE o.id = 'confirm-2' AND o.actor_user_id = $1 AND o.installation_id = 301
			FOR UPDATE OF o
		`, userID).Scan(&status)
	case planLockedBeforeInsert:
		// The same statement ConfirmPlan runs first: it holds ROW SHARE on administration_operations
		// and ACCESS SHARE on installations and user_installations.
		var mode string
		err = tx.QueryRow(ctx, `
			SELECT o.mode FROM administration_operations o
			JOIN installations i ON i.github_id = o.installation_id AND i.account_id = o.account_id AND i.deleted_at IS NULL
			JOIN user_installations ui ON ui.installation_id = o.installation_id AND ui.user_id = o.actor_user_id
			WHERE o.id = 'plan-1' AND o.actor_user_id = $1 AND o.installation_id = 301 AND o.account_id = 101
			FOR UPDATE OF o
		`, userID).Scan(&mode)
	case insertPending:
		err = insertDuplicate(ctx)
	}
	if err != nil {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		t.Fatal(err)
	}

	migrateCtx, cancelMigrate := context.WithCancel(ctx)
	migrateDone := make(chan struct{})
	var migrateErr error
	defer func() {
		cancelMigrate()
		_ = tx.Rollback(context.WithoutCancel(ctx))
		<-migrateDone
	}()
	go func() {
		defer close(migrateDone)
		migrateErr = Migrate(migrateCtx, pool, slog.New(slog.DiscardHandler))
	}()

	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting bool
		// Covers table, row and transaction waits; row and transaction locks carry no database in pg_locks.
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'
			)
		`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case <-migrateDone:
			t.Fatalf("upgrade finished before waiting for the open confirmation: %v", migrateErr)
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the upgrade to block on the open confirmation")
		}
	}

	writeCtx, cancelWrite := context.WithTimeout(ctx, 15*time.Second)
	switch writer {
	case planLockedBeforeInsert:
		if err := insertDuplicate(writeCtx); err != nil {
			cancelWrite()
			t.Fatalf("confirmation insert after the upgrade started waiting: %v", err)
		}
	case cancelLockedBeforeUpdate:
		if err := requestCancellation(writeCtx); err != nil {
			cancelWrite()
			t.Fatalf("cancellation update after the upgrade started waiting: %v", err)
		}
	case insertPending:
		// The duplicate was inserted before the upgrade started.
	}
	cancelWrite()
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit concurrent duplicate insert: %v", err)
	}
	<-migrateDone
	if migrateErr != nil {
		t.Fatalf("upgrade failed with concurrent duplicate confirmation: %v", migrateErr)
	}

	rows, err := pool.Query(ctx, `SELECT id FROM administration_operations WHERE plan_of = 'plan-1' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(confirmed) != 1 || confirmed[0] != "confirm-1" {
		t.Fatalf("confirmations for plan-1 = %q, want [confirm-1]", confirmed)
	}

	var cleared bool
	if err := pool.QueryRow(ctx, `SELECT plan_of IS NULL FROM administration_operations WHERE id = 'confirm-2'`).Scan(&cleared); err != nil || !cleared {
		t.Fatalf("confirm-2 plan_of cleared = %t (err = %v), want true", cleared, err)
	}
	if writer == cancelLockedBeforeUpdate {
		var cancelled bool
		if err := pool.QueryRow(ctx, `SELECT cancel_requested_at IS NOT NULL FROM administration_operations WHERE id = 'confirm-2'`).Scan(&cancelled); err != nil || !cancelled {
			t.Fatalf("confirm-2 cancellation saved = %t (err = %v), want true", cancelled, err)
		}
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO administration_operations (
			id, installation_id, account_id, actor_user_id, session_hash, idempotency_key, fingerprint,
			kind, mode, plan_of, status, target_count
		) VALUES (
			'confirm-3', 301, 101, $1, decode(repeat('ab', 32), 'hex'),
			'10000000-0000-4000-8000-000000000004', decode(repeat('cd', 32), 'hex'),
			'invite', 'execute', 'plan-1', 'queued', 1
		)
	`, userID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		t.Fatalf("post-upgrade duplicate confirmation = %v, want unique violation 23505", err)
	}
}
