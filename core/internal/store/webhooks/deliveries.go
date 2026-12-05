package webhooks

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks/webhooksdb"
)

// WebhookDelivery is a stored webhook.
type WebhookDelivery struct {
	DeliveryID     string
	Event          string
	Action         *string
	InstallationID *int64
	Payload        []byte
	ProcessedAt    *time.Time
	ReceivedAt     time.Time
}

var queries = webhooksdb.New()

// InsertWebhookDelivery returns false for an already-stored delivery GUID.
func InsertWebhookDelivery(ctx context.Context, q store.DBTX, d WebhookDelivery) (bool, error) {
	n, err := queries.InsertWebhookDelivery(ctx, q, webhooksdb.InsertWebhookDeliveryParams{
		DeliveryID: d.DeliveryID, Event: d.Event, Action: d.Action, InstallationID: d.InstallationID, Payload: d.Payload,
	})
	return n == 1, err
}

// getWebhookDelivery loads a delivery before its tenant is known.
func getWebhookDelivery(ctx context.Context, q store.DBTX, id string) (*WebhookDelivery, error) {
	row, err := queries.GetWebhookDelivery(ctx, q, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	d := WebhookDelivery(row)
	return &d, err
}

// finishWebhookDelivery marks a delivery processed, or records the failure.
func finishWebhookDelivery(ctx context.Context, q store.DBTX, id string, errText string) error {
	return queries.FinishWebhookDelivery(ctx, q, webhooksdb.FinishWebhookDeliveryParams{ErrText: errText, MaxLen: store.MaxErrorText, DeliveryID: id})
}
