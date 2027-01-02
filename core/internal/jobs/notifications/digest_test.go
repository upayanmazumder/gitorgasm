package notifications

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/push"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// seedOrg stores an organization installation with one member who may receive its notifications.
func seedOrg(t *testing.T, owner *pgxpool.Pool, installationID, accountID, userGitHubID int64, login string) int64 {
	t.Helper()
	ctx := t.Context()
	inst := &models.Installation{ID: installationID, RepositorySelection: "all",
		Account: &models.Account{ID: accountID, Login: login, Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, inst); err != nil {
		t.Fatal(err)
	}
	id, err := identity.UpsertUser(ctx, owner, &models.User{ID: userGitHubID, Login: login + "-member"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, owner, id, []int64{installationID}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO organization_members (installation_id, github_user_id, login, role)
		VALUES ($1, $2, $3, 'member')`, installationID, userGitHubID, login+"-member"); err != nil {
		t.Fatal(err)
	}
	confirmPeopleSync(t, owner, installationID)
	return id
}

func seedRepository(t *testing.T, owner *pgxpool.Pool, installationID, repoID int64, name string, removed bool) {
	t.Helper()
	if _, err := owner.Exec(t.Context(), `INSERT INTO repositories
		(github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at, deleted_at)
		VALUES ($1, $2, 1, $3, 'acme/' || $3, false, false, false, now(), CASE WHEN $4 THEN now() END)`,
		repoID, installationID, name, removed); err != nil {
		t.Fatal(err)
	}
}

func seedRollup(t *testing.T, owner *pgxpool.Pool, installationID, repoID int64, day time.Time, kind string, n int64) {
	t.Helper()
	if _, err := owner.Exec(t.Context(), `INSERT INTO contribution_daily_rollups
		(installation_id, repository_id, user_id, day, kind, is_bot, event_count, additions, deletions)
		VALUES ($1, $2, 7, $3, $4, false, $5, 0, 0)`, installationID, repoID, day, kind, n); err != nil {
		t.Fatal(err)
	}
}

func TestDigestCountsOnlyDisplayedKindsInActiveRepositories(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	seedOrg(t, owner, 10, 100, 1, "acme")
	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	seedRepository(t, owner, 10, 1001, "active", false)
	seedRepository(t, owner, 10, 1002, "chatty", false)
	seedRepository(t, owner, 10, 1003, "removed", true)
	seedRollup(t, owner, 10, 1001, monday, "commit", 1)
	// An issue comment is not one of the three figures, so its repository is not counted.
	seedRollup(t, owner, 10, 1002, monday, "comment", 4)
	// A repository removed from the installation contributes nothing.
	seedRollup(t, owner, 10, 1003, monday.AddDate(0, 0, 1), "commit", 5)
	seedRollup(t, owner, 10, 1003, monday.AddDate(0, 0, 1), "review", 2)
	d, err := system.LiveInstallationDigest(ctx, 10, monday, monday.AddDate(0, 0, 7))
	if err != nil {
		t.Fatal(err)
	}
	if d.Commits != 1 || d.Merged != 0 || d.Reviews != 0 || d.Repositories != 1 {
		t.Fatalf("digest = %+v, want 1 commit across 1 repository", d)
	}
	// A week with only comments stays quiet.
	seedOrg(t, owner, 20, 200, 2, "globex")
	seedRepository(t, owner, 20, 2001, "talk", false)
	seedRollup(t, owner, 20, 2001, monday, "comment", 3)
	quiet, err := system.LiveInstallationDigest(ctx, 20, monday, monday.AddDate(0, 0, 7))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := digestJob(20, quiet, 2026, 52); ok {
		t.Fatalf("a comment-only week produced a digest: %+v", quiet)
	}
}

func TestDueWeekIsTheLastEndedISOWeek(t *testing.T) {
	for _, tc := range []struct {
		now  time.Time
		from string
		key  string
	}{
		{time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC), "2026-12-28", "2026-W53"},
		{time.Date(2027, 1, 5, 9, 0, 0, 0, time.UTC), "2026-12-28", "2026-W53"},
		{time.Date(2027, 1, 10, 23, 59, 0, 0, time.UTC), "2026-12-28", "2026-W53"},
		{time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC), "2027-01-04", "2027-W01"},
	} {
		from, to := dueWeek(tc.now)
		year, week := from.ISOWeek()
		if got := from.Format(time.DateOnly); got != tc.from || to.Sub(from) != 7*24*time.Hour ||
			fmt.Sprintf("%d-W%02d", year, week) != tc.key {
			t.Fatalf("dueWeek(%v) = %v..%v %d-W%02d, want %s %s", tc.now, from, to, year, week, tc.from, tc.key)
		}
	}
}

func TestDigestResumedAfterMondayServesTheRemainingInstallation(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	first := seedOrg(t, owner, 10, 100, 1, "acme")
	seedOrg(t, owner, 20, 200, 2, "globex")
	week := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	for i, inst := range []int64{10, 20} {
		repo := inst*100 + int64(i)
		seedRepository(t, owner, inst, repo, fmt.Sprintf("r%d", repo), false)
		seedRollup(t, owner, inst, repo, week.AddDate(0, 0, 3), "commit", 2)
	}
	// The Monday run delivered the first installation's digest, then stopped.
	if _, err := owner.Exec(ctx, `INSERT INTO notifications (user_id, installation_id, category, title, body, url, dedupe_key)
		VALUES ($1, 10, 'org_weekly_digest', 't', 'b', '/', 'digest:10:2026-W53')`, first); err != nil {
		t.Fatal(err)
	}
	// The owner pool has room for the job's own transaction and the inserts the worker makes.
	worker := owner
	tuesday := time.Date(2027, 1, 5, 9, 0, 0, 0, time.UTC)
	digest := &DigestWorker{Notifications: system, Maintenance: maintenance.NewSystem(testdb.System(t, owner)),
		Now: func() time.Time { return tuesday }, Log: slog.New(slog.DiscardHandler)}
	tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, digest)
	queued := func() []string {
		t.Helper()
		rows, err := owner.Query(ctx, `SELECT args->>'dedupe_key' FROM river_job WHERE kind = 'notify_installation' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var keys []string
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				t.Fatal(err)
			}
			keys = append(keys, k)
		}
		return keys
	}
	for range 2 {
		tx, err := worker.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Work(ctx, t, tx, queue.WeeklyDigest{}, nil); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// A job queued but not yet run may be queued again; the inbox key keeps delivery to once.
	got := slices.Compact(queued())
	if !slices.Equal(got, []string{"digest:20:2026-W53"}) {
		t.Fatalf("queued digests = %v, want only the second installation's", got)
	}
}

func TestNewReleasesDeliversEveryReleaseOnceAcrossPasses(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rel := func(tag string, at time.Time) models.Release {
		return models.Release{TagName: tag, HTMLURL: "https://github.com/acme/repo/releases/" + tag, PublishedAt: &at}
	}
	// list returns releases newest first, as GitHub does: v0 is the stored baseline.
	list := func(n int, sameTime bool) []models.Release {
		out := []models.Release{rel("v0", base)}
		for i := 1; i <= n; i++ {
			at := base.Add(time.Duration(i) * time.Hour)
			if sameTime {
				at = base
			}
			out = append(out, rel(fmt.Sprintf("v%d", i), at))
		}
		slices.Reverse(out)
		return out
	}
	for _, tc := range []struct {
		name     string
		n        int
		sameTime bool
	}{{"six", 6, false}, {"more than a page of twenty", 25, false}, {"equal times", 7, true}} {
		t.Run(tc.name, func(t *testing.T) {
			all := list(tc.n, tc.sameTime)
			known := map[string]bool{"release:v0": true}
			var delivered []string
			// Each pass starts from what is stored, as after a restart.
			for range 10 {
				for _, r := range newReleases(all, known, true, base) {
					delivered = append(delivered, r.TagName)
					known[releaseKey(r)] = true
				}
			}
			var want []string
			for i := 1; i <= tc.n; i++ {
				want = append(want, fmt.Sprintf("v%d", i))
			}
			if !slices.Equal(delivered, want) {
				t.Fatalf("delivered %v, want %v", delivered, want)
			}
		})
	}
	if got := newReleases(list(6, false), map[string]bool{"release:v0": true}, true, base); len(got) != releasesPerPass || got[0].TagName != "v1" {
		t.Fatalf("first pass = %v, want the oldest %d", got, releasesPerPass)
	}
}

func TestNewReleasesAnnouncesALaterReleaseListedBelowAnAnnouncedOne(t *testing.T) {
	day := func(d int) *time.Time {
		v := time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC)
		return &v
	}
	rel := func(tag string, d int) models.Release {
		return models.Release{TagName: tag, HTMLURL: "https://github.com/acme/repo/releases/" + tag, PublishedAt: day(d)}
	}
	// GitHub lists by creation, so v1.0.2, cut from an older commit and published last, sits below v1.1.
	all := []models.Release{rel("v1.1", 5), rel("v1.0.2", 6), rel("v1.0", 1)}
	known := map[string]bool{"release:v1.1": true}
	newestAt := *day(5)
	var delivered []string
	for range 3 {
		for _, r := range newReleases(all, known, true, newestAt) {
			delivered = append(delivered, r.TagName)
			known[releaseKey(r)] = true
			newestAt = *r.PublishedAt
		}
	}
	if !slices.Equal(delivered, []string{"v1.0.2"}) {
		t.Fatalf("delivered %v, want v1.0.2 once", delivered)
	}
	if olderPage(all, *day(5)) {
		t.Fatal("a page holding a release published after the newest stored one ended the read")
	}
	if !olderPage(all[2:], *day(5)) {
		t.Fatal("a page of only older releases did not end the read")
	}
}

