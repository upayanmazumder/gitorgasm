package webhooks

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks/webhooksdb"
)

// System owns global delivery discovery and authorization revocation.
type System struct {
	pool *pgxpool.Pool
}

func NewSystem(pool *pgxpool.Pool) *System { return &System{pool: pool} }

// Accept atomically records a delivery and its processing job.
func (s *System) Accept(ctx context.Context, delivery WebhookDelivery, jobs *river.Client[pgx.Tx]) (bool, error) {
	var inserted bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		inserted, err = InsertWebhookDelivery(ctx, tx, delivery)
		if err != nil || !inserted {
			return err
		}
		_, err = jobs.InsertTx(ctx, tx, queue.ProcessWebhook{DeliveryID: delivery.DeliveryID}, nil)
		return err
	})
	return inserted, err
}

func (s *System) Get(ctx context.Context, deliveryID string) (*WebhookDelivery, error) {
	return getWebhookDelivery(ctx, s.pool, deliveryID)
}

func (s *System) Finish(ctx context.Context, deliveryID, errText string) error {
	return finishWebhookDelivery(ctx, s.pool, deliveryID, errText)
}

// RevokeGitHubUser withdraws a user's sessions and grants and completes the delivery in one transaction.
// A delivery that already completed changes nothing, so a retry cannot remove a later sign-in.
// The delivery's receipt time is kept per GitHub user, also before a user row exists: sign-in and
// grant refresh refuse grants read at or before it, and sessions whose grants were read after it
// stay signed in. Locks: delivery, revocation row, user, as sign-in and refresh after the delivery.
func (s *System) RevokeGitHubUser(ctx context.Context, deliveryID string, githubID int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		processed, err := queries.LockWebhookDelivery(ctx, tx, deliveryID)
		if errors.Is(err, pgx.ErrNoRows) {
			return store.ErrNotFound
		}
		if err != nil || processed {
			return err
		}
		revokedAt, err := queries.RecordGitHubUserRevocation(ctx, tx, webhooksdb.RecordGitHubUserRevocationParams{GithubID: githubID, DeliveryID: deliveryID})
		if err != nil {
			return err
		}
		if revokedAt == nil {
			return errors.New("revocation recorded no time")
		}
		// The user row lock orders this after or before a whole grant refresh or sign-in.
		if err := queries.LockGitHubUser(ctx, tx, githubID); err != nil {
			return err
		}
		// User-wide grants before session grants, in the order of an installation removal.
		if err := queries.LockUserInstallationsByGitHubUser(ctx, tx, githubID); err != nil {
			return err
		}
		if err := queries.LockSessionsByGitHubUser(ctx, tx, githubID); err != nil {
			return err
		}
		if err := queries.LockSessionInstallationsByGitHubUser(ctx, tx, githubID); err != nil {
			return err
		}
		if err := queries.DeleteSessionsReadBefore(ctx, tx, webhooksdb.DeleteSessionsReadBeforeParams{GithubID: githubID, RevokedAt: *revokedAt}); err != nil {
			return err
		}
		// The user-wide set keeps only what a remaining session proved.
		if err := queries.PruneUserInstallationsToSessions(ctx, tx, githubID); err != nil {
			return err
		}
		if err := audit.Audit(ctx, tx, audit.AuditEvent{Action: "session.revoked_by_github", Target: fmt.Sprintf("github_user:%d", githubID)}); err != nil {
			return err
		}
		return finishWebhookDelivery(ctx, tx, deliveryID, "")
	})
}

// ExpireUserGrants makes every session of a GitHub user re-verify its installation grants on the next request.
func (s *System) ExpireUserGrants(ctx context.Context, githubID int64) error {
	return queries.ExpireUserGrants(ctx, s.pool, githubID)
}

var errInstallationExists = errors.New("installation already exists")

// BootstrapInstallation publishes only a new webhook-discovered installation and its first sync.
// A conflicting installation rolls back even a newly inserted account; existing metadata stays tenant-bound.
func (s *System) BootstrapInstallation(ctx context.Context, installation *models.Installation, jobs *river.Client[pgx.Tx]) error {
	if installation == nil || installation.ID <= 0 || installation.Account == nil {
		return errors.New("installation has no account")
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := queries.InsertAccountIfAbsent(ctx, tx, webhooksdb.InsertAccountIfAbsentParams{
			GithubID: installation.Account.ID, Login: installation.Account.Name(), Type: installation.Account.Kind(),
			AvatarUrl: &installation.Account.AvatarURL,
		}); err != nil {
			return err
		}
		inserted, err := queries.InsertInstallationIfAbsent(ctx, tx, webhooksdb.InsertInstallationIfAbsentParams{
			GithubID: installation.ID, AccountID: installation.Account.ID, RepositorySelection: installation.RepositorySelection,
		})
		if err != nil {
			return err
		}
		if inserted == 0 {
			return errInstallationExists
		}
		if err := tenancy.UpsertInstallation(ctx, tx, installation); err != nil {
			return err
		}
		_, _, err = tenancy.EnqueueSync(ctx, tx, jobs, queue.SyncInstallation{InstallationID: installation.ID})
		return err
	})
	if errors.Is(err, errInstallationExists) {
		return nil
	}
	return err
}

// RevokeInstallation atomically withdraws an installation and every user's and session's grant.
func (s *System) RevokeInstallation(ctx context.Context, installationID int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := queries.SoftDeleteInstallation(ctx, tx, installationID); err != nil {
			return err
		}
		if err := queries.DeleteUserInstallationsByInstallation(ctx, tx, installationID); err != nil {
			return err
		}
		if err := queries.LockSessionInstallationsByInstallation(ctx, tx, installationID); err != nil {
			return err
		}
		return queries.DeleteSessionInstallationsByInstallation(ctx, tx, installationID)
	})
}
