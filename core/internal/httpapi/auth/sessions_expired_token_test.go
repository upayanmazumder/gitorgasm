package auth

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// Without a GitHub client, a session whose grants need confirmation gets 503 github_not_configured
// also when its access token has expired and it has no usable refresh token.
func TestRequireSessionWithoutGitHubRefusesStaleGrantsWithExpiredToken(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	userID, err := identity.UpsertUser(ctx, pool, &models.User{ID: 42, Login: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	keyring, err := secure.NewKeyring(1, make([]byte, 32), nil)
	if err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Hour)
	if err := identity.CreateSession(ctx, pool, identity.NewSession{IDHash: secure.Hash("cookie"), UserID: userID, KeyVersion: keyring.Version(),
		TokenSealed: keyring.Seal([]byte("token"), []byte(strconv.FormatInt(userID, 10))), TokenExpiresAt: &expired,
		ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET session_grants_verified_at = now() - interval '1 day',
		grants_verified_at = now() - interval '1 day' WHERE id_hash = $1`, secure.Hash("cookie")); err != nil {
		t.Fatal(err)
	}
	h := Handler{Pool: testdb.API(t, pool), Identity: identity.NewSystem(testdb.System(t, pool)), Keyring: keyring, Cfg: &config.Config{}, Log: slog.New(slog.DiscardHandler)}
	called := false
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "cookie"})
	rec := httptest.NewRecorder()
	h.RequireSession(func(http.ResponseWriter, *http.Request, *identity.SessionUser) { called = true })(rec, req)
	if called || rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"github_not_configured"`) {
		t.Fatalf("stale session with an expired token without GitHub: called=%v %d %s", called, rec.Code, rec.Body)
	}
}
