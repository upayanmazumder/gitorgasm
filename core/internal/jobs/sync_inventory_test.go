package jobs_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

type listedRepo struct {
	id   int64
	name string
}

// repoPage renders one GET /installation/repositories body with the given total.
func repoPage(t *testing.T, total int, repos ...listedRepo) string {
	t.Helper()
	out := make([]map[string]any, 0, len(repos))
	for _, r := range repos {
		out = append(out, map[string]any{
			"id": r.id, "name": r.name, "full_name": "acme/" + r.name, "owner": map[string]any{"id": 100, "login": "acme"},
			"private": true, "fork": false, "archived": false, "visibility": "private", "default_branch": "main",
		})
	}
	body, err := json.Marshal(map[string]any{"total_count": total, "repository_selection": "all", "repositories": out})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// seedLive stores live repositories as a previous pass left them.
func seedLive(t *testing.T, pool *pgxpool.Pool, repos ...listedRepo) {
	t.Helper()
	inst := &models.Installation{ID: instID, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(t.Context(), pool, inst); err != nil {
		t.Fatal(err)
	}
	stored := make([]models.Repository, 0, len(repos))
	for _, r := range repos {
		stored = append(stored, models.Repository{ID: r.id, Name: r.name, FullName: "acme/" + r.name, Owner: models.Owner{ID: 100}, Private: true})
	}
	if err := tenancy.UpsertRepositories(t.Context(), pool, instID, stored, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func syncWorker(t *testing.T, pool *pgxpool.Pool, gh *github.Client) *sync.Worker {
	t.Helper()
	return &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}
}

func lastSyncError(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var code *string
	if err := pool.QueryRow(t.Context(), `SELECT last_error_code FROM sync_state WHERE installation_id = $1`, instID).Scan(&code); err != nil {
		t.Fatal(err)
	}
	if code == nil {
		return ""
	}
	return *code
}

func TestSyncRejectsInventoryThatChangesBetweenPages(t *testing.T) {
	api, web, infra := listedRepo{100, "api"}, listedRepo{101, "web"}, listedRepo{200, "infra"}
	f := &fakeGitHub{}
	f.listing = func(call int32, page int) (string, bool) {
		if call == 1 {
			// api leaves after the first page, so the offset read of page two skips infra.
			if page == 1 {
				return repoPage(t, 3, api, web), true
			}
			return repoPage(t, 2), false
		}
		return repoPage(t, 2, web, infra), false
	}
	pool, gh := setup(t, f)
	seedLive(t, pool, api, web, infra)
	w := syncWorker(t, pool, gh)

	if err := work(t, w); err == nil {
		t.Fatal("a listing whose total changed between pages succeeded")
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
		t.Fatalf("active repos after an inconsistent listing = %v, want none removed", got)
	}
	if code := lastSyncError(t, pool); code != "github_unavailable" {
		t.Fatalf("last_error_code = %q, want github_unavailable", code)
	}

	if err := work(t, w); err != nil {
		t.Fatalf("consistent retry: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "infra,web" {
		t.Fatalf("active repos after retry = %v, want infra,web", got)
	}
}

func TestSyncConfirmsRemovalsBeforeTombstoning(t *testing.T) {
	api, web, zeta := listedRepo{100, "api"}, listedRepo{101, "web"}, listedRepo{300, "zeta"}
	renamed := listedRepo{200, "infra-old"} // GitHub now lists it as infra-new
	gone, moved, deselected := listedRepo{997, "gone"}, listedRepo{998, "moved"}, listedRepo{999, "deselected"}
	f := &fakeGitHub{
		installedAt:    map[string]int64{"acme/infra-new": instID, "acme/moved": 77},
		lookupRedirect: map[string]string{"acme/infra-old": "/repos/acme/infra-new/installation"}, // a rename answers 301
	}
	f.listing = func(call int32, page int) (string, bool) {
		if call == 1 {
			// Consistent counts, but one repository left and another arrived, so infra was skipped.
			if page == 1 {
				return repoPage(t, 3, api, web), true
			}
			return repoPage(t, 3, zeta), false
		}
		return repoPage(t, 4, api, listedRepo{200, "infra-new"}, web, zeta), false
	}
	pool, gh := setup(t, f)
	seedLive(t, pool, api, web, renamed, gone, moved, deselected)

	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra-new,web,zeta" {
		t.Fatalf("active repos = %v, want the skipped repository kept under its new name", got)
	}
	if n := f.lookups.Load(); n != 5 {
		t.Fatalf("installation lookups = %d, want one per removal candidate plus the followed redirect", n)
	}
	if n := f.listings.Load(); n != 2 {
		t.Fatalf("repository listings = %d, want a second one to confirm by ID", n)
	}
}

func TestSyncKeepsRenamedRepositoryWhoseOldNameIsReused(t *testing.T) {
	api, web := listedRepo{100, "api"}, listedRepo{101, "web"}
	// The first listing skipped it, and its old name now belongs to a repository the app cannot see.
	f := &fakeGitHub{}
	f.listing = func(call int32, _ int) (string, bool) {
		if call == 1 {
			return repoPage(t, 3, api, web), false
		}
		return repoPage(t, 3, api, listedRepo{200, "infra-new"}, web), false
	}
	pool, gh := setup(t, f)
	seedLive(t, pool, api, web, listedRepo{200, "infra"})
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra-new,web" {
		t.Fatalf("active repos = %v, want the renamed repository kept under its new name", got)
	}
	// The confirming listing uses a token minted for it.
	if n := f.tokenMints.Load(); n != 2 {
		t.Fatalf("token mints = %d, want a fresh token for the confirming listing", n)
	}
}

func TestSyncConfirmsManyRemovalsWithOneListing(t *testing.T) {
	stale := make([]listedRepo, 0, 31)
	for i := range 31 {
		stale = append(stale, listedRepo{int64(500 + i), "old-" + strconv.Itoa(i)})
	}
	f := &fakeGitHub{}
	f.listing = func(call int32, _ int) (string, bool) {
		if call == 1 {
			return repoPage(t, 1, listedRepo{100, "api"}), false
		}
		// The confirming listing still has one of them, under a new name.
		return repoPage(t, 2, listedRepo{100, "api"}, listedRepo{507, "kept"}), false
	}
	pool, gh := setup(t, f)
	seedLive(t, pool, append(stale, listedRepo{100, "api"})...)
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,kept" {
		t.Fatalf("active repos = %v, want api,kept", got)
	}
	if n := f.lookups.Load(); n != 0 {
		t.Fatalf("installation lookups = %d, want none for a large removal", n)
	}
}

func TestSyncRejectsMissingRepositoryArrayOnLaterPage(t *testing.T) {
	api, web, infra := listedRepo{100, "api"}, listedRepo{101, "web"}, listedRepo{200, "infra"}
	for name, last := range map[string]string{
		"absent": `{"total_count":3}`,
		"null":   `{"total_count":3,"repositories":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeGitHub{}
			f.listing = func(_ int32, page int) (string, bool) {
				if page == 1 {
					return repoPage(t, 3, api, web), true
				}
				return last, false
			}
			pool, gh := setup(t, f)
			seedLive(t, pool, api, web, infra)
			if err := work(t, syncWorker(t, pool, gh)); err == nil {
				t.Fatal("a page without its repository list succeeded")
			}
			if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
				t.Fatalf("active repos = %v, want infra kept", got)
			}
			if code := lastSyncError(t, pool); code != "github_unavailable" {
				t.Fatalf("last_error_code = %q, want github_unavailable", code)
			}
		})
	}
}

func TestSyncAcceptsExplicitlyEmptyInventory(t *testing.T) {
	f := &fakeGitHub{}
	f.listing = func(int32, int) (string, bool) { return `{"total_count":0,"repositories":[]}`, false }
	pool, gh := setup(t, f)
	seedLive(t, pool, listedRepo{100, "api"})
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatalf("empty inventory: %v", err)
	}
	if got := activeRepos(t, pool); len(got) != 0 {
		t.Fatalf("active repos = %v, want none", got)
	}
}

func TestSyncPersistsRenameInvalidationWhenLaterPageFails(t *testing.T) {
	f := &fakeGitHub{}
	f.listing = func(call int32, page int) (string, bool) {
		switch {
		case page == 1:
			return repoPage(t, 3, listedRepo{100, "api"}, listedRepo{101, "web"}), true
		case call == 1:
			return "", false // the first pass fails on page two
		default:
			return repoPage(t, 3, listedRepo{200, "infra"}), false
		}
	}
	pool, gh := setup(t, f)
	// Repository 100 is stored as acme/old; GitHub's first page names it acme/api.
	seedLive(t, pool, listedRepo{100, "old"}, listedRepo{101, "web"}, listedRepo{200, "infra"})
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation, data_as_of, input_version)
		VALUES ($1, 1, 1, now(), 3)`, instID); err != nil {
		t.Fatal(err)
	}
	w := syncWorker(t, pool, gh)
	if err := work(t, w); err == nil {
		t.Fatal("want the failing second page to fail the pass")
	}
	if err := work(t, w); err != nil {
		t.Fatalf("unchanged retry: %v", err)
	}
	var generation, scored int64
	if err := pool.QueryRow(ctx, `SELECT generation, scored_generation FROM scoring_state WHERE installation_id = $1`, instID).Scan(&generation, &scored); err != nil {
		t.Fatal(err)
	}
	if generation != 2 || scored != 1 {
		t.Fatalf("generation=%d scored=%d, want one bump for the committed rename", generation, scored)
	}
	var jobs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'score_organization'
		AND (args->>'installation_id')::bigint = $1 AND (args->>'generation')::bigint = $2`, instID, generation).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("score jobs for generation %d = %d, want 1", generation, jobs)
	}
}

func TestSyncBumpsScoringOnceForRenameInSuccessfulPass(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedLive(t, pool, listedRepo{100, "old"}, listedRepo{101, "web"}, listedRepo{200, "infra"})
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation, data_as_of, input_version)
		VALUES ($1, 1, 1, now(), 3)`, instID); err != nil {
		t.Fatal(err)
	}
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var generation int64
	if err := pool.QueryRow(ctx, `SELECT generation FROM scoring_state WHERE installation_id = $1`, instID).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	if generation != 2 {
		t.Fatalf("generation = %d, want a single bump", generation)
	}
}

