package webhooks

import (
	"crypto/sha256"
	"errors"
	"testing"
	"time"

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

func grantInstallation(id, accountID int64, login string) models.Installation {
	return models.Installation{ID: id, RepositorySelection: "all", Account: &models.Account{ID: accountID, Login: login, Type: "Organization"}}
}

func TestRefreshGrantsAfterRevocationWritesNoGrant(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	userID := seedGrantUser(t, owner, 1, "session-a")
	if _, err := InsertWebhookDelivery(ctx, owner, WebhookDelivery{
		DeliveryID: "delivery-1", Event: "github_app_authorization", Payload: []byte(`{}`), ReceivedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := NewSystem(testdb.System(t, owner)).RevokeGitHubUser(ctx, "delivery-1", 1); err != nil {
		t.Fatal(err)
	}
	// The grant read started before the revocation and finishes after it.
	err := identity.NewSystem(testdb.System(t, owner)).RefreshGrants(ctx, userID, sessionHash("session-a"),
		[]models.Installation{grantInstallation(10, 100, "acme")})
	if !errors.Is(err, store.ErrNotFound) {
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
