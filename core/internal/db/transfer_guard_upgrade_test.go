package db

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// transferGuardVersion is the migration that adds the holder read and the holder-checked release.
const transferGuardVersion = 33

const (
	holdersFunction = "public.app_transferred_repository_holders(bigint,bigint[])"
	releaseFunction = "public.app_release_confirmed_transfers(bigint,bigint[],bigint[])"
	previousRelease = "public.app_release_transferred_repositories(bigint,bigint[])"
)

// The migration adds only the holder read and the holder-checked release, for the worker alone, leaves the
// previous release's function as it was, and its Down removes exactly the two new functions.
func TestTransferGuardMigration(t *testing.T) {
	for _, from := range []int64{0, 28} {
		t.Run(map[int64]string{0: "empty", 28: "populated_version_28"}[from], func(t *testing.T) {
			ctx := t.Context()
			pool, provider := openUpgradeDB(t, 3)
			seed := func() {
				t.Helper()
				if _, err := pool.Exec(ctx, `
					INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization'), (2, 'target', 'Organization'),
					    (3, 'other', 'Organization') ON CONFLICT DO NOTHING;
					INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all'), (12, 2, 'all'), (13, 3, 'all')
					    ON CONFLICT DO NOTHING;
					INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
					VALUES (101, 11, 1, 'moved', 'acme/moved', false, false, false, now()),
					       (102, 13, 3, 'kept', 'other/kept', false, false, false, now()),
					       (104, 12, 2, 'own', 'target/own', false, false, false, now())`); err != nil {
					t.Fatal(err)
				}
			}
			var previous string
			if from > 0 {
				if _, err := provider.UpTo(ctx, from); err != nil {
					t.Fatal(err)
				}
				seed()
				previous = functionSource(t, pool, previousRelease)
			}
			if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
				t.Fatalf("migrate: %v", err)
			}
			if from == 0 {
				seed()
				previous = functionSource(t, pool, previousRelease)
			} else if got := functionSource(t, pool, previousRelease); got != previous {
				t.Fatal("the migration changed the previous release's function")
			}
			for _, fn := range []string{holdersFunction, releaseFunction} {
				var worker, api bool
				if err := pool.QueryRow(ctx, `SELECT has_function_privilege('gitorgasm_worker', $1, 'EXECUTE'),
					has_function_privilege('gitorgasm_api', $1, 'EXECUTE')`, fn).Scan(&worker, &api); err != nil {
					t.Fatal(err)
				}
				if !worker || api {
					t.Fatalf("%s: worker execute = %v, api execute = %v, want only the worker", fn, worker, api)
				}
			}

			rows, err := pool.Query(ctx, `SELECT repository_id, holder_installation FROM public.app_transferred_repository_holders(12, ARRAY[101, 102, 103, 104]::bigint[])`)
			if err != nil {
				t.Fatal(err)
			}
			held, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]int64, error) {
				var h [2]int64
				err := row.Scan(&h[0], &h[1])
				return h, err
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(held) != 2 || held[0] != [2]int64{101, 11} || held[1] != [2]int64{102, 13} {
				t.Fatalf("held = %v, want [[101 11] [102 13]]", held)
			}
			// 102 is held by 13, not by the 11 the caller names, so only 101 goes.
			var affected []int64
			if err := pool.QueryRow(ctx, `SELECT public.app_release_confirmed_transfers(12, ARRAY[101, 102]::bigint[], ARRAY[11, 11]::bigint[])`).Scan(&affected); err != nil {
				t.Fatalf("release: %v", err)
			}
			if len(affected) != 1 || affected[0] != 11 {
				t.Fatalf("affected = %v, want [11]", affected)
			}
			var left []int64
			if err := pool.QueryRow(ctx, `SELECT array_agg(github_id ORDER BY github_id) FROM repositories`).Scan(&left); err != nil {
				t.Fatal(err)
			}
			if len(left) != 2 || left[0] != 102 || left[1] != 104 {
				t.Fatalf("repositories after the release = %v, want [102 104]", left)
			}
			_, err = pool.Exec(ctx, `SELECT public.app_release_confirmed_transfers(12, ARRAY[102]::bigint[], '{}'::bigint[])`)
			if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "22023" {
				t.Fatalf("release without holders: err = %v, want SQLSTATE 22023", err)
			}

			if _, err := provider.DownTo(ctx, transferGuardVersion-1); err != nil {
				t.Fatalf("down: %v", err)
			}
			for _, fn := range []string{holdersFunction, releaseFunction} {
				var exists bool
				if err := pool.QueryRow(ctx, `SELECT to_regprocedure($1) IS NOT NULL`, fn).Scan(&exists); err != nil || exists {
					t.Fatalf("%s after down = %v, %v", fn, exists, err)
				}
			}
			if got := functionSource(t, pool, previousRelease); got != previous {
				t.Fatal("down changed the previous release's function")
			}
			// The previous release keeps working after the Down.
			if _, err := pool.Exec(ctx, `SELECT public.app_release_transferred_repositories(12, ARRAY[102]::bigint[])`); err != nil {
				t.Fatalf("previous release after down: %v", err)
			}
			if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
				t.Fatalf("up again: %v", err)
			}
		})
	}
}

func functionSource(t *testing.T, pool *pgxpool.Pool, signature string) string {
	t.Helper()
	var def string
	if err := pool.QueryRow(t.Context(), `SELECT pg_get_functiondef(to_regprocedure($1))`, signature).Scan(&def); err != nil {
		t.Fatal(err)
	}
	return def
}