func followupJobs(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind IN ('ingest_contributions', 'sync_people')
		AND (args->>'installation_id')::bigint = $1`, instID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSyncFinishesWhenListingStaysShortOfItsTotal(t *testing.T) {
	api, web, infra, gone := listedRepo{100, "api"}, listedRepo{101, "web"}, listedRepo{200, "infra"}, listedRepo{300, "gone"}
	// GitHub counts three repositories on every read but lists two.
	f := &fakeGitHub{installedAt: map[string]int64{"acme/infra": instID}}
	f.listing = func(int32, int) (string, bool) { return repoPage(t, 3, api, web), false }
	pool, gh := setup(t, f)
	seedLive(t, pool, api, web, infra, gone)
	w := syncWorker(t, pool, gh)
	for pass := 1; pass <= 2; pass++ {
		if err := work(t, w); err != nil {
			t.Fatalf("pass %d: %v", pass, err)
		}
		if code := lastSyncError(t, pool); code != "" {
			t.Fatalf("pass %d: last_error_code = %q, want none", pass, code)
		}
	}
	// infra is still installed but unlisted, so only the confirmed removal goes.
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
		t.Fatalf("active repos = %v, want api,infra,web", got)
	}
	if n := followupJobs(t, pool); n == 0 {
		t.Fatal("a finished pass queued no collection or people sync")
	}
}

// workAttempt runs one pass as River's given attempt of the job.
func workAttempt(t *testing.T, w *sync.Worker, attempt int) error {
	t.Helper()
	row := &rivertype.JobRow{Attempt: attempt, MaxAttempts: 8}
	return w.Work(t.Context(), &river.Job[queue.SyncInstallation]{JobRow: row, Args: queue.SyncInstallation{InstallationID: instID}})
}

func TestSyncSettlesRepositoryListingOmitsButLookupStillReports(t *testing.T) {
	api, web, infra := listedRepo{100, "api"}, listedRepo{101, "web"}, listedRepo{200, "infra"}
	f := &fakeGitHub{installedAt: map[string]int64{"acme/infra": instID}}
	f.listing = func(int32, int) (string, bool) { return repoPage(t, 2, api, web), false }
	pool, gh := setup(t, f)
	seedLive(t, pool, api, web, infra)
	w := syncWorker(t, pool, gh)

	// Early attempts fail retryably and keep the repository, so a lagging listing can catch up.
	for attempt := 1; attempt <= 3; attempt++ {
		if err := workAttempt(t, w, attempt); err == nil {
			t.Fatalf("attempt %d: a lookup and listing that disagree finished the pass", attempt)
		}
		if code := lastSyncError(t, pool); code != "github_unavailable" {
			t.Fatalf("attempt %d: last_error_code = %q, want github_unavailable", attempt, code)
		}
		if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
			t.Fatalf("attempt %d: active repos = %v, want infra kept", attempt, got)
		}
	}
	if n := followupJobs(t, pool); n != 0 {
		t.Fatalf("a failed pass queued %d follow-up jobs", n)
	}
	// A later attempt lets the complete listing decide, so the repository does not stay for ever.
	if err := workAttempt(t, w, 4); err != nil {
		t.Fatalf("settling attempt: %v", err)
	}
	if code := lastSyncError(t, pool); code != "" {
		t.Fatalf("last_error_code = %q, want none", code)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,web" {
		t.Fatalf("active repos = %v, want api,web", got)
	}
	if n := followupJobs(t, pool); n == 0 {
		t.Fatal("the settling pass queued no follow-up work")
	}
}

func TestSyncRetriesManyRemovalsOnShortListings(t *testing.T) {
	api := listedRepo{100, "api"}
	stale := make([]listedRepo, 0, 31)
	for i := range 31 {
		stale = append(stale, listedRepo{int64(500 + i), "old-" + strconv.Itoa(i)})
	}
	// Both listings count more repositories than they list, so neither confirms the removals.
	f := &fakeGitHub{}
	f.listing = func(int32, int) (string, bool) { return repoPage(t, 40, api), false }
	pool, gh := setup(t, f)
	seedLive(t, pool, append(stale, api)...)
	if err := work(t, syncWorker(t, pool, gh)); err == nil {
		t.Fatal("a pass with unconfirmed removals finished")
	}
	if code := lastSyncError(t, pool); code != "github_unavailable" {
		t.Fatalf("last_error_code = %q, want github_unavailable", code)
	}
	if got := activeRepos(t, pool); len(got) != 32 {
		t.Fatalf("active repos = %d, want all 32 kept", len(got))
	}
	if n := followupJobs(t, pool); n != 0 {
		t.Fatalf("a failed pass queued %d follow-up jobs", n)
	}
	var succeeded *time.Time
	if err := pool.QueryRow(t.Context(), `SELECT last_succeeded_at FROM sync_state WHERE installation_id = $1`, instID).Scan(&succeeded); err != nil {
		t.Fatal(err)
	}
	if succeeded != nil {
		t.Fatal("a pass with unconfirmed removals counted as succeeded")
	}
}

func TestSyncLeavesRefusedLookupsToTheListing(t *testing.T) {
	api := listedRepo{100, "api"}
	refused := []listedRepo{{401, "unauthorized"}, {403, "forbidden"}, {422, "invalid"}, {302, "elsewhere"}, {500, "listed"}}
	f := &fakeGitHub{
		lookupStatus:   map[string]int{"acme/unauthorized": 401, "acme/forbidden": 403, "acme/invalid": 422, "acme/listed": 422},
		lookupRedirect: map[string]string{"acme/elsewhere": "http://outside.invalid/repos/acme/elsewhere/installation"},
	}
	f.listing = func(call int32, _ int) (string, bool) {
		if call == 1 {
			return repoPage(t, 1, api), false
		}
		return repoPage(t, 2, api, listedRepo{500, "listed"}), false
	}
	pool, gh := setup(t, f)
	seedLive(t, pool, append(refused, api)...)
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,listed" {
		t.Fatalf("active repos = %v, want the listing to decide", got)
	}
}

func TestSyncRetriesWhenLookupIsUnavailable(t *testing.T) {
	api, infra := listedRepo{100, "api"}, listedRepo{200, "infra"}
	f := &fakeGitHub{lookupStatus: map[string]int{"acme/infra": 502}}
	f.listing = func(int32, int) (string, bool) { return repoPage(t, 1, api), false }
	pool, gh := setup(t, f)
	seedLive(t, pool, api, infra)
	if err := work(t, syncWorker(t, pool, gh)); err == nil {
		t.Fatal("an unavailable lookup let the pass remove the repository")
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra" {
		t.Fatalf("active repos = %v, want infra kept", got)
	}
}

func TestSyncSettlingPassChecksPastFailingLookups(t *testing.T) {
	api := listedRepo{100, "api"}
	failing, slow := listedRepo{200, "failing"}, listedRepo{201, "slow"}
	gone, moved, kept := listedRepo{300, "gone"}, listedRepo{301, "moved"}, listedRepo{302, "kept"}
	for name, tc := range map[string]struct {
		total int
		want  string
	}{
		// A short listing keeps what no lookup confirmed as gone; a complete one decides alone.
		"short":    {6, "api,failing,kept,slow"},
		"complete": {1, "api"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeGitHub{
				lookupStatus: map[string]int{"acme/failing": 502},
				lookupHang:   map[string]bool{"acme/slow": true},
				installedAt:  map[string]int64{"acme/moved": 77, "acme/kept": instID},
			}
			f.listing = func(int32, int) (string, bool) { return repoPage(t, tc.total, api), false }
			pool, gh := setup(t, f)
			seedLive(t, pool, api, failing, slow, gone, moved, kept)
			w := syncWorker(t, pool, gh)
			w.LookupTimeout = 200 * time.Millisecond
			if err := workAttempt(t, w, 4); err != nil {
				t.Fatalf("settling attempt: %v", err)
			}
			if got := activeRepos(t, pool); strings.Join(got, ",") != tc.want {
				t.Fatalf("active repos = %v, want %s", got, tc.want)
			}
			if code := lastSyncError(t, pool); code != "" {
				t.Fatalf("last_error_code = %q, want none", code)
			}
			if got := f.lookups.Load(); name == "short" && got != 5 {
				t.Fatalf("lookups = %d, want every candidate checked", got)
			}
		})
	}
}

// unlistSince moves a stored repository's last listing back by age.
func unlistSince(t *testing.T, pool *pgxpool.Pool, id int64, age time.Duration) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `UPDATE repositories SET synced_at = now() - $2::interval WHERE github_id = $1`, id, age.String()); err != nil {
		t.Fatal(err)
	}
}

func TestSyncShortListingDropsRepositoryUnlistedPastWindow(t *testing.T) {
	api, web, infra, docs := listedRepo{100, "api"}, listedRepo{101, "web"}, listedRepo{200, "infra"}, listedRepo{201, "docs"}
	// GitHub counts four repositories on every read but lists two, and the lookup still reports the others.
	f := &fakeGitHub{installedAt: map[string]int64{"acme/infra": instID, "acme/docs": instID}}
	f.listing = func(int32, int) (string, bool) { return repoPage(t, 4, api, web), false }
	pool, gh := setup(t, f)
	seedLive(t, pool, api, web, infra, docs)
	unlistSince(t, pool, infra.id, 25*time.Hour)
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	// docs was listed an hour ago and stays; infra has not been listed for over a day and goes.
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,docs,web" {
		t.Fatalf("active repos = %v, want api,docs,web", got)
	}
}

func TestSyncSettlesManyRemovalsOnShortListing(t *testing.T) {
	for _, n := range []int{31, 120, 600} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			api := listedRepo{100, "api"}
			stale := make([]listedRepo, 0, n)
			for i := range n {
				stale = append(stale, listedRepo{int64(1000 + i), "old-" + strconv.Itoa(i)})
			}
			// Every listing counts more repositories than it lists; the lookup reports none of the stale ones.
			f := &fakeGitHub{}
			f.listing = func(int32, int) (string, bool) { return repoPage(t, n+1, api), false }
			pool, gh := setup(t, f)
			seedLive(t, pool, append(stale, api)...)
			w := syncWorker(t, pool, gh)
			for attempt := 1; attempt < 4; attempt++ {
				if err := workAttempt(t, w, attempt); err == nil {
					t.Fatalf("attempt %d: a pass with unconfirmed removals finished", attempt)
				}
			}
			if got := f.lookups.Load(); got != 0 {
				t.Fatalf("lookups before the settling attempt = %d, want 0", got)
			}
			// The settling attempt looks up a bounded number of candidates and finishes.
			if err := workAttempt(t, w, 4); err != nil {
				t.Fatalf("settling attempt: %v", err)
			}
			if got, want := f.lookups.Load(), int32(min(n, 500)); got != want {
				t.Fatalf("lookups = %d, want %d", got, want)
			}
			// Confirmed removals go; candidates beyond the lookup bound stay within the window.
			if got, want := len(activeRepos(t, pool)), 1+max(0, n-500); got != want {
				t.Fatalf("active repos = %d, want %d", got, want)
			}
			if code := lastSyncError(t, pool); code != "" {
				t.Fatalf("last_error_code = %q, want none", code)
			}
			if n := followupJobs(t, pool); n == 0 {
				t.Fatal("the settling pass queued no follow-up work")
			}
		})
	}
}

// With 500 repositories, the checks for missing ones add at most one listing and a bounded number of lookups.
func TestSyncRemovalChecksStayBounded(t *testing.T) {
	for _, tc := range []struct {
		missing, attempt, lookups int
		short                     bool
	}{
		{0, 1, 0, false}, {1, 1, 1, false}, {31, 1, 0, false}, {100, 1, 0, false}, {500, 1, 0, false},
		{0, 4, 0, false}, {1, 4, 0, false}, {31, 4, 0, false}, {100, 4, 0, false}, {500, 4, 0, false},
		// A short listing leaves each missing repository to one lookup on a settling attempt.
		{31, 4, 31, true}, {500, 4, 500, true},
	} {
		t.Run(fmt.Sprintf("missing=%d/attempt=%d/short=%t", tc.missing, tc.attempt, tc.short), func(t *testing.T) {
			all := make([]listedRepo, 500)
			for i := range all {
				all[i] = listedRepo{int64(1000 + i), "repo-" + strconv.Itoa(i)}
			}
			listed := all[tc.missing:]
			total := len(listed)
			if tc.short {
				total = len(all)
			}
			var pages atomic.Int32
			f := &fakeGitHub{}
			f.listing = func(_ int32, page int) (string, bool) {
				pages.Add(1)
				lo, hi := min((page-1)*100, len(listed)), min(page*100, len(listed))
				return repoPage(t, total, listed[lo:hi]...), hi < len(listed)
			}
			pool, gh := setup(t, f)
			seedLive(t, pool, all...)
			if err := workAttempt(t, syncWorker(t, pool, gh), tc.attempt); err != nil {
				t.Fatalf("sync: %v", err)
			}
			// One listing of 100-repository pages, and a second one with a fresh token when any repository is missing.
			wantPages, wantMints := int32(max(1, (len(listed)+99)/100)), int32(1)
			if tc.missing > 0 {
				wantPages, wantMints = 2*wantPages, 2
			}
			if got := pages.Load(); got != wantPages {
				t.Fatalf("listing pages = %d, want %d", got, wantPages)
			}
			if got := f.lookups.Load(); got != int32(tc.lookups) {
				t.Fatalf("lookups = %d, want %d", got, tc.lookups)
			}
			if got := f.tokenMints.Load(); got != wantMints {
				t.Fatalf("token mints = %d, want %d", got, wantMints)
			}
			if got := len(activeRepos(t, pool)); got != 500-tc.missing {
				t.Fatalf("active repos = %d, want %d", got, 500-tc.missing)
			}
		})
	}
}
