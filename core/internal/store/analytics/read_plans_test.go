package analytics_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// seedContributorActivity gives one organization a busy contributor, a rare one, a crowd of
// others, a deleted repository, and a second organization the viewer cannot see.
func seedContributorActivity(t *testing.T) *pgxpool.Pool {
	t.Helper()
	owner := testdb.New(t)
	if _, err := owner.Exec(t.Context(), `
INSERT INTO users(id,github_id,login) OVERRIDING SYSTEM VALUE VALUES(1,1,'alice'),(2,2,'bob');
INSERT INTO accounts(github_id,login,type) VALUES(100,'acme','Organization'),(200,'other','Organization');
INSERT INTO installations(github_id,account_id,repository_selection) VALUES(10,100,'all'),(20,200,'all');
INSERT INTO user_installations(user_id,installation_id) VALUES(1,10),(2,20);
INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at)
SELECT 100+g,10,100,'repo'||g,'acme/repo'||g,false,false,false,now() FROM generate_series(1,6) g;
INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at,deleted_at)
VALUES(107,10,100,'gone','acme/gone',false,false,false,now(),now());
INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at)
SELECT 200+g,20,200,'repo'||g,'other/repo'||g,false,false,false,now() FROM generate_series(1,3) g;
INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,metadata)
SELECT 10,101+(g%6),'p'||g,7,'busy',(ARRAY['commit','pr_open','review'])[1+g%3],
	timestamptz '2026-12-31' - (g%180)*interval '1 day' - (g%24)*interval '1 hour',false,
	CASE WHEN g%3=0 THEN jsonb_build_object('additions',g%7,'deletions',g%5) ELSE '{}'::jsonb END
FROM generate_series(1,4000) g;
INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,metadata)
SELECT 10,101+(g%6),'r'||g,8,'rare','commit',timestamptz '2026-12-31' - (g*11)*interval '1 day',false,
	jsonb_build_object('additions',g,'deletions',1)
FROM generate_series(1,15) g;
INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot)
SELECT 10,101+(g%6),'o'||g,1000+(g%40),'u'||(g%40),'commit',timestamptz '2026-12-31' - (g%180)*interval '1 day',false
FROM generate_series(1,2000) g;
INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot)
VALUES(10,107,'g1',8,'rare','commit','2026-12-30',false),(10,107,'g2',2001,'gone','commit','2026-12-30',false);
INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot)
SELECT 20,201+(g%3),'x'||g,CASE WHEN g%2=0 THEN 8 ELSE 3000 END,'elsewhere','commit',timestamptz '2026-12-31' - (g%180)*interval '1 day',false
FROM generate_series(1,3000) g;
INSERT INTO contribution_daily_rollups(installation_id,repository_id,user_id,day,kind,is_bot,event_count,additions,deletions)
SELECT installation_id,repository_id,user_id,(occurred_at AT TIME ZONE 'UTC')::date,kind,is_bot,count(*),0,0
FROM contribution_events GROUP BY 1,2,3,4,5,6;
ANALYZE;`); err != nil {
		t.Fatal(err)
	}
	return owner
}

// recorder keeps each statement a store function sends, so its cached plan can be inspected.
type recorder struct {
	store.DBTX
	sql  []string
	args [][]any
}

func (r *recorder) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	r.sql, r.args = append(r.sql, sql), append(r.args, args)
	return r.DBTX.Query(ctx, sql, args...)
}

func (r *recorder) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	r.sql, r.args = append(r.sql, sql), append(r.args, args)
	return r.DBTX.QueryRow(ctx, sql, args...)
}

func literal(t *testing.T, v any) string {
	t.Helper()
	switch v := v.(type) {
	case int64:
		return fmt.Sprint(v)
	case time.Time:
		return "'" + v.Format(time.RFC3339Nano) + "'"
	default:
		t.Fatalf("unsupported argument %T", v)
		return ""
	}
}

// genericPlan explains sql as the generic plan a reused prepared statement runs.
func genericPlan(t *testing.T, tx pgx.Tx, sql string, args []any) string {
	t.Helper()
	ctx := t.Context()
	if _, err := tx.Exec(ctx, "SET LOCAL plan_cache_mode = force_generic_plan"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "PREPARE plan_probe AS "+sql); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = tx.Exec(ctx, "DEALLOCATE plan_probe") }()
	values := make([]string, len(args))
	for i, arg := range args {
		values[i] = literal(t, arg)
	}
	rows, err := tx.Query(ctx, "EXPLAIN (COSTS OFF) EXECUTE plan_probe("+strings.Join(values, ",")+")")
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

