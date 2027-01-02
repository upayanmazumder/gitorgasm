package webhooks

import (
	"strconv"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestBootstrapInstallationPublishesAtomicallyAndNeverReassignsExistingParent(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := NewSystem(testdb.System(t, owner))
	jobs, err := queue.NewInsertClient(testdb.Worker(t, owner))
	if err != nil {
		t.Fatal(err)
	}
	installation := &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	if _, err := owner.Exec(ctx, `ALTER TABLE river_job ADD CONSTRAINT reject_bootstrap CHECK (kind <> 'sync_installation')`); err != nil {
		t.Fatal(err)
	}
	if err := system.BootstrapInstallation(ctx, installation, jobs); err == nil {
		t.Fatal("bootstrap accepted a rejected transactional follow-up")
	}
	var residual int
	if err := owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM accounts) + (SELECT count(*) FROM installations) +
		(SELECT count(*) FROM scoring_presets) + (SELECT count(*) FROM sync_state) + (SELECT count(*) FROM river_job)`).Scan(&residual); err != nil {
		t.Fatal(err)
	}
	if residual != 0 {
		t.Fatalf("failed bootstrap left %d rows", residual)
	}
	if _, err := owner.Exec(ctx, `ALTER TABLE river_job DROP CONSTRAINT reject_bootstrap`); err != nil {
		t.Fatal(err)
	}
	if err := system.BootstrapInstallation(ctx, installation, jobs); err != nil {
		t.Fatal(err)
	}
	var published bool
	if err := owner.QueryRow(ctx, `SELECT
		EXISTS (SELECT FROM installations WHERE github_id=10 AND account_id=100) AND
		EXISTS (SELECT FROM scoring_presets WHERE installation_id=10 AND name='Default' AND is_active) AND
		EXISTS (SELECT FROM sync_state WHERE installation_id=10 AND requested_at IS NOT NULL) AND
		EXISTS (SELECT FROM river_job WHERE kind='sync_installation' AND args->>'installation_id'='10')`).Scan(&published); err != nil {
		t.Fatal(err)
	}
	if !published {
		t.Fatal("bootstrap did not publish metadata, preset, request, and job together")
	}
	installation.Account = &models.Account{ID: 200, Login: "other", Type: "Organization"}
	if err := system.BootstrapInstallation(ctx, installation, jobs); err != nil {
		t.Fatal(err)
	}
	var unchanged bool
	if err := owner.QueryRow(ctx, `SELECT
		EXISTS (SELECT FROM installations WHERE github_id=10 AND account_id=100) AND
		NOT EXISTS (SELECT FROM accounts WHERE github_id=200)`).Scan(&unchanged); err != nil {
		t.Fatal(err)
	}
	if !unchanged {
		t.Fatal("discovery gateway reassigned an existing parent or leaked an unrelated account")
	}
}

func TestRevokeInstallationWithdrawsEveryUsersGrant(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	installation := &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, installation); err != nil {
		t.Fatal(err)
	}
	other := &models.Installation{ID: 20, RepositorySelection: "all", Account: &models.Account{ID: 200, Login: "globex", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, other); err != nil {
		t.Fatal(err)
	}
	for id := int64(1); id <= 2; id++ {
		userID, err := identity.UpsertUser(ctx, owner, &models.User{ID: id, Login: "actor" + strconv.FormatInt(id, 10)})
		if err != nil {
			t.Fatal(err)
		}
		if err := tenancy.ReplaceUserInstallations(ctx, owner, userID, []int64{10}); err != nil {
			t.Fatal(err)
		}
		// Each session holds its own grant; removal must reach all of them.
		testdb.Session(t, owner, userID, 10)
		testdb.Session(t, owner, userID, 10, 20)
	}
	if err := NewSystem(testdb.System(t, owner)).RevokeInstallation(ctx, 10); err != nil {
		t.Fatal(err)
	}
	var withdrawn bool
	if err := owner.QueryRow(ctx, `SELECT
		EXISTS (SELECT FROM installations WHERE github_id=10 AND deleted_at IS NOT NULL) AND
		NOT EXISTS (SELECT FROM user_installations WHERE installation_id=10) AND
		NOT EXISTS (SELECT FROM session_installations WHERE installation_id=10) AND
		(SELECT count(*) FROM session_installations WHERE installation_id=20) = 2`).Scan(&withdrawn); err != nil {
		t.Fatal(err)
	}
	if !withdrawn {
		t.Fatal("installation revocation left active metadata, another user's grant, or removed an unrelated session grant")
	}
}

func TestRevokeGitHubUserRemovesEverySessionGrantAndExpiryStopsRefreshes(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	if err := tenancy.UpsertInstallation(ctx, owner, &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}); err != nil {
		t.Fatal(err)
	}
	var users [2]int64
	for i := range users {
		var err error
		if users[i], err = identity.UpsertUser(ctx, owner, &models.User{ID: int64(i + 1), Login: "actor" + strconv.Itoa(i+1)}); err != nil {
			t.Fatal(err)
		}
		testdb.Session(t, owner, users[i], 10)
		testdb.Session(t, owner, users[i], 10)
	}
	system := NewSystem(testdb.System(t, owner))
	if err := system.ExpireUserGrants(ctx, 2); err != nil {
		t.Fatal(err)
	}
	var expired bool
	if err := owner.QueryRow(ctx, `SELECT bool_and(grants_generation = 1 AND session_grants_verified_at = '-infinity')
		FROM sessions WHERE user_id = $1`, users[1]).Scan(&expired); err != nil || !expired {
		t.Fatalf("expiry did not mark every session for re-verification: %v %v", expired, err)
	}
	if _, err := InsertWebhookDelivery(ctx, owner, WebhookDelivery{
		DeliveryID: "delivery-1", Event: "github_app_authorization", Payload: []byte(`{}`), ReceivedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := system.RevokeGitHubUser(ctx, "delivery-1", 1); err != nil {
		t.Fatal(err)
	}
	var revokedSessions, revokedGrants, kept int
	if err := owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM sessions WHERE user_id = $1),
		(SELECT count(*) FROM session_installations WHERE user_id = $1),
		(SELECT count(*) FROM session_installations WHERE user_id = $2)`, users[0], users[1]).Scan(&revokedSessions, &revokedGrants, &kept); err != nil {
		t.Fatal(err)
	}
	if revokedSessions != 0 || revokedGrants != 0 || kept != 2 {
		t.Fatalf("revocation left sessions=%d grants=%d, other user's grants=%d", revokedSessions, revokedGrants, kept)
	}
}
