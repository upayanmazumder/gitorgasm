package db

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// indexState reads an index by name: its oid, whether it is valid and ready, and its definition.
func indexState(t *testing.T, pool *pgxpool.Pool, name string) (oid uint32, usable bool, def string) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT c.oid, i.indisvalid AND i.indisready, pg_get_indexdef(c.oid)
		FROM pg_class c JOIN pg_index i ON i.indexrelid = c.oid
		WHERE c.relname = $1 AND c.relnamespace = 'public'::regnamespace`, name).Scan(&oid, &usable, &def); err != nil {
		t.Fatalf("index %s: %v", name, err)
	}
	return oid, usable, def
}

// requireListedIndexes checks that every concurrently built index is valid, ready and as its migration defines.
func requireListedIndexes(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for _, ix := range concurrentIndexes {
		if _, usable, def := indexState(t, pool, ix.name); !usable || !sameIndexDef(def, ix.def) {
			t.Fatalf("index %s usable=%v definition %q", ix.name, usable, def)
		}
	}
}

// holdSnapshot opens a transaction whose snapshot a concurrent index build must wait for.
func holdSnapshot(t *testing.T, pool *pgxpool.Pool) *pgxpool.Conn {
	t.Helper()
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Release)
	if _, err := conn.Exec(t.Context(), `BEGIN ISOLATION LEVEL REPEATABLE READ; SELECT 1`); err != nil {
		t.Fatal(err)
	}
	return conn
}

// startBlockedBuild runs a concurrent index build on its own connection and returns once PostgreSQL reports it
// in progress, behind the held snapshot. The build's outcome arrives on the returned channel.
func startBlockedBuild(t *testing.T, pool *pgxpool.Pool, name, statement string) (pid uint32, done <-chan error) {
	t.Helper()
	ctx := t.Context()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Release)
	if err := conn.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := conn.Exec(context.WithoutCancel(ctx), statement)
		result <- err
	}()
	for {
		var waiting bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_progress_create_index p JOIN pg_class c ON c.oid = p.index_relid
			WHERE p.pid = $1 AND c.relname = $2 AND p.phase LIKE 'waiting%')`, pid, name).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return pid, result
		}
		select {
		case err := <-result:
			t.Fatalf("build of %s ended before it waited: %v", name, err)
		default:
		}
		if _, err := pool.Exec(ctx, `SELECT pg_sleep(0.01)`); err != nil {
			t.Fatal(err)
		}
	}
}

// isQueryCanceled reports whether err is PostgreSQL's query_canceled error.
func isQueryCanceled(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "57014"
}

// A concurrent build of migration 28 that failed on duplicate data leaves an invalid index of the same name;
// the retry of the migration skips it, and startup rebuilds it with the migration's definition.
func TestMigrateRebuildsAnIndexLeftInvalidByAFailedBuild(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 3)
	if _, err := provider.UpTo(ctx, 27); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all');
		INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		    VALUES (11, 1, 'a', '{}'), (11, 1, 'b', '{}');`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE UNIQUE INDEX CONCURRENTLY score_snapshots_request_key_idx ON public.score_snapshots (installation_id)`); err == nil {
		t.Fatal("the failing build succeeded")
	}
	if _, usable, _ := indexState(t, pool, "score_snapshots_request_key_idx"); usable {
		t.Fatal("setup left a valid index")
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("retry of migration 28: %v", err)
	}
	requireListedIndexes(t, pool)
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = 11`).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("snapshots after the rebuild = %d, %v", rows, err)
	}
}

// A concurrent build of migration 3 that was cancelled while it waited leaves an invalid index; the next
// migration run ends with a valid one.
func TestMigrateRebuildsAnIndexLeftByACancelledBuild(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 5)
	if _, err := provider.UpTo(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization')`); err != nil {
		t.Fatal(err)
	}
	snapshot := holdSnapshot(t, pool)
	pid, done := startBlockedBuild(t, pool, "accounts_login_recent_idx",
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS accounts_login_recent_idx ON accounts (lower(login), updated_at DESC)`)
	if _, err := pool.Exec(ctx, `SELECT pg_cancel_backend($1)`, pid); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !isQueryCanceled(err) {
		t.Fatalf("cancelled build: %v", err)
	}
	if _, err := snapshot.Exec(ctx, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if _, usable, _ := indexState(t, pool, "accounts_login_recent_idx"); usable {
		t.Fatal("setup left a valid index")
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("migrate after the cancelled build: %v", err)
	}
	requireListedIndexes(t, pool)
}

// Valid indexes keep their oids across migration runs, and another session's unfinished build of an
// unrelated index neither fails startup nor is touched.
func TestMigrateLeavesValidIndexesAndUnrelatedBuildsAlone(t *testing.T) {
	ctx := t.Context()
	pool, _ := openUpgradeDB(t, 5)
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	requireListedIndexes(t, pool)
	before := map[string]uint32{}
	for _, ix := range concurrentIndexes {
		before[ix.name], _, _ = indexState(t, pool, ix.name)
	}
	snapshot := holdSnapshot(t, pool)
	_, done := startBlockedBuild(t, pool, "contribution_runs_window_test_idx",
		`CREATE INDEX CONCURRENTLY contribution_runs_window_test_idx ON public.contribution_runs (window_end)`)
	unrelated, usable, _ := indexState(t, pool, "contribution_runs_window_test_idx")
	if usable {
		t.Fatal("the unfinished build is already valid")
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("migrate during an unrelated build: %v", err)
	}
	for _, ix := range concurrentIndexes {
		if oid, _, _ := indexState(t, pool, ix.name); oid != before[ix.name] {
			t.Fatalf("index %s was rebuilt", ix.name)
		}
	}
	if oid, usable, _ := indexState(t, pool, "contribution_runs_window_test_idx"); oid != unrelated || usable {
		t.Fatalf("unrelated build changed: same oid %v, valid %v", oid == unrelated, usable)
	}
	if _, err := snapshot.Exec(ctx, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("unrelated build: %v", err)
	}
	if _, usable, _ := indexState(t, pool, "contribution_runs_window_test_idx"); !usable {
		t.Fatal("unrelated build did not finish")
	}
}

// A valid index whose definition differs from its migration fails startup by name and is kept.
func TestMigrateRefusesAValidIndexWithAnotherDefinition(t *testing.T) {
	ctx := t.Context()
	pool, _ := openUpgradeDB(t, 3)
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DROP INDEX public.contribution_runs_open_idx;
		CREATE INDEX contribution_runs_open_idx ON public.contribution_runs (installation_id)`); err != nil {
		t.Fatal(err)
	}
	oid, _, _ := indexState(t, pool, "contribution_runs_open_idx")
	err := Migrate(ctx, pool, slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), "contribution_runs_open_idx") {
		t.Fatalf("migrate with a changed index: %v", err)
	}
	if kept, usable, _ := indexState(t, pool, "contribution_runs_open_idx"); kept != oid || !usable {
		t.Fatal("the valid index was replaced")
	}
}

