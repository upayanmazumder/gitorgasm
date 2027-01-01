package notifications

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/notifications/notificationsdb"
)

// PushSubscription is one browser's Web Push endpoint and receiver keys.
type PushSubscription struct {
	Endpoint  string
	P256dh    string
	Auth      string
	UserAgent *string
}

// ErrEndpointTaken means another user stored the endpoint after the claim; claim it again.
var ErrEndpointTaken = errors.New("push endpoint stored by another user")

// SaveSubscription stores s for the caller. Run System.ClaimEndpoint first: RLS hides a row
// that another user owns, so the upsert cannot take it over and returns ErrEndpointTaken.
func SaveSubscription(ctx context.Context, q store.DBTX, userID int64, s PushSubscription) error {
	err := queries.UpsertPushSubscription(ctx, q, notificationsdb.UpsertPushSubscriptionParams{
		Endpoint: s.Endpoint, UserID: userID, P256dh: s.P256dh, Auth: s.Auth, UserAgent: s.UserAgent})
	// The conflicting row fails the update policy with insufficient_privilege.
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "42501" {
		return errors.Join(ErrEndpointTaken, err)
	}
	return err
}

// RemoveSubscription deletes one of the caller's subscriptions. An unknown endpoint changes nothing.
func RemoveSubscription(ctx context.Context, q store.DBTX, userID int64, endpoint string) error {
	return queries.DeletePushSubscription(ctx, q, notificationsdb.DeletePushSubscriptionParams{
		Endpoint: endpoint, UserID: userID})
}
