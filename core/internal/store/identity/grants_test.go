package identity

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func grantFixture(t *testing.T) (*pgxpool.Pool, *System, int64, []models.Installation) {
	t.Helper()
	owner := testdb.New(t)
	userID, err := UpsertUser(t.Context(), owner, &models.User{ID: 1, Login: "actor"})
	if err != nil {
		t.Fatal(err)
	}
	installs := []models.Installation{
		{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}},
		{ID: 20, RepositorySelection: "all", Account: &models.Account{ID: 200, Login: "globex", Type: "Organization"}},
	}
	for i := range installs {
		if err := tenancy.UpsertInstallation(t.Context(), owner, &installs[i]); err != nil {
			t.Fatal(err)
		}
	}
	return owner, NewSystem(testdb.System(t, owner)), userID, installs
}

// dbNow is the database time, as the handlers read it before asking GitHub.
func dbNow(t *testing.T, system *System) time.Time {
	t.Helper()
	now, err := system.Now(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return now
}

func sessionGrants(t *testing.T, owner *pgxpool.Pool, p store.Principal) (grants int, generation int64) {
	t.Helper()
	if err := owner.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM session_installations WHERE session_id_hash = $1),
		COALESCE((SELECT grants_generation FROM sessions WHERE id_hash = $1), -1)`, p.SessionHash).Scan(&grants, &generation); err != nil {
		t.Fatal(err)
	}
	return grants, generation
}

func TestRefreshGrantsPublishesOnlyToItsOwnLiveSession(t *testing.T) {
	owner, system, userID, installs := grantFixture(t)
	ctx := t.Context()
	narrow := testdb.Session(t, owner, userID)
	wide := testdb.Session(t, owner, userID)
	if err := system.RefreshGrants(ctx, wide, 0, dbNow(t, system), installs); err != nil {
		t.Fatal(err)
	}
	if err := system.RefreshGrants(ctx, narrow, 0, dbNow(t, system), installs[:1]); err != nil {
		t.Fatal(err)
	}
	if grants, generation := sessionGrants(t, owner, wide); grants != 2 || generation != 1 {
		t.Fatalf("wide session grants=%d generation=%d after a narrower sign-in", grants, generation)
	}
	if grants, _ := sessionGrants(t, owner, narrow); grants != 1 {
		t.Fatalf("narrow session grants = %d", grants)
	}
	u, err := system.LookupSession(ctx, narrow.SessionHash, time.Minute)
	if err != nil || u.GrantsStale || u.GrantsGeneration != 1 {
		t.Fatalf("published session = %+v %v", u, err)
	}

	// A verification that started before another one published does not overwrite it.
	if err := system.RefreshGrants(ctx, narrow, 0, dbNow(t, system), installs); !errors.Is(err, ErrGrantsSuperseded) {
		t.Fatalf("older verification = %v, want superseded", err)
	}
	if grants, generation := sessionGrants(t, owner, narrow); grants != 1 || generation != 1 {
		t.Fatalf("superseded verification published grants=%d generation=%d", grants, generation)
	}

	// Sign-out removes the session's grants; a later refresh for it publishes nothing anywhere.
	if err := system.DeleteSession(ctx, narrow.SessionHash); err != nil {
		t.Fatal(err)
	}
	if err := system.RefreshGrants(ctx, narrow, 1, dbNow(t, system), installs); !errors.Is(err, ErrSessionGone) {
		t.Fatalf("refresh of a removed session = %v, want ErrSessionGone", err)
	}
	if grants, generation := sessionGrants(t, owner, narrow); grants != 0 || generation != -1 {
		t.Fatalf("removed session left grants=%d generation=%d", grants, generation)
	}
	var userWide int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM user_installations WHERE user_id = $1`, userID).Scan(&userWide); err != nil || userWide != 1 {
		t.Fatalf("rolled-back refresh changed the user-wide set: %d %v", userWide, err)
	}
}

func TestRefreshGrantsWaitsForConcurrentSignOutAndPublishesNothing(t *testing.T) {
	owner, system, userID, installs := grantFixture(t)
	ctx := t.Context()
	p := testdb.Session(t, owner, userID)
	logout, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = logout.Rollback(ctx) }()
	if _, err := logout.Exec(ctx, `DELETE FROM sessions WHERE id_hash = $1`, p.SessionHash); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- system.RefreshGrants(ctx, p, 0, dbNow(t, system), installs) }()
	// Wait until the publication blocks on the session row that sign-out holds.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting bool
		if err := owner.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity
			WHERE datname = current_database() AND usename = 'gitorgasm_system' AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("refresh finished before sign-out committed: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("refresh never waited for the sign-out")
		}
	}
	if err := logout.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrSessionGone) {
		t.Fatalf("refresh after concurrent sign-out = %v, want ErrSessionGone", err)
	}
	var grants, userWide int
	if err := owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM session_installations), (SELECT count(*) FROM user_installations)`).Scan(&grants, &userWide); err != nil {
		t.Fatal(err)
	}
	if grants != 0 || userWide != 0 {
		t.Fatalf("refresh published after sign-out: session grants=%d user grants=%d", grants, userWide)
	}
}

func TestPublishOAuthGrantsOnlyTheNewSession(t *testing.T) {
	owner, system, userID, installs := grantFixture(t)
	ctx := t.Context()
	existing := testdb.Session(t, owner, userID, 10)
	jobs, err := queue.NewInsertClient(testdb.Worker(t, owner))
	if err != nil {
		t.Fatal(err)
	}
	newHash := make([]byte, 32)
	newHash[0] = 9
	err = system.PublishOAuth(ctx, &models.User{ID: 1, Login: "actor"}, installs[1:], dbNow(t, system), nil, "request", jobs, func(int64) NewSession {
		return NewSession{IDHash: newHash, KeyVersion: 1, TokenSealed: []byte{1}, ExpiresAt: time.Now().Add(time.Hour)}
	})
	if err != nil {
		t.Fatal(err)
	}
	if grants, _ := sessionGrants(t, owner, store.Principal{SessionHash: newHash}); grants != 1 {
		t.Fatalf("new session grants = %d, want 1", grants)
	}
	var kept int64
	if err := owner.QueryRow(ctx, `SELECT installation_id FROM session_installations WHERE session_id_hash = $1`, existing.SessionHash).Scan(&kept); err != nil || kept != 10 {
		t.Fatalf("sign-in changed another session's grant: %d %v", kept, err)
	}
	u, err := system.LookupSession(ctx, newHash, time.Minute)
	if err != nil || u.GrantsStale {
		t.Fatalf("new session = %+v %v", u, err)
	}
}