// While another session builds a listed index, startup waits for that build instead of replacing it.
func TestEnsureIndexesWaitsForAnotherSessionsBuildOfAListedIndex(t *testing.T) {
	ctx := t.Context()
	pool, _ := openUpgradeDB(t, 5)
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DROP INDEX public.contribution_runs_open_idx`); err != nil {
		t.Fatal(err)
	}
	snapshot := holdSnapshot(t, pool)
	_, done := startBlockedBuild(t, pool, "contribution_runs_open_idx",
		`CREATE INDEX CONCURRENTLY contribution_runs_open_idx ON public.contribution_runs (installation_id, id) WHERE completed_at IS NULL`)
	building, _, _ := indexState(t, pool, "contribution_runs_open_idx")
	waits := 0
	wait := func(context.Context) error {
		waits++
		if waits == 1 {
			if _, err := snapshot.Exec(ctx, `COMMIT`); err != nil {
				return err
			}
			return <-done
		}
		return nil
	}
	if err := ensureIndexes(ctx, pool, slog.New(slog.DiscardHandler), wait); err != nil {
		t.Fatal(err)
	}
	if waits != 1 {
		t.Fatalf("waits = %d, want 1", waits)
	}
	if oid, usable, _ := indexState(t, pool, "contribution_runs_open_idx"); oid != building || !usable {
		t.Fatalf("kept the other session's build = %v, valid = %v", oid == building, usable)
	}
}

// A listed index that is missing after the migrations ran is built again.
func TestMigrateBuildsAMissingListedIndex(t *testing.T) {
	ctx := t.Context()
	pool, _ := openUpgradeDB(t, 3)
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DROP INDEX public.webhook_deliveries_received_at_idx`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	requireListedIndexes(t, pool)
}

// Definitions match across whitespace and the public schema on the table, and differ on anything else.
func TestSameIndexDef(t *testing.T) {
	want := "CREATE INDEX contribution_runs_open_idx ON public.contribution_runs USING btree (installation_id, id) WHERE (completed_at IS NULL)"
	for got, same := range map[string]bool{
		want: true,
		"CREATE INDEX contribution_runs_open_idx ON contribution_runs USING btree (installation_id, id) WHERE (completed_at IS NULL)":               true,
		"CREATE INDEX  contribution_runs_open_idx\n ON public.contribution_runs USING btree (installation_id, id)\n WHERE (completed_at IS NULL) ":  true,
		"CREATE INDEX contribution_runs_open_idx ON public.contribution_runs USING btree (installation_id) WHERE (completed_at IS NULL)":            false,
		"CREATE UNIQUE INDEX contribution_runs_open_idx ON public.contribution_runs USING btree (installation_id, id) WHERE (completed_at IS NULL)": false,
		"CREATE INDEX contribution_runs_open_idx ON other.contribution_runs USING btree (installation_id, id) WHERE (completed_at IS NULL)":         false,
	} {
		if sameIndexDef(got, want) != same {
			t.Errorf("sameIndexDef(%q) = %v, want %v", got, !same, same)
		}
	}
}

// Every index that a migration's Up builds concurrently is listed, so a new one cannot miss the check.
func TestConcurrentIndexesListsEveryConcurrentBuild(t *testing.T) {
	build := regexp.MustCompile(`(?i)CREATE\s+(?:UNIQUE\s+)?INDEX\s+CONCURRENTLY\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:public\.)?(\w+)`)
	listed := map[string]bool{}
	for _, ix := range concurrentIndexes {
		listed[ix.name] = true
	}
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	built := map[string]bool{}
	for _, file := range files {
		body, err := fs.ReadFile(migrations, file)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(body), "-- +goose Down")
		for _, m := range build.FindAllStringSubmatch(up, -1) {
			built[m[1]] = true
			if !listed[m[1]] {
				t.Errorf("%s builds %s concurrently, but concurrentIndexes does not list it", file, m[1])
			}
		}
	}
	for name := range listed {
		if !built[name] {
			t.Errorf("concurrentIndexes lists %s, which no migration builds concurrently", name)
		}
	}
}