func TestContributorReadsKeepUserIndexInGenericPlans(t *testing.T) {
	owner := seedContributorActivity(t)
	api := testdb.API(t, owner)
	ctx := t.Context()
	from, to := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	err := store.WithInstallationReadOnly(ctx, api, testdb.Session(t, owner, 1, 10), 10, func(tx pgx.Tx) error {
		rec := &recorder{DBTX: tx}
		if _, err := analytics.ReadTotals(ctx, rec, 10, 1, 8, from, to); err != nil {
			return err
		}
		if _, err := analytics.LastActivity(ctx, rec, 10, 1, 8); err != nil {
			return err
		}
		if len(rec.sql) != 2 {
			return fmt.Errorf("recorded %d statements", len(rec.sql))
		}
		if plan := genericPlan(t, tx, rec.sql[0], rec.args[0]); !strings.Contains(plan, "contribution_events_user_time_idx") {
			t.Errorf("contributor totals generic plan skips the contributor index:\n%s", plan)
		}
		if plan := genericPlan(t, tx, rec.sql[1], rec.args[1]); !strings.Contains(plan, "contribution_daily_rollups_user_time_idx") {
			t.Errorf("contributor last activity generic plan skips the contributor index:\n%s", plan)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The single-statement reads these replaced, where contributor 0 meant the whole organization.
const (
	referenceTotals = `SELECT e.kind, count(*)::bigint AS event_count,
	COALESCE(sum((e.metadata->>'additions')::bigint), 0)::bigint AS additions,
	COALESCE(sum((e.metadata->>'deletions')::bigint), 0)::bigint AS deletions
FROM contribution_events e
JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
JOIN session_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = $1
WHERE e.installation_id = $2
	AND ($3::bigint = 0 OR e.user_id = $3)
	AND e.occurred_at >= $4::timestamptz AND e.occurred_at < $5::timestamptz
GROUP BY e.kind`
	referenceLastActivity = `SELECT (d.day::timestamp AT TIME ZONE 'UTC')::timestamptz AS day
FROM contribution_daily_rollups d
JOIN repositories r ON r.installation_id = d.installation_id AND r.github_id = d.repository_id AND r.deleted_at IS NULL
JOIN installations i ON i.github_id = d.installation_id AND i.deleted_at IS NULL
JOIN session_installations ui ON ui.installation_id = d.installation_id AND ui.user_id = $1
WHERE d.installation_id = $2 AND ($3::bigint = 0 OR d.user_id = $3)
ORDER BY d.day DESC LIMIT 1`
)

func TestSplitReadsMatchSingleStatementReads(t *testing.T) {
	owner := seedContributorActivity(t)
	api := testdb.API(t, owner)
	ctx := t.Context()
	end := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	windows := [][2]time.Time{
		{end.AddDate(0, 0, -30), end},
		{end.AddDate(0, 0, -180), end},
		{time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
		{end.AddDate(0, 0, -3).Add(5*time.Hour + 7*time.Nanosecond), end.AddDate(0, 0, -1).Add(time.Nanosecond)},
		{end.AddDate(-3, 0, 0), end.AddDate(-2, 0, 0)},
		{end, end},
	}
	// 0 is the organization; 7 busy, 8 rare (also elsewhere and in a deleted repository),
	// 9 absent, 2001 only in a deleted repository, 3000 only in another organization.
	contributors := []int64{0, 7, 8, 9, 2001, 3000}
	// Viewer 2 has no grant to installation 10, so every read must come back empty.
	sessions := map[int64]store.Principal{1: testdb.Session(t, owner, 1, 10), 2: testdb.Session(t, owner, 2, 20)}
	for _, viewer := range []int64{1, 2} {
		err := store.WithInstallationReadOnly(ctx, api, sessions[viewer], 10, func(tx pgx.Tx) error {
			for _, contributor := range contributors {
				want, err := referenceLast(ctx, tx, viewer, contributor)
				if err != nil {
					return err
				}
				got, err := analytics.LastActivity(ctx, tx, 10, viewer, contributor)
				if err != nil {
					return err
				}
				if fmt.Sprint(got) != fmt.Sprint(want) {
					t.Errorf("viewer %d contributor %d last activity = %v, want %v", viewer, contributor, got, want)
				}
				for _, w := range windows {
					want, err := referenceTotalsFor(ctx, tx, viewer, contributor, w[0], w[1])
					if err != nil {
						return err
					}
					got, err := analytics.ReadTotals(ctx, tx, 10, viewer, contributor, w[0], w[1])
					if err != nil {
						return err
					}
					if fmt.Sprint(got) != fmt.Sprint(want) {
						t.Errorf("viewer %d contributor %d window %v totals = %v, want %v", viewer, contributor, w, got, want)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// The fixture must exercise real rows, not only empty results.
	err := store.WithInstallationReadOnly(ctx, api, testdb.Session(t, owner, 1, 10), 10, func(tx pgx.Tx) error {
		for _, contributor := range []int64{0, 7, 8} {
			got, err := analytics.ReadTotals(ctx, tx, 10, 1, contributor, windows[1][0], windows[1][1])
			if err != nil {
				return err
			}
			if got.Counts["commit"] == 0 || got.Additions == 0 {
				t.Errorf("contributor %d has no visible commits or additions: %v", contributor, got)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func referenceLast(ctx context.Context, tx pgx.Tx, viewer, contributor int64) (*time.Time, error) {
	var day time.Time
	err := tx.QueryRow(ctx, referenceLastActivity, viewer, int64(10), contributor).Scan(&day)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	utc := day.UTC()
	return &utc, nil
}

func referenceTotalsFor(ctx context.Context, tx pgx.Tx, viewer, contributor int64, from, to time.Time) (analytics.Totals, error) {
	out := analytics.Totals{Counts: analytics.EmptyCounts()}
	rows, err := tx.Query(ctx, referenceTotals, viewer, int64(10), contributor, ceilMicro(from), ceilMicro(to))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var count, additions, deletions int64
		if err := rows.Scan(&kind, &count, &additions, &deletions); err != nil {
			return out, err
		}
		out.Counts[kind] = count
		out.Additions += additions
		out.Deletions += deletions
	}
	return out, rows.Err()
}

// ceilMicro mirrors the store's rounding of nanosecond bounds up to PostgreSQL microseconds.
func ceilMicro(t time.Time) time.Time {
	if rounded := t.Truncate(time.Microsecond); rounded.Before(t) {
		return rounded.Add(time.Microsecond)
	}
	return t
}
