package db

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// concurrentIndex is an application index that a migration builds CONCURRENTLY, with the definition
// pg_get_indexdef reports for it once built.
type concurrentIndex struct {
	name, def string
}

// concurrentIndexes lists every index a migration builds CONCURRENTLY. A build that fails or is cancelled
// leaves an invalid index of the same name, and IF NOT EXISTS skips it on retry, so each start checks them.
var concurrentIndexes = []concurrentIndex{
	{"accounts_login_recent_idx", "CREATE INDEX accounts_login_recent_idx ON public.accounts USING btree (lower(login), updated_at DESC)"},
	{"webhook_deliveries_received_at_idx", "CREATE INDEX webhook_deliveries_received_at_idx ON public.webhook_deliveries USING btree (received_at)"},
	{"score_snapshots_request_key_idx", "CREATE INDEX score_snapshots_request_key_idx ON public.score_snapshots USING btree (installation_id, request_key, generation DESC) WHERE (request_key IS NOT NULL)"},
	{"contribution_dirty_sources_claim_idx", "CREATE INDEX contribution_dirty_sources_claim_idx ON public.contribution_dirty_sources USING btree (installation_id, first_requested_at, repository_id, source_scope) WHERE (quarantined_at IS NULL)"},
	{"contribution_runs_open_idx", "CREATE INDEX contribution_runs_open_idx ON public.contribution_runs USING btree (installation_id, id) WHERE (completed_at IS NULL)"},
}

// indexStateSQL reads each listed index. building is true while another session creates any index on the
// same table: that build holds the table lock a repair needs, and the view hides other roles' index ids.
const indexStateSQL = `SELECT e.name, i.indexrelid IS NOT NULL, COALESCE(i.indisvalid AND i.indisready, false),
	COALESCE(pg_get_indexdef(i.indexrelid), ''),
	COALESCE(EXISTS (
		SELECT FROM pg_stat_progress_create_index p JOIN pg_locks l ON l.pid = p.pid
		WHERE p.pid <> pg_backend_pid() AND p.datid = (SELECT oid FROM pg_database WHERE datname = current_database())
		  AND (p.index_relid = i.indexrelid
		       OR (l.locktype = 'relation' AND l.database = p.datid AND l.relation IN (i.indrelid, i.indexrelid)))
	), false)
FROM unnest($1::text[]) WITH ORDINALITY AS e(name, ord)
LEFT JOIN pg_class c ON c.relname = e.name AND c.relnamespace = 'public'::regnamespace AND c.relkind = 'i'
LEFT JOIN pg_index i ON i.indexrelid = c.oid
ORDER BY e.ord`

// sameIndexDef compares definitions as pg_get_indexdef prints them, ignoring whitespace and the public
// schema on the table, which PostgreSQL versions and search paths may print differently.
func sameIndexDef(got, want string) bool {
	norm := func(def string) string {
		return strings.Replace(strings.Join(strings.Fields(def), " "), " ON public.", " ON ", 1)
	}
	return norm(got) == norm(want)
}

// indexBuildWait bounds how long startup waits for another session's index build on a table whose listed
// index is not usable.
const indexBuildWait = 10 * time.Minute

// waitForIndexBuild pauses between checks while another session builds an index.
func waitForIndexBuild(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Second):
		return nil
	}
}

// ensureIndexes fails unless every listed index is valid, ready and as defined. It rebuilds only a missing
// index or one left invalid by a failed build, and waits while another session builds on the same table.
func ensureIndexes(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, wait func(context.Context) error) error {
	names := make([]string, len(concurrentIndexes))
	for i, ix := range concurrentIndexes {
		names[i] = ix.name
	}
	deadline := time.Now().Add(indexBuildWait)
	repaired, missing := map[string]bool{}, map[string]bool{}
	for {
		rows, err := pool.Query(ctx, indexStateSQL, names)
		if err != nil {
			return fmt.Errorf("check indexes: %w", err)
		}
		var repair, building, mismatched []string
		for i := 0; rows.Next(); i++ {
			var name, def string
			var exists, usable, busy bool
			if err := rows.Scan(&name, &exists, &usable, &def, &busy); err != nil {
				rows.Close()
				return fmt.Errorf("check indexes: %w", err)
			}
			switch want := concurrentIndexes[i].def; {
			case usable && sameIndexDef(def, want):
			case usable:
				mismatched = append(mismatched, fmt.Sprintf("%s is %q, want %q", name, def, want))
			case busy:
				building = append(building, name)
			case repaired[name]:
				rows.Close()
				return fmt.Errorf("index %s is still not valid after it was rebuilt", name)
			default:
				repair = append(repair, name)
				missing[name] = !exists
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("check indexes: %w", err)
		}
		if len(mismatched) > 0 {
			return fmt.Errorf("valid indexes differ from their migrations and were kept: %s", strings.Join(mismatched, "; "))
		}
		for _, name := range repair {
			if err := rebuildIndex(ctx, pool, log, name, missing[name]); err != nil {
				return err
			}
			repaired[name] = true
		}
		if len(building) == 0 {
			if len(repair) == 0 {
				return nil
			}
			continue
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("indexes %s are not valid while another session still builds an index on their table after %s; start again once it finishes",
				strings.Join(building, ", "), indexBuildWait)
		}
		if err := wait(ctx); err != nil {
			return err
		}
	}
}

// rebuildIndex drops an invalid index and builds it again, or builds a missing one. A failed rebuild is left
// for the next start to check, because by then another session may own an index of that name.
func rebuildIndex(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, name string, missing bool) error {
	var def string
	for _, ix := range concurrentIndexes {
		if ix.name == name {
			def = ix.def
		}
	}
	build, ok := strings.CutPrefix(def, "CREATE INDEX ")
	if !ok {
		return fmt.Errorf("index %s: unexpected definition %q", name, def)
	}
	log.Warn("rebuilding index left invalid or missing by an earlier build", "index", name, "missing", missing)
	if !missing {
		if _, err := pool.Exec(ctx, "DROP INDEX CONCURRENTLY IF EXISTS public."+name); err != nil {
			return fmt.Errorf("drop invalid index %s: %w", name, err)
		}
	}
	if _, err := pool.Exec(ctx, "CREATE INDEX CONCURRENTLY "+build); err != nil {
		return fmt.Errorf("rebuild index %s: %w", name, err)
	}
	return nil
}
