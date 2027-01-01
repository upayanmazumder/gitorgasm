package analytics_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// countingTx counts the statements a read sends.
type countingTx struct {
	store.DBTX
	statements int
}

func (c *countingTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	c.statements++
	return c.DBTX.Exec(ctx, sql, args...)
}

func (c *countingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.statements++
	return c.DBTX.Query(ctx, sql, args...)
}

func (c *countingTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.statements++
	return c.DBTX.QueryRow(ctx, sql, args...)
}

func seedPublicActivity(t *testing.T, owner *pgxpool.Pool) {
	t.Helper()
	if _, err := owner.Exec(t.Context(), `
INSERT INTO accounts(github_id,login,type) VALUES(100,'acme','Organization'),(200,'org','Organization');
INSERT INTO installations(github_id,account_id,repository_selection) VALUES(10,100,'all'),(20,200,'all');
INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at) VALUES
	(101,10,100,'repo','acme/repo',false,false,false,now()),
	(102,10,100,'moved','acme/moved',false,false,false,now()),
	(103,10,100,'hidden','acme/hidden',true,false,false,now()),
	(104,10,100,'gone','acme/gone',false,false,false,now()),
	(201,20,200,'repo','org/repo',false,false,false,now());
INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot) VALUES
	(10,101,'a1',1,'old-alice','commit',now()-interval '3 days',false),
	(10,101,'a2',1,'alice','review',now()-interval '1 day',false),
	(10,101,'a3',2,'bob','commit',now()-interval '2 days',false),
	(10,101,'a4',3,'carol','commit',now()-interval '40 days',false),
	(10,102,'m1',2,'bob','pr_open',now()-interval '2 days',false),
	(10,103,'h1',4,'dave','commit',now()-interval '2 days',false),
	(10,104,'g1',5,'erin','issue_open',now()-interval '2 days',false),
	(20,201,'f1',6,'frank','commit',now()-interval '2 days',false);`); err != nil {
		t.Fatal(err)
	}
}

type publicView struct {
	activity analytics.PublicActivity
	repos    int64
	events   int
}

// readPublic reads as the API login bound to the public view of installation 10.
func readPublic(t *testing.T, api *pgxpool.Pool) publicView {
	t.Helper()
	var out publicView
	from, to := analytics.PublicActivityWindow(time.Now())
	if err := store.WithPublic(t.Context(), api, 10, 5*time.Second, func(tx pgx.Tx) error {
		overview, err := analytics.ReadPublicOverview(t.Context(), tx, 10, &from, &to)
		if err != nil {
			return err
		}
		out.activity, out.repos = overview.PublicActivity, overview.RepositoryCount
		return tx.QueryRow(t.Context(), `SELECT count(*) FROM contribution_events`).Scan(&out.events)
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReadPublicActivityReadsOneStatement(t *testing.T) {
	owner := testdb.New(t)
	seedPublicActivity(t, owner)
	api := testdb.API(t, owner)
	from, to := analytics.PublicActivityWindow(time.Now())
	if err := store.WithPublic(t.Context(), api, 10, 5*time.Second, func(tx pgx.Tx) error {
		counter := &countingTx{DBTX: tx}
		activity, err := analytics.ReadPublicActivity(t.Context(), counter, 10, from, to)
		if err != nil {
			return err
		}
		if counter.statements != 1 {
			t.Fatalf("public activity used %d statements; want 1", counter.statements)
		}
		if activity.ActiveContributors != 3 || activity.Counts["commit"] != 2 || activity.Counts["pr_open"] != 1 ||
			activity.Counts["review"] != 1 || activity.Counts["issue_open"] != 1 || activity.Counts["pr_close_no_merge"] != 0 {
			t.Fatalf("public activity = %+v", activity)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPublicActivityFollowsVisibilityTransitions(t *testing.T) {
	owner := testdb.New(t)
	seedPublicActivity(t, owner)
	api := testdb.API(t, owner)
	exec := func(sql string) {
		t.Helper()
		if _, err := owner.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	check := func(label string, repos int64, events int, active int64, counts map[string]int64, top []analytics.TopContributor) {
		t.Helper()
		got := readPublic(t, api)
		if got.repos != repos || got.events != events || got.activity.ActiveContributors != active {
			t.Fatalf("%s: repos=%d events=%d active=%d; want %d %d %d", label, got.repos, got.events, got.activity.ActiveContributors, repos, events, active)
		}
		for kind, want := range analytics.EmptyCounts() {
			if got.activity.Counts[kind] != want+counts[kind] {
				t.Fatalf("%s: %s = %d; want %d", label, kind, got.activity.Counts[kind], counts[kind])
			}
		}
		if len(got.activity.TopContributors) != len(top) {
			t.Fatalf("%s: top = %+v; want %+v", label, got.activity.TopContributors, top)
		}
		for i := range top {
			if got.activity.TopContributors[i] != top[i] {
				t.Fatalf("%s: top = %+v; want %+v", label, got.activity.TopContributors, top)
			}
		}
	}

	check("live", 3, 6, 3, map[string]int64{"commit": 2, "review": 1, "pr_open": 1, "issue_open": 1},
		[]analytics.TopContributor{{UserID: 1, UserLogin: "alice", EventCount: 2}, {UserID: 2, UserLogin: "bob", EventCount: 2}, {UserID: 5, UserLogin: "erin", EventCount: 1}})
	exec(`UPDATE repositories SET private = true WHERE github_id = 104`)
	check("privatized", 2, 5, 2, map[string]int64{"commit": 2, "review": 1, "pr_open": 1},
		[]analytics.TopContributor{{UserID: 1, UserLogin: "alice", EventCount: 2}, {UserID: 2, UserLogin: "bob", EventCount: 2}})
	exec(`UPDATE repositories SET installation_id = 20 WHERE github_id = 102`)
	check("transferred", 1, 4, 2, map[string]int64{"commit": 2, "review": 1},
		[]analytics.TopContributor{{UserID: 1, UserLogin: "alice", EventCount: 2}, {UserID: 2, UserLogin: "bob", EventCount: 1}})
	exec(`UPDATE repositories SET private = false, deleted_at = now() WHERE github_id = 104`)
	check("deleted repository", 1, 4, 2, map[string]int64{"commit": 2, "review": 1},
		[]analytics.TopContributor{{UserID: 1, UserLogin: "alice", EventCount: 2}, {UserID: 2, UserLogin: "bob", EventCount: 1}})
	exec(`UPDATE installations SET suspended_at = now() WHERE github_id = 10`)
	check("suspended", 0, 0, 0, nil, nil)
	exec(`UPDATE installations SET suspended_at = NULL, deleted_at = now() WHERE github_id = 10`)
	check("deleted installation", 0, 0, 0, nil, nil)
}

func TestWorkerPublicActivityExcludesPrivateRepositories(t *testing.T) {
	owner := testdb.New(t)
	seedPublicActivity(t, owner)
	worker := testdb.Worker(t, owner)
	from, to := analytics.PublicActivityWindow(time.Now())
	if err := store.WithWorker(t.Context(), worker, 10, func(tx pgx.Tx) error {
		activity, err := analytics.ReadPublicActivity(t.Context(), tx, 10, from, to)
		if err != nil {
			return err
		}
		if activity.ActiveContributors != 3 || activity.Counts["commit"] != 2 || len(activity.TopContributors) != 3 {
			t.Fatalf("worker public activity = %+v", activity)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
