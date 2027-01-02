package db

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The previous release's checkpoint and publication statements, copied from its store queries.
const (
	previousSaveRunRepositoryProgress = `UPDATE contribution_run_repositories SET phase = $3::text, next_url = '',
		item_id = '', nested_step = '', nested_url = '', nested_state = $4::jsonb,
		completed_scopes = ARRAY(SELECT DISTINCT scope FROM unnest(completed_scopes || '{}'::text[]) scope ORDER BY scope),
		completed_kinds = ARRAY(SELECT DISTINCT kind FROM unnest(completed_kinds || '{}'::text[]) kind ORDER BY kind)
		WHERE run_id = $1 AND repository_id = $2`
	previousDeleteReplacedEvents = `DELETE FROM contribution_events e USING contribution_run_repositories rr
		WHERE rr.run_id = $1 AND e.installation_id = $2 AND e.repository_id = rr.repository_id
		AND rr.repository_id = ANY($3::bigint[])
		AND ($4::boolean OR (e.kind = 'commit' AND e.occurred_at >= rr.commits_since AND e.occurred_at < now())
		     OR e.source_scope = ANY(rr.completed_scopes) OR e.kind = ANY(rr.completed_kinds))
		AND NOT EXISTS (SELECT 1 FROM staged_contributions s WHERE s.run_id = rr.run_id AND s.repository_id = e.repository_id AND s.event_id = e.event_id)`
	previousMarkRepositoriesPublished = `UPDATE contribution_run_repositories SET published_at = clock_timestamp()
		WHERE run_id = $1 AND repository_id = ANY($2::bigint[])`
	previousResetRunRepository = `UPDATE contribution_run_repositories SET phase = 'skipped', next_url = '',
		item_id = '', nested_step = '', nested_url = '', nested_state = '{}', completed_scopes = '{}', completed_kinds = '{}'
		WHERE run_id = $1 AND repository_id = $2`
	// This release's checkpoint keeps kept_scopes and its publication declares that it honours them.
	currentSaveKeptScopes = `UPDATE contribution_run_repositories SET phase = $3::text,
		nested_state = ($4::jsonb - 'kept_scopes') || jsonb_build_object('kept_scopes', to_jsonb(ARRAY(SELECT DISTINCT scope
			FROM unnest(ARRAY(SELECT jsonb_array_elements_text(COALESCE(nested_state->'kept_scopes', '[]'))) || $5::text[]) scope ORDER BY scope)))
		WHERE run_id = $1 AND repository_id = $2`
	currentDeleteReplacedEvents = `DELETE FROM contribution_events e USING contribution_run_repositories rr
		WHERE rr.run_id = $1 AND e.installation_id = $2 AND e.repository_id = rr.repository_id
		AND rr.repository_id = ANY($3::bigint[]) AND NOT COALESCE(rr.nested_state->'kept_scopes' @> jsonb_build_array(e.source_scope), false)`
	currentMarkRepositoriesPublished = `UPDATE contribution_run_repositories rr SET published_at = clock_timestamp()
		FROM (SELECT set_config('gitorgasm.kept_scopes', 'honoured', true) AS kept_scopes) honoured
		WHERE rr.run_id = $1 AND rr.repository_id = ANY($2::bigint[]) AND honoured.kept_scopes = 'honoured'`
)

