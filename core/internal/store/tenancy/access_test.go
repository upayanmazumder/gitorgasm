package tenancy_test

import (
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A live access check lifts only the suspension it read before the GitHub request.
func TestStoreLiveAccessKeepsSuspensionRecordedDuringRead(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	inst := &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, inst); err != nil {
		t.Fatal(err)
	}
	userID, err := identity.UpsertUser(ctx, owner, &models.User{ID: 1, Login: "actor"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, owner, userID, []int64{10}); err != nil {
		t.Fatal(err)
	}
	suspendedAt := func() *time.Time {
		t.Helper()
		var at *time.Time
		if err := owner.QueryRow(ctx, `SELECT suspended_at FROM installations WHERE github_id = 10`).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	// The check read no suspension; one was recorded while GitHub answered without it.
	recorded := time.Now().UTC().Truncate(time.Microsecond)
	if err := tenancy.SuspendInstallation(ctx, owner, 10, recorded); err != nil {
		t.Fatal(err)
	}
	if _, err := tenancy.StoreLiveAccess(ctx, owner, userID, inst, nil); err != nil {
		t.Fatal(err)
	}
	if at := suspendedAt(); at == nil || !at.Equal(recorded) {
		t.Fatalf("suspended_at=%v, want the suspension recorded during the check kept", at)
	}
	// A check that read this suspension lifts it when GitHub shows the installation live.
	if _, err := tenancy.StoreLiveAccess(ctx, owner, userID, inst, &recorded); err != nil {
		t.Fatal(err)
	}
	if at := suspendedAt(); at != nil {
		t.Fatalf("suspended_at=%v, want the seen suspension lifted", at)
	}
}
