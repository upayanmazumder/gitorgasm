package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// StoreLiveAccess never changes the account identity resolved before the upstream request.
func StoreLiveAccess(ctx context.Context, q store.DBTX, userID int64, inst *models.Installation) (time.Time, error) {
	var checked time.Time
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
	err = q.QueryRow(ctx, `UPDATE installations i SET permissions = $4, events = $5,
		repository_selection = $6, suspended_at = $7, permissions_checked_at = now(), updated_at = now()
		FROM user_installations ui WHERE ui.installation_id = i.github_id AND ui.user_id = $1
		AND i.github_id = $2 AND i.account_id = $3 AND i.deleted_at IS NULL
		RETURNING i.permissions_checked_at`, userID, inst.ID, inst.Account.ID,
		permissionsJSON, eventsJSON, inst.RepositorySelection, inst.SuspendedAt).Scan(&checked)
	if errors.Is(err, pgx.ErrNoRows) {
		return checked, store.ErrNotFound
	}
	return checked, err
}
