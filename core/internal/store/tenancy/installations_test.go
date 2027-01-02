package tenancy_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func suspendedInstallation(at *time.Time) *models.Installation {
	return &models.Installation{ID: 10, RepositorySelection: "all", SuspendedAt: at,
		Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
}

func storedSuspension(t *testing.T, owner *pgxpool.Pool) *time.Time {
	t.Helper()
	var at *time.Time
	if err := owner.QueryRow(t.Context(), `SELECT suspended_at FROM installations WHERE github_id = 10`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func wantSuspension(t *testing.T, owner *pgxpool.Pool, want time.Time, step string) {
	t.Helper()
	if at := storedSuspension(t, owner); at == nil || !at.Equal(want) {
		t.Fatalf("%s: suspended_at=%v, want %v", step, at, want)
	}
}

// Every writer keeps the later of the stored suspension and GitHub's, and a sync lifts only the one it saw.
func TestInstallationWritersKeepNewestSuspension(t *testing.T) {
	older := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	newer := older.Add(time.Hour)
	seed := func(t *testing.T) *pgxpool.Pool {
		t.Helper()
		owner := testdb.New(t)
		if err := tenancy.UpsertInstallation(t.Context(), owner, suspendedInstallation(&older)); err != nil {
			t.Fatal(err)
		}
		return owner
	}

	t.Run("grant check", func(t *testing.T) {
		owner := seed(t)
		if err := tenancy.PublishGrantedInstallation(t.Context(), owner, suspendedInstallation(&newer)); err != nil {
			t.Fatal(err)
		}
		wantSuspension(t, owner, newer, "newer suspension from a grant check")
		if err := tenancy.PublishGrantedInstallation(t.Context(), owner, suspendedInstallation(&older)); err != nil {
			t.Fatal(err)
		}
		wantSuspension(t, owner, newer, "older suspension from a grant check")
	})

	t.Run("sync", func(t *testing.T) {
		owner := seed(t)
		ctx := t.Context()
		// The sync read no suspension before GitHub answered with a newer one than the stored one.
		after, err := tenancy.RefreshSyncedInstallation(ctx, owner, suspendedInstallation(&newer), tenancy.InstallationRestriction{})
		if err != nil {
			t.Fatal(err)
		}
		wantSuspension(t, owner, newer, "newer suspension from a sync")
		if after.SuspendedAt == nil || !after.SuspendedAt.Equal(newer) {
			t.Fatalf("sync reported suspended_at=%v, want %v", after.SuspendedAt, newer)
		}
		// A sync that saw only the older suspension keeps the newer one when GitHub shows it live.
		if _, err := tenancy.RefreshSyncedInstallation(ctx, owner, suspendedInstallation(nil),
			tenancy.InstallationRestriction{SuspendedAt: &older}); err != nil {
			t.Fatal(err)
		}
		wantSuspension(t, owner, newer, "sync that saw only the older suspension")
		// A sync that saw the newer suspension lifts it.
		if _, err := tenancy.RefreshSyncedInstallation(ctx, owner, suspendedInstallation(nil),
			tenancy.InstallationRestriction{SuspendedAt: &newer}); err != nil {
			t.Fatal(err)
		}
		if at := storedSuspension(t, owner); at != nil {
			t.Fatalf("sync that saw the suspension left suspended_at=%v", at)
		}
	})

	t.Run("live access check", func(t *testing.T) {
		owner := seed(t)
		ctx := t.Context()
		userID, err := identity.UpsertUser(ctx, owner, &models.User{ID: 1, Login: "actor"})
		if err != nil {
			t.Fatal(err)
		}
		if err := tenancy.ReplaceUserInstallations(ctx, owner, userID, []int64{10}); err != nil {
			t.Fatal(err)
		}
		if _, err := tenancy.StoreLiveAccess(ctx, owner, userID, suspendedInstallation(&newer), nil); err != nil {
			t.Fatal(err)
		}
		wantSuspension(t, owner, newer, "newer suspension from a live access check")
	})
}