func TestCancelledFanOutCountsNoFailure(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	id := seedOrg(t, owner, 10, 100, 1, "acme")
	// Six registrations one failure away from removal, and one the push service reports gone.
	for i := range 6 {
		if _, err := owner.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth, failures)
			VALUES ($1, $2, 'k', 'a', 4)`, fmt.Sprintf("https://push.example/device-%d", i), id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := owner.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth)
		VALUES ('https://push.example/a-gone', $1, 'k', 'a')`, id); err != nil {
		t.Fatal(err)
	}
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	started := make(chan struct{}, 8)
	pusher := pushFunc(func(sendCtx context.Context, s push.Subscription, _ push.Payload) error {
		if strings.HasSuffix(s.Endpoint, "a-gone") {
			<-jobCtx.Done()
			return push.ErrGone
		}
		started <- struct{}{}
		<-sendCtx.Done()
		return fmt.Errorf("push: send: %w", sendCtx.Err())
	})
	d := Delivery{Notifications: system, Push: pusher, Log: slog.New(slog.DiscardHandler)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.send(jobCtx, []storenotifications.Recipient{{UserID: id, Push: true}}, organizationPush)
	}()
	// The gone one is listed first and holds its slot until the job stops, so three more sends fill the slots.
	for range sendConcurrency - 1 {
		<-started
	}
	cancel()
	<-done
	var failures []int
	rows, err := owner.Query(ctx, `SELECT failures FROM push_subscriptions ORDER BY endpoint`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var f int
		if err := rows.Scan(&f); err != nil {
			t.Fatal(err)
		}
		failures = append(failures, f)
	}
	if !slices.Equal(failures, []int{4, 4, 4, 4, 4, 4}) {
		t.Fatalf("failures = %v, want six registrations left at 4 and the gone one removed", failures)
	}
	if n := len(started); n != 0 {
		t.Fatalf("%d sends started after the job was cancelled", n)
	}
}

