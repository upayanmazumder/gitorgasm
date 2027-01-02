package identity

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// System owns narrow authentication bootstrap operations that precede tenant grants.
type System struct {
	pool *pgxpool.Pool
}

func NewSystem(pool *pgxpool.Pool) *System { return &System{pool: pool} }

func (s *System) LookupSession(ctx context.Context, hash []byte, maxGrantAge time.Duration) (*SessionUser, error) {
	return lookupSession(ctx, s.pool, hash, maxGrantAge)
}

func (s *System) DeleteSession(ctx context.Context, hash []byte) error {
	return deleteSession(ctx, s.pool, hash)
}

// RefreshGrants atomically bootstraps metadata and publishes upstream-verified grants.
// It returns store.ErrNotFound and writes nothing when the session ended during the GitHub read.
func (s *System) RefreshGrants(ctx context.Context, userID int64, sessionHash []byte, installations []models.Installation) error {
	installations = byInstallationID(installations)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := store.BindUser(ctx, tx, userID); err != nil {
			return err
		}
		if err := queries.LockUser(ctx, tx, userID); err != nil {
			return err
		}
		if err := MarkGrantsVerified(ctx, tx, sessionHash); err != nil {
			return err
		}
		ids := make([]int64, 0, len(installations))
		for i := range installations {
			if err := tenancy.PublishGrantedInstallation(ctx, tx, &installations[i]); err != nil {
				return err
			}
			ids = append(ids, installations[i].ID)
		}
		return tenancy.ReplaceUserInstallations(ctx, tx, userID, ids)
	})
}

// byInstallationID returns a copy sorted by ID, so concurrent writers lock installations in one order.
func byInstallationID(installations []models.Installation) []models.Installation {
	sorted := slices.Clone(installations)
	slices.SortFunc(sorted, func(a, b models.Installation) int { return cmp.Compare(a.ID, b.ID) })
	return sorted
}

// PublishOAuth atomically publishes identity, grants, sealed session, audit, and sync jobs.
// It retires the browser's previous session (previousHash, may be nil) when it belongs to the same user.
// seal receives only the resolved user ID, never a privileged transaction.
// UpsertUser locks the user row first, as RefreshGrants and revocation do.
func (s *System) PublishOAuth(ctx context.Context, user *models.User, installations []models.Installation, previousHash []byte, requestID string, jobs *river.Client[pgx.Tx], seal func(int64) NewSession) error {
	installations = byInstallationID(installations)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		userID, err := UpsertUser(ctx, tx, user)
		if err != nil {
			return err
		}
		ids := make([]int64, 0, len(installations))
		for i := range installations {
			if err := tenancy.PublishGrantedInstallation(ctx, tx, &installations[i]); err != nil {
				return err
			}
			ids = append(ids, installations[i].ID)
		}
		if err := tenancy.ReplaceUserInstallations(ctx, tx, userID, ids); err != nil {
			return err
		}
		session := seal(userID)
		session.UserID = userID
		if err := CreateSession(ctx, tx, session); err != nil {
			return err
		}
		if previousHash != nil {
			if err := deleteUserSession(ctx, tx, previousHash, userID); err != nil {
				return err
			}
		}
		for _, id := range ids {
			if err := tenancy.SyncRequested(ctx, tx, id); err != nil {
				return err
			}
			if _, err := jobs.InsertTx(ctx, tx, queue.SyncInstallation{InstallationID: id}, nil); err != nil {
				return err
			}
		}
		return audit.Audit(ctx, tx, audit.AuditEvent{ActorUserID: &userID, Action: "session.created", RequestID: requestID, Metadata: map[string]any{"installations": len(ids)}})
	})
}
