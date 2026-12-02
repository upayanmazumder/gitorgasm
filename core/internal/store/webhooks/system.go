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
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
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

func (s *System) RevokeGitHubUser(ctx context.Context, githubID int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			DELETE FROM user_installations
			 WHERE user_id = (SELECT id FROM users WHERE github_id = $1)`, githubID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM sessions
			 WHERE user_id = (SELECT id FROM users WHERE github_id = $1)`, githubID); err != nil {
			return err
		}
		return audit.Audit(ctx, tx, audit.AuditEvent{Action: "session.revoked_by_github", Target: fmt.Sprintf("github_user:%d", githubID)})
	})
}

var errInstallationExists = errors.New("installation already exists")

// BootstrapInstallation publishes only a new webhook-discovered installation and its first sync.
// A conflicting installation rolls back even a newly inserted account; existing metadata stays tenant-bound.
func (s *System) BootstrapInstallation(ctx context.Context, installation *models.Installation, jobs *river.Client[pgx.Tx]) error {
	if installation == nil || installation.ID <= 0 || installation.Account == nil {
		return errors.New("installation has no account")
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO accounts (github_id, login, type, avatar_url)
			VALUES ($1, $2, $3, $4) ON CONFLICT (github_id) DO NOTHING`,
			installation.Account.ID, installation.Account.Name(), installation.Account.Kind(), installation.Account.AvatarURL); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO installations (github_id, account_id, repository_selection)
			VALUES ($1, $2, $3) ON CONFLICT (github_id) DO NOTHING`,
			installation.ID, installation.Account.ID, installation.RepositorySelection)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errInstallationExists
		}
		if err := tenancy.UpsertInstallation(ctx, tx, installation); err != nil {
			return err
		}
		if err := tenancy.SyncRequested(ctx, tx, installation.ID); err != nil {
			return err
		}
		_, err = jobs.InsertTx(ctx, tx, queue.SyncInstallation{InstallationID: installation.ID}, nil)
		return err
	})
	if errors.Is(err, errInstallationExists) {
		return nil
	}
	return err
}

// RevokeInstallation atomically withdraws an installation and every user's authorization grant.
func (s *System) RevokeInstallation(ctx context.Context, installationID int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE installations SET deleted_at = now(), updated_at = now()
			 WHERE github_id = $1`, installationID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM user_installations WHERE installation_id = $1`, installationID)
		return err
	})
}