func TestPurgeKeepsASubscriptionRefreshedWhileItWaited(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	id := seedOrg(t, owner, 10, 100, 1, "acme")
	for _, endpoint := range []string{"https://push.example/refreshed", "https://push.example/stale"} {
		if _, err := owner.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth, failures)
			VALUES ($1, $2, 'k', 'a', 5)`, endpoint, id); err != nil {
			t.Fatal(err)
		}
	}
	// A registration refresh holds the row while the purge starts.
	refresh, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = refresh.Rollback(ctx) }()
	if _, err := refresh.Exec(ctx, `UPDATE push_subscriptions SET last_seen_at = now(), failures = 0
		WHERE endpoint = 'https://push.example/refreshed'`); err != nil {
		t.Fatal(err)
	}
	purged := make(chan error, 1)
	go func() {
		_, err := system.PurgePushSubscriptions(ctx, time.Now().Add(-180*24*time.Hour), 5)
		purged <- err
	}()
	// Wait until the purge is blocked on the refreshed row.
	for {
		var waiting bool
		if err := owner.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_locks WHERE NOT granted AND locktype = 'transactionid')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case err := <-purged:
			t.Fatalf("purge finished without waiting: %v", err)
		default:
		}
		runtime.Gosched()
	}
	if err := refresh.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-purged; err != nil {
		t.Fatal(err)
	}
	var left []string
	rows, err := owner.Query(ctx, `SELECT endpoint FROM push_subscriptions ORDER BY endpoint`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			t.Fatal(err)
		}
		left = append(left, e)
	}
	if !slices.Equal(left, []string{"https://push.example/refreshed"}) {
		t.Fatalf("subscriptions left = %v, want only the refreshed one", left)
	}
}
