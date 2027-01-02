package notifications

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/push"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestFanOutResolvesPreferencesAndRepeatsSafely(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	inst := &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, inst); err != nil {
		t.Fatal(err)
	}
	other := &models.Installation{ID: 20, RepositorySelection: "all", Account: &models.Account{ID: 200, Login: "globex", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, other); err != nil {
		t.Fatal(err)
	}
	users := map[string]int64{}
	for i, name := range []string{"builtin", "muted", "override", "noinbox", "outsider", "former", "stale"} {
		id, err := identity.UpsertUser(ctx, owner, &models.User{ID: int64(i + 1), Login: name})
		if err != nil {
			t.Fatal(err)
		}
		users[name] = id
		installation := int64(10)
		if name == "outsider" {
			installation = 20
		}
		if err := tenancy.ReplaceUserInstallations(ctx, owner, id, []int64{installation}); err != nil {
			t.Fatal(err)
		}
	}
	// former left acme on GitHub but kept a grant row; stale is a member whose grant GitHub last
	// confirmed 30 days ago. Neither may receive acme's notifications.
	if _, err := owner.Exec(ctx, `INSERT INTO organization_members (installation_id, github_user_id, login, role)
		SELECT CASE WHEN u.login = 'outsider' THEN 20 ELSE 10 END, u.github_id, u.login, 'member'
		FROM users u WHERE u.login <> 'former'`); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `UPDATE user_installations SET verified_at = now() - interval '30 days' WHERE user_id = $1`,
		users["stale"]); err != nil {
		t.Fatal(err)
	}
	confirmPeopleSync(t, owner, 10, 20)
	since := time.Now().Add(-7 * 24 * time.Hour)
	// muted: account default push off. override: account default push off, organization push on.
	// noinbox: account default on, organization inbox off. builtin: no rows.
	if _, err := owner.Exec(ctx, `INSERT INTO notification_preferences (user_id, installation_id, category, push, inbox) VALUES
		($1, NULL, 'org_scores_ready', false, true),
		($2, NULL, 'org_scores_ready', false, true), ($2, 10, 'org_scores_ready', true, true),
		($3, NULL, 'org_scores_ready', true, true), ($3, 10, 'org_scores_ready', true, false),
		($3, NULL, 'org_sync_failed', false, false)`,
		users["muted"], users["override"], users["noinbox"]); err != nil {
		t.Fatal(err)
	}

	worker := &InstallationWorker{Notifications: system, Log: slog.New(slog.DiscardHandler), GrantMaxAge: 7 * 24 * time.Hour}
	args := ScoresReady(10, "acme", time.Now())
	job := &river.Job[queue.NotifyInstallation]{JobRow: &rivertype.JobRow{}, Args: args}
	if err := worker.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	var inboxes []int64
	rows, err := owner.Query(ctx, `SELECT user_id FROM notifications WHERE dedupe_key = $1 ORDER BY user_id`, args.DedupeKey)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		inboxes = append(inboxes, id)
	}
	want := []int64{users["builtin"], users["muted"], users["override"]}
	slices.Sort(want)
	if !slices.Equal(inboxes, want) {
		t.Fatalf("inbox rows for %v, want %v (noinbox, outsider, former and stale excluded)", inboxes, want)
	}
	// The same job again inserts nothing and so pushes to nobody.
	if err := worker.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	var total int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&total); err != nil || total != 3 {
		t.Fatalf("after repeat: %d rows, err %v", total, err)
	}

	// Push resolution: organization row, then account default, then on.
	recipients, err := system.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
		InstallationID: 10, VerifiedAfter: since, Category: "org_scores_ready", DedupeKey: "scores:10:8", Title: "t", Body: "b", URL: "/"})
	if err != nil {
		t.Fatal(err)
	}
	push := map[int64]bool{}
	for _, r := range recipients {
		push[r.UserID] = r.Push
	}
	if len(push) != 3 || !push[users["builtin"]] || push[users["muted"]] || !push[users["override"]] {
		t.Fatalf("push choices = %v", push)
	}
	again, err := system.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
		InstallationID: 10, VerifiedAfter: since, Category: "org_scores_ready", DedupeKey: "scores:10:8", Title: "t", Body: "b", URL: "/"})
	if err != nil || len(again) != 0 {
		t.Fatalf("repeated fan-out returned %v, err %v", again, err)
	}
	// An account default inbox off applies when no organization row exists.
	failed, err := system.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
		InstallationID: 10, VerifiedAfter: since, Category: "org_sync_failed", DedupeKey: "sync_failed:10:x", Title: "t", Body: "b", URL: "/"})
	if err != nil || len(failed) != 3 || slices.ContainsFunc(failed, func(r storenotifications.Recipient) bool { return r.UserID == users["noinbox"] }) {
		t.Fatalf("sync failure recipients = %v, err %v", failed, err)
	}

	// A personal account notifies only its owner, whatever other grants exist.
	personal := &models.Installation{ID: 30, RepositorySelection: "all", Account: &models.Account{ID: 1, Login: "builtin", Type: "User"}}
	if err := tenancy.UpsertInstallation(ctx, owner, personal); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO user_installations (user_id, installation_id) VALUES ($1, 30), ($2, 30)`,
		users["builtin"], users["muted"]); err != nil {
		t.Fatal(err)
	}
	solo, err := system.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
		InstallationID: 30, VerifiedAfter: since, Category: "org_scores_ready", DedupeKey: "scores:30:1", Title: "t", Body: "b", URL: "/"})
	if err != nil || len(solo) != 1 || solo[0].UserID != users["builtin"] {
		t.Fatalf("personal account recipients = %v, err %v", solo, err)
	}
}

// confirmPeopleSync records a published people sync, so the member lists count.
func confirmPeopleSync(t *testing.T, owner *pgxpool.Pool, installations ...int64) {
	t.Helper()
	if _, err := owner.Exec(t.Context(), `INSERT INTO people_sync_state
		(installation_id, last_started_at, last_succeeded_at, last_finished_at)
		SELECT id, now() - interval '1 minute', now(), now() FROM unnest($1::bigint[]) id
		ON CONFLICT (installation_id) DO UPDATE SET last_started_at = EXCLUDED.last_started_at,
			last_succeeded_at = EXCLUDED.last_succeeded_at, last_finished_at = EXCLUDED.last_finished_at,
			last_error_code = NULL`, installations); err != nil {
		t.Fatal(err)
	}
}

func TestFanOutStopsWhenThePeopleSyncFailed(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	inst := &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, inst); err != nil {
		t.Fatal(err)
	}
	id, err := identity.UpsertUser(ctx, owner, &models.User{ID: 1, Login: "member"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, owner, id, []int64{10}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO organization_members (installation_id, github_user_id, login, role)
		VALUES (10, 1, 'member', 'member')`); err != nil {
		t.Fatal(err)
	}
	fanOut := func(key string) int {
		t.Helper()
		got, err := system.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
			InstallationID: 10, VerifiedAfter: time.Now().Add(-time.Hour), Category: "org_scores_ready",
			DedupeKey: key, Title: "t", Body: "b", URL: "/"})
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if n := fanOut("never-synced"); n != 0 {
		t.Fatalf("a member list that never published notified %d people", n)
	}
	confirmPeopleSync(t, owner, 10)
	if n := fanOut("published"); n != 1 {
		t.Fatalf("after a published people sync: %d recipients, want 1", n)
	}
	// A later people sync failed for good (a GitHub 403 cancels it): the list may still hold someone
	// GitHub already removed, so it no longer counts.
	if _, err := owner.Exec(ctx, `UPDATE people_sync_state SET last_started_at = now() + interval '1 second',
		last_finished_at = now() + interval '2 seconds', last_error_code = 'github_forbidden' WHERE installation_id = 10`); err != nil {
		t.Fatal(err)
	}
	if n := fanOut("after-failure"); n != 0 {
		t.Fatalf("after a failed people sync: %d recipients, want 0", n)
	}
	// A run that started and never recorded an end leaves the list unconfirmed too.
	confirmPeopleSync(t, owner, 10)
	if _, err := owner.Exec(ctx, `UPDATE people_sync_state SET last_started_at = now() + interval '1 second' WHERE installation_id = 10`); err != nil {
		t.Fatal(err)
	}
	if n := fanOut("unfinished"); n != 0 {
		t.Fatalf("with an unfinished people sync: %d recipients, want 0", n)
	}
}

