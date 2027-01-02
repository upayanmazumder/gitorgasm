package webhooks

import (
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func seedGrantUser(t *testing.T, owner *pgxpool.Pool, githubID int64, hash string) int64 {
	t.Helper()
	userID, err := identity.UpsertUser(t.Context(), owner, &models.User{ID: githubID, Login: "actor" + hash})
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.CreateSession(t.Context(), owner, identity.NewSession{
		IDHash: sessionHash(hash), UserID: userID, KeyVersion: 1, TokenSealed: []byte("sealed"), ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	return userID
}

func sessionHash(name string) []byte {
	sum := sha256.Sum256([]byte(name))
	return sum[:]
}

func principal(userID int64, name string) store.Principal {
	return store.Principal{UserID: userID, SessionHash: sessionHash(name)}
}

// dbNow is the database time, as the handlers read it before asking GitHub.
func dbNow(t *testing.T, system *identity.System) time.Time {
	t.Helper()
	now, err := system.Now(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return now
}

func grantInstallation(id, accountID int64, login string) models.Installation {
	return models.Installation{ID: id, RepositorySelection: "all", Account: &models.Account{ID: accountID, Login: login, Type: "Organization"}}
}

// waitForLockWaits returns once n backends of the test database wait on a lock.
func waitForLockWaits(t *testing.T, owner *pgxpool.Pool, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := owner.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d backends wait on a lock, want %d", waiting, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRefreshGrantsAfterRevocationWritesNoGrant(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	userID := seedGrantUser(t, owner, 1, "session-a")
	system := identity.NewSystem(testdb.System(t, owner))
	readAt := dbNow(t, system)
	if _, err := InsertWebhookDelivery(ctx, owner, WebhookDelivery{
		DeliveryID: "delivery-1", Event: "github_app_authorization", Payload: []byte(`{}`), ReceivedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := NewSystem(testdb.System(t, owner)).RevokeGitHubUser(ctx, "delivery-1", 1); err != nil {
		t.Fatal(err)
	}
	// The grant read started before the revocation and finishes after it.
	err := system.RefreshGrants(ctx, principal(userID, "session-a"), 0, readAt,
		[]models.Installation{grantInstallation(10, 100, "acme")})
	if !errors.Is(err, identity.ErrAuthorizationRevoked) {
		t.Fatalf("refresh for a revoked session returned %v, want not found", err)
	}
	var grants int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM user_installations WHERE user_id = $1`, userID).Scan(&grants); err != nil {
		t.Fatal(err)
	}
	if grants != 0 {
		t.Fatalf("refresh for a revoked session wrote %d grants", grants)
	}
}

func TestConcurrentGrantRefreshesLockInstallationsInOneOrder(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	first := seedGrantUser(t, owner, 1, "session-a")
	second := seedGrantUser(t, owner, 2, "session-b")
	system := identity.NewSystem(testdb.System(t, owner))
	acme, beta := grantInstallation(10, 100, "acme"), grantInstallation(20, 200, "beta")
	if err := system.RefreshGrants(ctx, principal(first, "session-a"), 0, dbNow(t, system), []models.Installation{acme, beta}); err != nil {
		t.Fatal(err)
	}

	held, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback(t.Context()) }()
	if _, err := held.Exec(ctx, `SELECT 1 FROM accounts WHERE github_id = 100 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	readAt := dbNow(t, system)
	go func() {
		results <- system.RefreshGrants(ctx, principal(first, "session-a"), 1, readAt, []models.Installation{acme, beta})
	}()
	waitForLockWaits(t, owner, 1)
	go func() {
		results <- system.RefreshGrants(ctx, principal(second, "session-b"), 0, readAt, []models.Installation{beta, acme})
	}()
	waitForLockWaits(t, owner, 2)
	if err := held.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatalf("concurrent grant refresh failed: %v", err)
		}
	}
}

// auditAsUser records an audit event with the user as actor, as a request does after its own writes.
func auditAsUser(t *testing.T, tx pgx.Tx, userID int64) error {
	t.Helper()
	if _, err := tx.Exec(t.Context(), `INSERT INTO audit_events (actor_user_id, action) VALUES ($1, 'test.audit')`, userID); err != nil {
		return err
	}
	return tx.Commit(t.Context())
}

func TestGrantRefreshLetsSameUserRequestAuditWhileItWaits(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	userID := seedGrantUser(t, owner, 1, "session-a")
	system := identity.NewSystem(testdb.System(t, owner))
	acme := grantInstallation(10, 100, "acme")
	if err := system.RefreshGrants(ctx, principal(userID, "session-a"), 0, dbNow(t, system), []models.Installation{acme}); err != nil {
		t.Fatal(err)
	}
	// Another request of the same user holds the default preset, as activating a preset does.
	request, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = request.Rollback(t.Context()) }()
	if _, err := request.Exec(ctx, `UPDATE scoring_presets SET updated_at = now() WHERE installation_id = 10 AND name = 'Default'`); err != nil {
		t.Fatal(err)
	}
	refreshed := make(chan error, 1)
	readAt := dbNow(t, system)
	go func() {
		refreshed <- system.RefreshGrants(ctx, principal(userID, "session-a"), 1, readAt, []models.Installation{acme})
	}()
	waitForLockWaits(t, owner, 1)
	if err := auditAsUser(t, request, userID); err != nil {
		t.Fatalf("audit by the same user during a grant refresh: %v", err)
	}
	if err := <-refreshed; err != nil {
		t.Fatalf("grant refresh: %v", err)
	}
}

func TestRevocationLetsSameUserRequestAuditWhileItWaits(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	userID := seedGrantUser(t, owner, 1, "session-a")
	if _, err := InsertWebhookDelivery(ctx, owner, WebhookDelivery{
		DeliveryID: "delivery-1", Event: "github_app_authorization", Payload: []byte(`{}`), ReceivedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	// Another request of the same user holds its session row, as a grant check does.
	request, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = request.Rollback(t.Context()) }()
	if _, err := request.Exec(ctx, `UPDATE sessions SET grants_verified_at = now() WHERE id_hash = $1`, sessionHash("session-a")); err != nil {
		t.Fatal(err)
	}
	revoked := make(chan error, 1)
	go func() { revoked <- NewSystem(testdb.System(t, owner)).RevokeGitHubUser(ctx, "delivery-1", 1) }()
	waitForLockWaits(t, owner, 1)
	if err := auditAsUser(t, request, userID); err != nil {
		t.Fatalf("audit by the same user during a revocation: %v", err)
	}
	if err := <-revoked; err != nil {
		t.Fatalf("revocation: %v", err)
	}
	var sessions int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE user_id = $1`, userID).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 {
		t.Fatalf("revocation left %d sessions", sessions)
	}
}
