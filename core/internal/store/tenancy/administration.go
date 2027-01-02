package tenancy

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy/tenancydb"
)

// AdministrationInstallation is the tenant identity authorized by a current grant.
type AdministrationInstallation struct {
	Organization   string
	AccountID      int64
	InstallationID int64
	AccountType    string
	Suspended      bool
	SuspendedAt    *time.Time
}

// AccessibleAdministrationInstallation resolves tenant access before any upstream call.
func AccessibleAdministrationInstallation(ctx context.Context, q store.DBTX, userID int64, login string) (*AdministrationInstallation, error) {
	row, err := queries.GetAccessibleAdministrationInstallation(ctx, q,
		tenancydb.GetAccessibleAdministrationInstallationParams{UserID: userID, Login: login})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &AdministrationInstallation{
		Organization: row.Login, AccountID: row.AccountID, InstallationID: row.InstallationID,
		AccountType: row.Type, Suspended: row.Suspended, SuspendedAt: row.SuspendedAt,
	}, nil
}