func TestFanOutWaitsForAPendingPeopleSync(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	inst := &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, inst); err != nil {
		t.Fatal(err)
	}
	id, err := identity.UpsertUser(ctx, owner, &models.User{ID: 1, Login: "removed"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, owner, id, []int64{10}); err != nil {
		t.Fatal(err)
	}
	// GitHub removed the member; the webhook queued a people sync that has not run yet, so the mirror
	// still lists them.
	if _, err := owner.Exec(ctx, `INSERT INTO organization_members (installation_id, github_user_id, login, role)
		VALUES (10, 1, 'removed', 'member')`); err != nil {
		t.Fatal(err)
	}
	jobs, err := queue.NewInsertClient(testdb.Worker(t, owner))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Insert(ctx, queue.SyncPeople{InstallationID: 10}, nil); err != nil {
		t.Fatal(err)
	}

	worker := &InstallationWorker{Notifications: system, Log: slog.New(slog.DiscardHandler), GrantMaxAge: time.Hour}
	job := &river.Job[queue.NotifyInstallation]{JobRow: &rivertype.JobRow{CreatedAt: time.Now()}, Args: ScoresReady(10, "acme", time.Now())}
	var snooze *river.JobSnoozeError
	if err := worker.Work(ctx, job); !errors.As(err, &snooze) {
		t.Fatalf("with a pending people sync: err = %v, want a snooze", err)
	}
	var rows int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("notified during a pending people sync: %d rows, err %v", rows, err)
	}

	// An event that waited past the patience is dropped, not sent on stale membership.
	job.CreatedAt = time.Now().Add(-25 * time.Hour)
	var cancel *river.JobCancelError
	if err := worker.Work(ctx, job); !errors.As(err, &cancel) {
		t.Fatalf("after the patience: err = %v, want a cancel", err)
	}

	// The sync finished and removed the member: the event reaches nobody.
	if _, err := owner.Exec(ctx, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE kind = 'sync_people';
		DELETE FROM organization_members WHERE github_user_id = 1`); err != nil {
		t.Fatal(err)
	}
	confirmPeopleSync(t, owner, 10)
	job.CreatedAt = time.Now()
	if err := worker.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("a removed member was notified: %d rows, err %v", rows, err)
	}
}

type capturedPush struct {
	mu   gosync.Mutex
	sent []push.Payload
}

func (c *capturedPush) Send(_ context.Context, _ push.Subscription, p push.Payload) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, p)
	return nil
}

func TestOrganizationPushCarriesNoOrganizationDetail(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	inst := &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme-secret-org", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, inst); err != nil {
		t.Fatal(err)
	}
	id, err := identity.UpsertUser(ctx, owner, &models.User{ID: 1, Login: "member"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, owner, id, []int64{10}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO organization_members (installation_id, github_user_id, login, role)
		VALUES (10, 1, 'member', 'member')`); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth)
		VALUES ('https://fcm.googleapis.com/fcm/send/device', $1, 'k', 'a')`, id); err != nil {
		t.Fatal(err)
	}
	confirmPeopleSync(t, owner, 10)

	pusher := &capturedPush{}
	worker := &InstallationWorker{Notifications: system, Push: pusher, Log: slog.New(slog.DiscardHandler), GrantMaxAge: time.Hour}
	event := ScoresReady(10, "acme-secret-org", time.Now())
	if err := worker.Work(ctx, &river.Job[queue.NotifyInstallation]{JobRow: &rivertype.JobRow{CreatedAt: time.Now()}, Args: event}); err != nil {
		t.Fatal(err)
	}
	if len(pusher.sent) != 1 {
		t.Fatalf("pushes = %d, want 1", len(pusher.sent))
	}
	p := pusher.sent[0]
	for _, field := range []string{p.Title, p.Body, p.URL, p.Tag} {
		for _, detail := range []string{"acme-secret-org", event.Title, event.Body, event.URL, event.DedupeKey} {
			if strings.Contains(field, detail) {
				t.Fatalf("organization push field %q carries %q", field, detail)
			}
		}
	}
	// The inbox keeps the details for members whose access is current.
	var title string
	if err := owner.QueryRow(ctx, `SELECT title FROM notifications WHERE user_id = $1`, id).Scan(&title); err != nil || title != event.Title {
		t.Fatalf("inbox title = %q, err %v", title, err)
	}
}

func TestDigestJobUsesSingularCountsAndSkipsQuietWeeks(t *testing.T) {
	if _, ok := digestJob(10, storenotifications.Digest{Login: "acme", Repositories: 2}, 2026, 3); ok {
		t.Fatal("a week with no activity produced a digest")
	}
	job, ok := digestJob(10, storenotifications.Digest{Login: "acme", Commits: 1, Merged: 2, Reviews: 1, Repositories: 1}, 2026, 3)
	if !ok || job.Body != "1 commit, 2 pull requests merged, 1 review across 1 repository." ||
		job.DedupeKey != "digest:10:2026-W03" || job.Title != "Last week in acme" || job.URL != "/organizations/acme" {
		t.Fatalf("digest = %+v", job)
	}
}

func TestReleaseNotesFromTheChangelogReadAsPlainText(t *testing.T) {
	notes := "### Added\n\n- Install Gitorgasm as an app.\n  Pages work **offline**.\n\n" +
		"### Fixed\n\n- The [bell](https://example.com) count after `Mark all as read`.\n"
	want := "Added: Install Gitorgasm as an app. Pages work offline. Fixed: The bell count after Mark all as read."
	if got := plainNotes(notes); got != want {
		t.Fatalf("plainNotes =\n%q\nwant\n%q", got, want)
	}
}

func TestNewReleasesAnnouncesOnlyTheNewestOnFirstRunAndOldestFirstAfter(t *testing.T) {
	at := func(day int) *time.Time {
		v := time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC)
		return &v
	}
	rel := func(tag string, day int) models.Release {
		return models.Release{TagName: tag, HTMLURL: "https://github.com/o/r/releases/" + tag, PublishedAt: at(day)}
	}
	all := []models.Release{rel("v4", 4), rel("v3", 3), {TagName: "draft", Draft: true, HTMLURL: "https://x", PublishedAt: at(5)},
		{TagName: "rc", Prerelease: true, HTMLURL: "https://x", PublishedAt: at(5)}, rel("v2", 2), rel("v1", 1)}
	tags := func(rs []models.Release) []string {
		out := make([]string, len(rs))
		for i, r := range rs {
			out[i] = r.TagName
		}
		return out
	}
	if got := tags(newReleases(all, nil, false, time.Time{})); !slices.Equal(got, []string{"v4"}) {
		t.Fatalf("first run = %v", got)
	}
	if got := tags(newReleases(all, map[string]bool{"release:v2": true, "release:v1": true}, true, *at(2))); !slices.Equal(got, []string{"v3", "v4"}) {
		t.Fatalf("after v2 = %v", got)
	}
}

func TestScoresReadyAllowsOneNoticePerOrganizationAndDay(t *testing.T) {
	morning := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	same := ScoresReady(10, "acme", morning.Add(20*time.Hour)).DedupeKey
	if key := ScoresReady(10, "acme", morning).DedupeKey; key != same {
		t.Fatalf("one UTC day gave two keys: %q and %q", key, same)
	}
	if next := ScoresReady(10, "acme", morning.Add(24*time.Hour)).DedupeKey; next == same {
		t.Fatal("the next UTC day reused the key")
	}
	if other := ScoresReady(11, "globex", morning).DedupeKey; other == same {
		t.Fatal("two organizations share a key")
	}
}

type pushFunc func(context.Context, push.Subscription, push.Payload) error

func (f pushFunc) Send(ctx context.Context, s push.Subscription, p push.Payload) error {
	return f(ctx, s, p)
}

func TestPushOutcomeAppliesOnlyToTheRegistrationThatWasSent(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	var ids []int64
	for _, gh := range []int64{1, 2} {
		id, err := identity.UpsertUser(ctx, owner, &models.User{ID: gh, Login: "user" + strings.Repeat("x", int(gh))})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	first, second := ids[0], ids[1]
	const endpoint = "https://fcm.googleapis.com/fcm/send/device"
	// register stores a browser registration the way a subscribe request does.
	register := func(userID int64, p256dh string) {
		t.Helper()
		if _, err := owner.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth) VALUES ($1, $2, $3, 'a')
			ON CONFLICT (endpoint) DO UPDATE SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh,
				auth = EXCLUDED.auth, last_seen_at = now(), failures = 0`, endpoint, userID, p256dh); err != nil {
			t.Fatal(err)
		}
	}
	deliver := func(key string, during func(), result error) {
		t.Helper()
		worker := &UserWorker{Notifications: system, Log: slog.New(slog.DiscardHandler),
			Push: pushFunc(func(context.Context, push.Subscription, push.Payload) error { during(); return result })}
		job := &river.Job[queue.NotifyUser]{JobRow: &rivertype.JobRow{}, Args: queue.NotifyUser{
			UserID: first, DedupeKey: key, Title: "t", Body: "b", URL: "/"}}
		if err := worker.Work(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	type row struct {
		user     int64
		p256dh   string
		failures int
		sent     bool
	}
	stored := func() (row, bool) {
		t.Helper()
		var r row
		err := owner.QueryRow(ctx, `SELECT user_id, p256dh, failures, last_sent_at IS NOT NULL FROM push_subscriptions
			WHERE endpoint = $1`, endpoint).Scan(&r.user, &r.p256dh, &r.failures, &r.sent)
		if errors.Is(err, pgx.ErrNoRows) {
			return row{}, false
		}
		if err != nil {
			t.Fatal(err)
		}
		return r, true
	}
	unavailable := errors.New("push service unavailable")

	// The browser subscribed again with new keys while the old send was in flight: a late gone keeps it.
	register(first, "k1")
	deliver("renewed", func() { register(first, "k2") }, push.ErrGone)
	if got, ok := stored(); !ok || got != (row{user: first, p256dh: "k2"}) {
		t.Fatalf("after a late gone for an old registration: %+v, present %v", got, ok)
	}
	// The endpoint moved to another account mid-send: a late failure leaves its counter alone.
	deliver("moved", func() { register(second, "k3") }, unavailable)
	if got, ok := stored(); !ok || got != (row{user: second, p256dh: "k3"}) {
		t.Fatalf("after a late failure for a moved endpoint: %+v, present %v", got, ok)
	}
	// The same browser registered again with the same keys mid-send: only the registration time tells them apart.
	register(first, "k5")
	if _, err := owner.Exec(ctx, `UPDATE push_subscriptions SET failures = 2, last_seen_at = now() - interval '1 hour'
		WHERE endpoint = $1`, endpoint); err != nil {
		t.Fatal(err)
	}
	deliver("repeated", func() { register(first, "k5") }, unavailable)
	if got, ok := stored(); !ok || got != (row{user: first, p256dh: "k5"}) {
		t.Fatalf("after a late failure for an older registration with the same keys: %+v, present %v", got, ok)
	}

	// Outcomes for the registration that was sent still apply.
	register(first, "k4")
	deliver("failed", func() {}, unavailable)
	if got, _ := stored(); got.failures != 1 {
		t.Fatalf("current failure not counted: %+v", got)
	}
	deliver("redirected", func() {}, push.ErrRedirected)
	if got, _ := stored(); got.failures != 2 || got.sent {
		t.Fatalf("redirect not counted as a failure: %+v", got)
	}
	deliver("sent", func() {}, nil)
	if got, _ := stored(); got.failures != 0 || !got.sent {
		t.Fatalf("current success not recorded: %+v", got)
	}
	deliver("gone", func() {}, push.ErrGone)
	if got, ok := stored(); ok {
		t.Fatalf("current gone kept the registration: %+v", got)
	}
}
