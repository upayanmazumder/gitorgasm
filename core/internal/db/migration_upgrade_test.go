package db

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
)

func TestUpgradePreservesDeployedData(t *testing.T) {
	for _, version := range []int64{1, 6} {
		t.Run(fmt.Sprintf("version_%d", version), func(t *testing.T) {
			testUpgradeFromVersion(t, version)
		})
	}
}

func testUpgradeFromVersion(t *testing.T, version int64) {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL is required in CI")
		}
		t.Skip("TEST_DATABASE_URL is not set; run make test")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if err := ProvisionRoles(ctx, admin, RolePasswords{}); err != nil {
		t.Fatal(err)
	}
	name := "gitorgasm_upgrade_" + strings.ToLower(strings.ReplaceAll(secure.RandomToken()[:12], "-", "_"))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	pool, err := Open(ctx, u.String(), Limits{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sqlDB.Close() }()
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
	if err := Migrate(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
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
