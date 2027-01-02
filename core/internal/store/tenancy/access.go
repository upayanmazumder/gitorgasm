package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy/tenancydb"
)

var queries = tenancydb.New()

// LiveAccess is what a live access check stored: when it ran and the suspension kept afterwards.
type LiveAccess struct {
	CheckedAt   time.Time
	SuspendedAt *time.Time
}

// StoreLiveAccess never changes the account identity resolved before the upstream request.
// seenSuspendedAt is the suspension read before that request; only it may be lifted.
func StoreLiveAccess(ctx context.Context, q store.DBTX, userID int64, inst *models.Installation, seenSuspendedAt *time.Time) (LiveAccess, error) {
	var checked LiveAccess
	perms := inst.Permissions
	if perms == nil {
		perms = map[string]string{}
	}
	events := inst.Events
	if events == nil {
		events = []string{}
	}
	permissionsJSON, err := json.Marshal(perms)
	if err != nil {
		return checked, err
	}
	eventsJSON, err := json.Marshal(events)
	if err != nil {
		return checked, err
	}
	row, err := queries.StoreLiveAccess(ctx, q, tenancydb.StoreLiveAccessParams{
		UserID: userID, InstallationID: inst.ID, AccountID: inst.Account.ID,
		Permissions: permissionsJSON, Events: eventsJSON,
		RepositorySelection: inst.RepositorySelection, SuspendedAt: inst.SuspendedAt, SeenSuspendedAt: seenSuspendedAt,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return checked, store.ErrNotFound
	}
	if err != nil {
		return checked, err
	}
	checked.SuspendedAt = row.SuspendedAt
	if row.PermissionsCheckedAt != nil {
		checked.CheckedAt = *row.PermissionsCheckedAt
	}
	return checked, nil
}
