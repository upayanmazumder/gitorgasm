package identity

import (
	"context"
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

// RefreshGrants atomically bootstraps metadata and publishes grants that GitHub verified with
// this session's token. It publishes nothing when the session ended (ErrSessionGone) or when its
// grants changed after generation was read (ErrGrantsSuperseded). The session row is locked
// first, the same order as sign-out and revocation.
func (s *System) RefreshGrants(ctx context.Context, p store.Principal, generation int64, installations []models.Installation) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := store.BindUser(ctx, tx, p); err != nil {
			return err
		}
		if err := lockSessionGrants(ctx, tx, p, generation); err != nil {
			return err
		}
		ids := make([]int64, 0, len(installations))
		for i := range installations {
			if err := tenancy.UpsertInstallation(ctx, tx, &installations[i]); err != nil {
				return err
			}
			ids = append(ids, installations[i].ID)
		}
		// The previous release and background jobs still read the user-wide set.
		if err := tenancy.ReplaceUserInstallations(ctx, tx, p.UserID, ids); err != nil {
			return err
		}
		return publishSessionGrants(ctx, tx, p.UserID, p.SessionHash, ids)
	})
}

// PublishOAuth atomically publishes identity, grants, sealed session, audit, and sync jobs.
// seal receives only the resolved user ID, never a privileged transaction.
func (s *System) PublishOAuth(ctx context.Context, user *models.User, installations []models.Installation, requestID string, jobs *river.Client[pgx.Tx], seal func(int64) NewSession) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		userID, err := UpsertUser(ctx, tx, user)
		if err != nil {
			return err
		}
		ids := make([]int64, 0, len(installations))
		for i := range installations {
			if err := tenancy.UpsertInstallation(ctx, tx, &installations[i]); err != nil {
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
		if err := publishSessionGrants(ctx, tx, userID, session.IDHash, ids); err != nil {
			return err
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