// A previous-release worker that resumes a full pass after a rollback cannot drop the scopes this release kept,
// neither in a checkpoint nor in its publication, so the kept issue's events survive it.
func TestPreviousReleaseCannotDropKeptScopes(t *testing.T) {
	ctx := t.Context()
	pool, provider := openUpgradeDB(t, 3)
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatal(err)
	}
	var runID int64
	if err := pool.QueryRow(ctx, `
		WITH a AS (INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization')),
		i AS (INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all')),
		r AS (INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		    VALUES (101, 11, 1, 'repo', 'acme/repo', false, false, false, now()))
		SELECT 1`).Scan(new(int)); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO contribution_runs (installation_id, window_end, started_at, input_version, full_history)
		VALUES (11, now(), now(), 3, true) RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase)
		VALUES ($1, 101, now(), now(), 'issues')`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		    VALUES (11, 101, 'issue-5-open', 1, 'alice', 'issue_open', now(), false, 'issue:5'),
		           (11, 101, 'issue-6-open', 1, 'alice', 'issue_open', now(), false, 'issue:6')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	// This release keeps issue:5, which its pass could not place.
	if _, err := pool.Exec(ctx, currentSaveKeptScopes, runID, 101, "issues", `{"page":2}`, []string{"issue:5"}); err != nil {
		t.Fatalf("current checkpoint: %v", err)
	}
	// The previous release resumes and checkpoints its own nested state, then its finished phase.
	for _, phase := range []string{"issues", "done"} {
		if _, err := pool.Exec(ctx, previousSaveRunRepositoryProgress, runID, 101, phase, `{}`); !refusedKeptScopes(err) {
			t.Fatalf("previous checkpoint to %s: %v; want it refused", phase, err)
		}
	}
	// This release finished collecting; the previous release publishes the repository.
	if _, err := pool.Exec(ctx, currentSaveKeptScopes, runID, 101, "done", `{}`, []string{}); err != nil {
		t.Fatalf("current done checkpoint: %v", err)
	}
	if err := previousPublication(ctx, pool, runID); !refusedKeptScopes(err) {
		t.Fatalf("previous publication: %v; want it refused", err)
	}
	requireEvents(t, pool, "issue-5-open,issue-6-open")
	// A reset to skipped publishes nothing, so both releases may still clear the state.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, previousResetRunRepository, runID, 101); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	// This release's publication replaces issue:6 and keeps issue:5.
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, currentDeleteReplacedEvents, runID, 11, []int64{101}); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, currentMarkRepositoriesPublished, runID, []int64{101}); err != nil {
		t.Fatalf("current publication: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	requireEvents(t, pool, "issue-5-open")
	requireKeptScopesGuard(t, pool, true)
	if _, err := provider.DownTo(ctx, 30); err != nil {
		t.Fatalf("down to 30: %v", err)
	}
	requireKeptScopesGuard(t, pool, false)
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("up again: %v", err)
	}
	requireKeptScopesGuard(t, pool, true)
}

// A repository without kept scopes is checkpointed and published by the previous release as before, also on an empty database.
func TestKeptScopesGuardLeavesOtherRepositoriesAlone(t *testing.T) {
	ctx := t.Context()
	pool, _ := openUpgradeDB(t, 3)
	if err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	requireKeptScopesGuard(t, pool, true)
	var runID int64
	if err := pool.QueryRow(ctx, `
		WITH a AS (INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization')),
		i AS (INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all')),
		r AS (INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		    VALUES (101, 11, 1, 'repo', 'acme/repo', false, false, false, now()))
		SELECT 1`).Scan(new(int)); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO contribution_runs (installation_id, window_end, started_at, input_version, full_history)
		VALUES (11, now(), now(), 3, true) RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase)
		VALUES ($1, 101, now(), now(), 'issues')`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, previousSaveRunRepositoryProgress, runID, 101, "done", `{"page":3}`); err != nil {
		t.Fatalf("previous checkpoint: %v", err)
	}
	if err := previousPublication(ctx, pool, runID); err != nil {
		t.Fatalf("previous publication: %v", err)
	}
}

func previousPublication(ctx context.Context, pool *pgxpool.Pool, runID int64) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, previousDeleteReplacedEvents, runID, 11, []int64{101}, true); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, previousMarkRepositoriesPublished, runID, []int64{101}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func refusedKeptScopes(err error) bool {
	return err != nil && strings.Contains(err.Error(), "kept scopes") && strings.Contains(err.Error(), "SQLSTATE 55000")
}

func requireEvents(t *testing.T, pool *pgxpool.Pool, want string) {
	t.Helper()
	var got string
	if err := pool.QueryRow(t.Context(), `SELECT COALESCE(string_agg(event_id, ',' ORDER BY event_id), '') FROM contribution_events`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

func requireKeptScopesGuard(t *testing.T, pool *pgxpool.Pool, want bool) {
	t.Helper()
	var trigger, function bool
	if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_trigger WHERE tgname = 'keep_kept_scopes'),
		to_regprocedure('public.keep_kept_scopes()') IS NOT NULL`).Scan(&trigger, &function); err != nil {
		t.Fatal(err)
	}
	if trigger != want || function != want {
		t.Fatalf("guard trigger=%v function=%v, want %v", trigger, function, want)
	}
}
