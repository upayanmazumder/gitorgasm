package webhooks

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func insertRevocationDelivery(t *testing.T, owner *pgxpool.Pool, id string) {
	t.Helper()
	if _, err := InsertWebhookDelivery(t.Context(), owner, WebhookDelivery{
		DeliveryID: id, Event: "github_app_authorization", Payload: []byte(`{}`), ReceivedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
}

// signIn publishes a first or later sign-in whose grants GitHub read after readAt.
func signIn(t *testing.T, owner *pgxpool.Pool, system *identity.System, name string, readAt time.Time, installs ...models.Installation) error {
	t.Helper()
	jobs, err := queue.NewInsertClient(testdb.Worker(t, owner))
	if err != nil {
		t.Fatal(err)
	}
	return system.PublishOAuth(t.Context(), &models.User{ID: 1, Login: "actor"}, installs, readAt, nil, "request", jobs, func(int64) identity.NewSession {
		return identity.NewSession{IDHash: sessionHash(name), KeyVersion: 1, TokenSealed: []byte{1}, ExpiresAt: time.Now().Add(time.Hour)}
	})
}

func authRows(t *testing.T, owner *pgxpool.Pool) (users, sessions, sessionGrants, userGrants int) {
	t.Helper()
	if err := owner.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM sessions),
		(SELECT count(*) FROM session_installations), (SELECT count(*) FROM user_installations)`).Scan(&users, &sessions, &sessionGrants, &userGrants); err != nil {
		t.Fatal(err)
	}
	return users, sessions, sessionGrants, userGrants
}

// A revocation that is processed between the GitHub read and the publication refuses both a first
// sign-in, which has no user row yet, and a grant refresh.
func TestRevocationBetweenReadAndPublicationRefusesTheGrants(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := identity.NewSystem(testdb.System(t, owner))
	deliveries := NewSystem(testdb.System(t, owner))
	acme := grantInstallation(10, 100, "acme")

	readAt := dbNow(t, system)
	insertRevocationDelivery(t, owner, "delivery-1")
	if err := deliveries.RevokeGitHubUser(ctx, "delivery-1", 1); err != nil {
		t.Fatal(err)
	}
	if err := signIn(t, owner, system, "first", readAt, acme); !errors.Is(err, identity.ErrAuthorizationRevoked) {
		t.Fatalf("first sign-in read before the revocation = %v, want refused", err)
	}
	if users, sessions, sessionGrants, userGrants := authRows(t, owner); users+sessions+sessionGrants+userGrants != 0 {
		t.Fatalf("refused sign-in wrote users=%d sessions=%d grants=%d/%d", users, sessions, sessionGrants, userGrants)
	}

	// A sign-in that read GitHub after the revocation comes from a new authorization.
	if err := signIn(t, owner, system, "second", dbNow(t, system), acme); err != nil {
		t.Fatal(err)
	}
	u, err := system.LookupSession(ctx, sessionHash("second"), time.Minute)
	if err != nil || u.GrantsStale {
		t.Fatalf("sign-in after the revocation = %+v %v", u, err)
	}
	u.SessionHash = sessionHash("second")

	// Its refresh reads, a second revocation is processed, then the refresh publishes.
	readAt = dbNow(t, system)
	insertRevocationDelivery(t, owner, "delivery-2")
	if err := deliveries.RevokeGitHubUser(ctx, "delivery-2", 1); err != nil {
		t.Fatal(err)
	}
	if err := system.RefreshGrants(ctx, u.Principal(), u.GrantsGeneration, readAt, []models.Installation{acme}); !errors.Is(err, identity.ErrAuthorizationRevoked) {
		t.Fatalf("refresh read before the revocation = %v, want refused", err)
	}
	if _, sessions, sessionGrants, userGrants := authRows(t, owner); sessions+sessionGrants+userGrants != 0 {
		t.Fatalf("revocation left sessions=%d grants=%d/%d", sessions, sessionGrants, userGrants)
	}
}

// A revocation processed late ends only sessions whose grants were read before GitHub sent it. A
// sign-in read after its receipt stays, with exactly its own grants in the user-wide set.
func TestDelayedRevocationKeepsNewerSignIn(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := identity.NewSystem(testdb.System(t, owner))
	acme, beta := grantInstallation(10, 100, "acme"), grantInstallation(20, 200, "beta")
	if err := signIn(t, owner, system, "old", dbNow(t, system), acme, beta); err != nil {
		t.Fatal(err)
	}
	insertRevocationDelivery(t, owner, "delivery-1")
	// The user authorizes again before the worker processes the revocation.
	if err := signIn(t, owner, system, "new", dbNow(t, system), acme); err != nil {
		t.Fatal(err)
	}
	if err := NewSystem(testdb.System(t, owner)).RevokeGitHubUser(ctx, "delivery-1", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := system.LookupSession(ctx, sessionHash("old"), time.Minute); err == nil {
		t.Fatal("the session read before the revocation is still signed in")
	}
	u, err := system.LookupSession(ctx, sessionHash("new"), time.Minute)
	if err != nil || u.GrantsStale {
		t.Fatalf("newer sign-in = %+v %v, want signed in with fresh grants", u, err)
	}
	var userWide []int64
	if err := owner.QueryRow(ctx, `SELECT coalesce(array_agg(installation_id ORDER BY installation_id), '{}') FROM user_installations`).Scan(&userWide); err != nil {
		t.Fatal(err)
	}
	if len(userWide) != 1 || userWide[0] != 10 {
		t.Fatalf("user-wide grants = %v, want only the newer session's [10]", userWide)
	}
	// A retry of the same delivery changes nothing.
	if err := NewSystem(testdb.System(t, owner)).RevokeGitHubUser(ctx, "delivery-1", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := system.LookupSession(ctx, sessionHash("new"), time.Minute); err != nil {
		t.Fatalf("retried delivery ended the newer sign-in: %v", err)
	}
}

// A first sign-in and a revocation for the same GitHub user, with no user row yet, serialize on the
// revocation row in either order.
func TestFirstSignInAndRevocationSerialize(t *testing.T) {
	t.Run("revocation first", func(t *testing.T) {
		owner := testdb.New(t)
		ctx := t.Context()
		system := identity.NewSystem(testdb.System(t, owner))
		readAt := dbNow(t, system)
		revocation, err := owner.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = revocation.Rollback(ctx) }()
		if _, err := revocation.Exec(ctx, `INSERT INTO github_user_revocations (github_id, revoked_at) VALUES (1, now())`); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- signIn(t, owner, system, "first", readAt, grantInstallation(10, 100, "acme")) }()
		waitForLockWaits(t, owner, 1)
		if err := revocation.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, identity.ErrAuthorizationRevoked) {
			t.Fatalf("sign-in that waited for the revocation = %v, want refused", err)
		}
	})
	t.Run("sign-in first", func(t *testing.T) {
		owner := testdb.New(t)
		ctx := t.Context()
		insertRevocationDelivery(t, owner, "delivery-1")
		// A first sign-in holds the revocation row, then writes its user and session with grants read
		// before the delivery arrived.
		held, err := owner.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = held.Rollback(ctx) }()
		for _, sql := range []string{
			`INSERT INTO github_user_revocations (github_id) VALUES (1)`,
			`INSERT INTO users (github_id, login) VALUES (1, 'actor')`,
			`INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at, grants_read_at)
			 SELECT decode(md5('first') || md5('first'), 'hex'), id, 1, '\x01', now() + interval '1 hour', now() - interval '1 minute'
			   FROM users WHERE github_id = 1`,
		} {
			if _, err := held.Exec(ctx, sql); err != nil {
				t.Fatal(err)
			}
		}
		done := make(chan error, 1)
		go func() { done <- NewSystem(testdb.System(t, owner)).RevokeGitHubUser(ctx, "delivery-1", 1) }()
		waitForLockWaits(t, owner, 1)
		if err := held.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if _, sessions, _, _ := authRows(t, owner); sessions != 0 {
			t.Fatalf("revocation that waited for the first sign-in left %d sessions", sessions)
		}
	})
}
