package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
)

// Worker applies a stored webhook delivery.
type Worker struct {
	river.WorkerDefaults[queue.ProcessWebhook]
	Pool       *pgxpool.Pool
	Deliveries *webhooks.System
	GitHub     *github.Client
}

// Work applies one stored delivery once. A missing delivery cancels the job; a failure is recorded on the delivery.
func (w *Worker) Work(ctx context.Context, job *river.Job[queue.ProcessWebhook]) error {
	d, err := w.Deliveries.Get(ctx, job.Args.DeliveryID)
	if errors.Is(err, store.ErrNotFound) {
		return river.JobCancel(err)
	}
	if err != nil {
		return err
	}
	if d.ProcessedAt != nil {
		return nil
	}
	var p webhookPayload
	if err := json.Unmarshal(d.Payload, &p); err != nil {
		reason := decodeFailure(err)
		return river.JobCancel(errors.Join(errors.New(reason), w.finishFailed(ctx, d.DeliveryID, reason)))
	}
	if d.Event == "github_app_authorization" && p.Action == "revoked" && p.Sender != nil {
		if err := w.Deliveries.RevokeGitHubUser(ctx, d.DeliveryID, p.Sender.ID); err != nil {
			return errors.Join(err, w.finishFailed(ctx, d.DeliveryID, err.Error()))
		}
		return nil
	}
	if err := w.apply(ctx, d.Event, &p, d.ReceivedAt); err != nil {
		return errors.Join(err, w.finishFailed(ctx, d.DeliveryID, err.Error()))
	}
	return w.Deliveries.Finish(ctx, d.DeliveryID, "")
}

// finishFailed records a failure even when ctx has ended, so the delivery row shows why it stopped.
func (w *Worker) finishFailed(ctx context.Context, deliveryID, reason string) error {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := w.Deliveries.Finish(finishCtx, deliveryID, reason); err != nil {
		return fmt.Errorf("record webhook failure: %w", err)
	}
	return nil
}

// schemaField matches the dotted field paths of webhookPayload.
var schemaField = regexp.MustCompile(`^[a-z_]{1,40}(\.[a-z_]{1,40})?$`)

// decodeFailure names a payload decoding failure with a fixed reason and, where known, the schema field.
func decodeFailure(err error) string {
	var syntax *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	var parseErr *time.ParseError
	switch {
	case errors.As(err, &parseErr):
		return "invalid payload: invalid timestamp"
	case errors.As(err, &typeErr) && schemaField.MatchString(schemaPath(typeErr.Field)):
		return "invalid payload: wrong type for " + schemaPath(typeErr.Field)
	case errors.As(err, &typeErr):
		return "invalid payload: wrong field type"
	case errors.As(err, &syntax):
		return "invalid payload: malformed JSON"
	default:
		return "invalid payload"
	}
}

// schemaPath keeps the first two path segments, which are struct fields of webhookPayload.
func schemaPath(field string) string {
	parts := strings.SplitN(field, ".", 3)
	return strings.Join(parts[:min(len(parts), 2)], ".")
}
