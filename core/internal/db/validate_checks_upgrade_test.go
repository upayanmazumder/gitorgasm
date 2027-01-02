package db

import (
	"context"
	_ "embed"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// beforeCheckValidation is the last version before the checks are validated; UpTo stops there.
const beforeCheckValidation = 34

// failingRowsQuery is the read-only check an operator runs against live data before the upgrade.
//
//go:embed testdata/rows_failing_migration_2_checks.sql
var failingRowsQuery string

// migration2Checks are the checks migration 2 added without checking the rows that existed then.
var migration2Checks = []string{
	"accounts_avatar_url_length", "accounts_github_id_positive", "accounts_login_length",
	"audit_action_format", "audit_metadata_object", "audit_request_id_length", "audit_target_length",
	"installations_github_id_positive", "installations_permissions_object",
	"repositories_branch_length", "repositories_full_name_length", "repositories_github_id_positive",
	"repositories_language_length", "repositories_name_length", "repositories_owner_id_positive",
	"repositories_stargazers_nonnegative", "repositories_visibility_length",
	"sessions_id_hash_length", "sessions_key_version_positive", "sessions_refresh_length", "sessions_token_length",
	"sync_state_error_length", "sync_state_seen_nonnegative",
	"users_avatar_url_length", "users_github_id_positive", "users_login_length", "users_name_length",
	"webhook_action_length", "webhook_delivery_id_length", "webhook_error_length", "webhook_event_format",
	"webhook_installation_positive", "webhook_payload_length",
}

// unvalidatedChecks lists the CHECK constraints of the database that PostgreSQL has not proven for every row.
func unvalidatedChecks(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT conname FROM pg_catalog.pg_constraint
		WHERE contype = 'c' AND NOT convalidated AND connamespace = 'public'::regnamespace ORDER BY conname`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// failingChecks runs the operator's query and returns each failing check with its row count.
func failingChecks(t *testing.T, pool *pgxpool.Pool) map[string]int64 {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := tx.Exec(t.Context(), `SET LOCAL row_security = off`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(t.Context(), failingRowsQuery)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for rows.Next() {
		var name string
		var n int64
		if err := rows.Scan(&name, &n); err != nil {
			t.Fatal(err)
		}
		out[name] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// seedCheckedRows writes one valid row to every table that has a check of migration 2.
func seedCheckedRows(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO users (github_id, login, name, avatar_url) VALUES (1, 'alice', 'Alice', 'https://example.com/a.png'), (2, 'bob', NULL, NULL);
		INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, github_refresh_sealed, expires_at)
		    SELECT decode(repeat('ab', 32), 'hex'), id, 1, '\x01'::bytea, NULL, now() + interval '1 day' FROM users WHERE github_id = 1;
		INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization'), (3, 'other', 'User');
		INSERT INTO installations (github_id, account_id, repository_selection, permissions) VALUES (11, 1, 'all', '{"members":"read"}'), (12, 1, 'selected', '{}');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, visibility, default_branch, language, synced_at)
		    VALUES (101, 11, 1, 'repo', 'acme/repo', false, false, false, 'public', 'main', 'Go', now()),
		           (102, 11, 1, 'lone', 'acme/lone', true, false, false, NULL, NULL, NULL, now());
		INSERT INTO sync_state (installation_id, last_error, repositories_seen) VALUES (11, 'github_unavailable', 2);
		INSERT INTO webhook_deliveries (delivery_id, event, action, installation_id, payload, last_error)
		    VALUES ('delivery-1', 'installation', 'created', 11, '\x7b7d'::bytea, NULL);
		INSERT INTO audit_events (action, target, request_id, metadata) VALUES ('sync.requested', 'acme', 'request-1', '{}');`); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// breakMigration2Checks makes each seeded table hold a row that fails every check of migration 2, as a row
// written before that migration can. It drops the checks, changes the rows and adds the checks back as
// PostgreSQL had them: checked for new rows only.
func breakMigration2Checks(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	type check struct{ table, name, def string }
	rows, err := pool.Query(ctx, `SELECT conrelid::regclass::text, conname, pg_get_constraintdef(oid) FROM pg_catalog.pg_constraint
		WHERE contype = 'c' AND conname = ANY($1) ORDER BY conname`, migration2Checks)
	if err != nil {
		t.Fatal(err)
	}
	checks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (check, error) {
		var c check
		return c, r.Scan(&c.table, &c.name, &c.def)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != len(migration2Checks) {
		t.Fatalf("found %d of the %d checks", len(checks), len(migration2Checks))
	}
	for _, c := range checks {
		if _, err := pool.Exec(ctx, `ALTER TABLE `+c.table+` DROP CONSTRAINT `+c.name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `
		UPDATE users SET github_id = -2, login = '', name = repeat('n', 1025), avatar_url = repeat('a', 2049) WHERE github_id = 2;
		UPDATE sessions SET id_hash = '\x01'::bytea, key_version = 0, github_token_sealed = convert_to(repeat('t', 4097), 'UTF8'),
		    github_refresh_sealed = convert_to(repeat('r', 4097), 'UTF8');
		UPDATE accounts SET github_id = -3, login = '', avatar_url = repeat('a', 2049) WHERE github_id = 3;
		UPDATE repositories SET github_id = -102, owner_id = 0, name = '', full_name = 'ab', visibility = repeat('v', 33),
		    default_branch = repeat('b', 256), language = repeat('l', 256), stargazers = -1 WHERE github_id = 102;
		UPDATE installations SET github_id = -12, permissions = '[]' WHERE github_id = 12;
		UPDATE sync_state SET last_error = repeat('e', 2001), repositories_seen = -1;
		UPDATE webhook_deliveries SET delivery_id = '', event = 'Bad-Event', action = repeat('a', 101), installation_id = 0,
		    payload = convert_to(repeat('p', 26214401), 'UTF8'), last_error = repeat('e', 2001);
		UPDATE audit_events SET action = 'bad', target = repeat('t', 256), request_id = repeat('r', 65), metadata = '[]';`); err != nil {
		t.Fatalf("break rows: %v", err)
	}
	for _, c := range checks {
		if _, err := pool.Exec(ctx, `ALTER TABLE `+c.table+` ADD CONSTRAINT `+c.name+` `+c.def); err != nil {
			t.Fatal(err)
		}
	}
}

// After all migrations, PostgreSQL has proven every CHECK constraint for every row.
func TestEveryCheckIsValidatedAfterAllMigrations(t *testing.T) {
	pool, _ := openUpgradeDB(t, 3)
	if err := Migrate(t.Context(), pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if left := unvalidatedChecks(t, pool); len(left) != 0 {
		t.Fatalf("unvalidated checks: %v", left)
	}
}

// Upgrading a populated database validates the checks of migration 2 and keeps every row; down and up again works.
func TestUpgradeValidatesMigration2ChecksOnAPopulatedDatabase(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 3)
	if _, err := provider.UpTo(ctx, beforeCheckValidation); err != nil {
		t.Fatal(err)
	}
	if left := unvalidatedChecks(t, pool); !slices.Equal(left, migration2Checks) {
		t.Fatalf("unvalidated checks before the upgrade:\n got %v\nwant %v", left, migration2Checks)
	}
	seedCheckedRows(t, pool)
	if failing := failingChecks(t, pool); len(failing) != 0 {
		t.Fatalf("valid rows reported as failing: %v", failing)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if left := unvalidatedChecks(t, pool); len(left) != 0 {
		t.Fatalf("unvalidated checks after the upgrade: %v", left)
	}
	var kept int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM users) + (SELECT count(*) FROM sessions) + (SELECT count(*) FROM accounts)
		+ (SELECT count(*) FROM installations) + (SELECT count(*) FROM repositories) + (SELECT count(*) FROM sync_state)
		+ (SELECT count(*) FROM webhook_deliveries) + (SELECT count(*) FROM audit_events)`).Scan(&kept); err != nil || kept != 12 {
		t.Fatalf("rows after the upgrade = %d, %v", kept, err)
	}
	if _, err := provider.DownTo(ctx, beforeCheckValidation); err != nil {
		t.Fatalf("down: %v", err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if left := unvalidatedChecks(t, pool); len(left) != 0 {
		t.Fatalf("unvalidated checks after down and up: %v", left)
	}
}

// A row that fails a check stops the upgrade instead of being changed, the operator's query names each failing
// check, and the upgrade completes once the rows are repaired.
func TestFailingRowsStopValidationAndTheQueryNamesThem(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 3)
	if _, err := provider.UpTo(ctx, beforeCheckValidation); err != nil {
		t.Fatal(err)
	}
	seedCheckedRows(t, pool)
	breakMigration2Checks(t, pool)
	failing := failingChecks(t, pool)
	var names []string
	for name, n := range failing {
		if n != 1 {
			t.Errorf("%s: %d failing rows, want 1", name, n)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	if !slices.Equal(names, migration2Checks) {
		t.Fatalf("failing checks:\n got %v\nwant %v", names, migration2Checks)
	}
	err := Migrate(ctx, pool, slog.New(slog.DiscardHandler))
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23514" {
		t.Fatalf("upgrade over failing rows: %v, want a check violation", err)
	}
	if version, err := provider.GetDBVersion(ctx); err != nil || version > beforeCheckValidation {
		t.Fatalf("version after the failed upgrade = %d, %v", version, err)
	}
	if _, err := pool.Exec(ctx, `
		DELETE FROM users WHERE github_id = -2; DELETE FROM sessions; DELETE FROM accounts WHERE github_id = -3;
		DELETE FROM repositories WHERE github_id = -102; DELETE FROM installations WHERE github_id = -12;
		DELETE FROM sync_state; DELETE FROM webhook_deliveries; DELETE FROM audit_events;`); err != nil {
		t.Fatal(err)
	}
	if failing := failingChecks(t, pool); len(failing) != 0 {
		t.Fatalf("failing after the repair: %v", failing)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("upgrade after the repair: %v", err)
	}
	if left := unvalidatedChecks(t, pool); len(left) != 0 {
		t.Fatalf("unvalidated checks: %v", left)
	}
}

// An application role would see no rows through row security and report nothing; with row security off it gets an error instead.
func TestFailingRowsQueryRefusesARoleThatRowSecurityFilters(t *testing.T) {
	ctx := t.Context()
	pool, _ := openUpgradeDB(t, 3)
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	seedCheckedRows(t, pool)
	for _, role := range []string{"gitorgasm_api", "gitorgasm_worker"} {
		t.Run(role, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
			if _, err := tx.Exec(ctx, `SET LOCAL row_security = off; SET LOCAL ROLE `+role); err != nil {
				t.Fatal(err)
			}
			rows, err := tx.Query(ctx, failingRowsQuery)
			if err == nil {
				for rows.Next() {
				}
				err = rows.Err()
			}
			if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "42501" {
				t.Fatalf("query as %s: %v, want an error instead of filtered rows", role, err)
			}
		})
	}
}

// Validation lets reads and writes go on: an open writer on every validated table does not stop the upgrade.
// Only the validation migration runs here: later migrations that alter these tables wait for writers.
func TestValidationDoesNotWaitForWriters(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 4)
	if _, err := provider.UpTo(ctx, beforeCheckValidation); err != nil {
		t.Fatal(err)
	}
	seedCheckedRows(t, pool)
	writer, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := writer.Exec(ctx, `UPDATE users SET name = 'Alice B' WHERE github_id = 1;
		UPDATE repositories SET stargazers = 3 WHERE github_id = 101;
		INSERT INTO audit_events (action, metadata) VALUES ('sync.requested', '{}');
		LOCK TABLE sessions, accounts, installations, sync_state, webhook_deliveries IN ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	migrateCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := provider.UpTo(migrateCtx, beforeCheckValidation+1); err != nil {
		t.Fatalf("upgrade while writers hold their tables: %v", err)
	}
	if left := unvalidatedChecks(t, pool); len(left) != 0 {
		t.Fatalf("unvalidated checks: %v", left)
	}
	if err := writer.Commit(ctx); err != nil {
		t.Fatalf("writer after the upgrade: %v", err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("remaining migrations: %v", err)
	}
}

// adminTargetLockWaiters counts backends of this database that wait for a lock on the administration targets.
func adminTargetLockWaiters(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock' AND query ILIKE '%administration_targets%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The result-code check change gives up its exclusive lock quickly while a reader holds the table, so queries
// do not queue behind it, and Migrate tries again.
func TestResultCodeCheckChangeGivesUpItsLockAndRetries(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 4)
	if _, err := provider.UpTo(ctx, beforeCheckValidation); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := holder.Exec(ctx, `LOCK TABLE public.administration_targets IN ACCESS SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Migrate(ctx, pool, slog.New(slog.DiscardHandler)) }()
	waitFor(t, "the migration to wait for the table lock", func() bool { return adminTargetLockWaiters(t, pool) > 0 })
	waitFor(t, "the migration to give up the lock while the reader still holds it", func() bool { return adminTargetLockWaiters(t, pool) == 0 })
	waitFor(t, "the migration to try again", func() bool { return adminTargetLockWaiters(t, pool) > 0 })
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("migrate after the reader finished: %v", err)
	}
	var old, current bool
	if err := pool.QueryRow(ctx, `SELECT
		EXISTS (SELECT FROM pg_catalog.pg_constraint WHERE conname = 'administration_targets_safe_codes_check'),
		EXISTS (SELECT FROM pg_catalog.pg_constraint WHERE conname = 'administration_targets_result_codes_check' AND convalidated)`).Scan(&old, &current); err != nil {
		t.Fatal(err)
	}
	if old || !current {
		t.Fatalf("old check kept = %v, new check valid = %v", old, current)
	}
}
