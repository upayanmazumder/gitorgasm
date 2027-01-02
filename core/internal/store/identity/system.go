package identity

import (
	"cmp"
	"context"
	"errors"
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

// Now returns the database clock, read before GitHub confirms grants, so a publication can be
// compared with a revocation time that the database recorded.
func (s *System) Now(ctx context.Context) (time.Time, error) {
	return queries.DatabaseNow(ctx, s.pool)
}

// RefreshGrants atomically bootstraps metadata and publishes grants that GitHub verified with
// this session's token, read from GitHub after readAt. It publishes nothing when the session
// ended (ErrSessionGone), when its grants changed after generation was read
// (ErrGrantsSuperseded), or when GitHub revoked the authorization at or after readAt
// (ErrAuthorizationRevoked). Locks follow revocation: revocation row, user, session.
func (s *System) RefreshGrants(ctx context.Context, p store.Principal, generation int64, readAt time.Time, installations []models.Installation) error {
	installations = byInstallationID(installations)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := store.BindUser(ctx, tx, p); err != nil {
			return err
		}
		revokedAt, err := queries.LockRevocationByUser(ctx, tx, p.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSessionGone
		}
		if err != nil {
			return err
		}
		if err := checkRevocation(revokedAt, readAt); err != nil {
			return err
		}
		if err := queries.LockUser(ctx, tx, p.UserID); err != nil {
			return err
		}
		if err := lockSessionGrants(ctx, tx, p, generation); err != nil {
			return err
		}
		ids := make([]int64, 0, len(installations))
		for i := range installations {
			if err := tenancy.PublishGrantedInstallation(ctx, tx, &installations[i]); err != nil {
				return err
			}
			ids = append(ids, installations[i].ID)
		}
		// The previous release and background jobs still read the user-wide set.
		if err := tenancy.ReplaceUserInstallations(ctx, tx, p.UserID, ids); err != nil {
			return err
		}
		return publishSessionGrants(ctx, tx, p.UserID, p.SessionHash, ids, readAt)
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
// GitHub read the grants after readAt; a revocation at or after that time refuses them
// (ErrAuthorizationRevoked). Locks follow revocation: revocation row, then user (UpsertUser).
func (s *System) PublishOAuth(ctx context.Context, user *models.User, installations []models.Installation, readAt time.Time, previousHash []byte, requestID string, jobs *river.Client[pgx.Tx], seal func(int64) NewSession) error {
	installations = byInstallationID(installations)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		revokedAt, err := queries.LockRevocationByGitHubID(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		if err := checkRevocation(revokedAt, readAt); err != nil {
			return err
		}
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
		if err := publishSessionGrants(ctx, tx, userID, session.IDHash, ids, readAt); err != nil {
			return err
		}
		if previousHash != nil {
			if err := deleteUserSession(ctx, tx, previousHash, userID); err != nil {
				return err
			}
		}
		for _, id := range ids {
			if _, _, err := tenancy.EnqueueSync(ctx, tx, jobs, queue.SyncInstallation{InstallationID: id}); err != nil {
				return err
			}
		}
		return audit.Audit(ctx, tx, audit.AuditEvent{ActorUserID: &userID, Action: "session.created", RequestID: requestID, Metadata: map[string]any{"installations": len(ids)}})
	})
}
