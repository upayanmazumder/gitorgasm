package webhook

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestFinishFailedRecordsAfterContextEnds(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := webhooks.InsertWebhookDelivery(ctx, pool, webhooks.WebhookDelivery{DeliveryID: "d-late", Event: "push", Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	w := &Worker{Deliveries: webhooks.NewSystem(testdb.System(t, pool))}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if err := w.finishFailed(ended, "d-late", "apply failed"); err != nil {
		t.Fatalf("finishFailed after cancel: %v", err)
	}
	var reason *string
	if err := pool.QueryRow(ctx, `SELECT last_error FROM webhook_deliveries WHERE delivery_id = 'd-late'`).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason == nil || *reason != "apply failed" {
		t.Fatalf("error = %v, want apply failed", reason)
	}
}

func TestMalformedPayloadRecordsFixedReason(t *testing.T) {
	const marker = "private-marker-5c1d"
	pool := testdb.New(t)
	ctx := t.Context()
	cases := []struct {
		id, payload, want string
	}{
		{"d-time", `{"installation":{"id":1},"pull_request":{"id":2,"updated_at":"` + marker + `"}}`, "invalid payload: invalid timestamp"},
		{"d-type", `{"installation":{"id":1},"pull_request":{"id":"` + marker + `"}}`, "invalid payload: wrong type for pull_request.id"},
		{"d-map", `{"installation":{"id":1,"permissions":{"` + marker + `":3}}}`, "invalid payload: wrong type for installation.permissions"},
	}
	w := &Worker{Pool: pool, Deliveries: webhooks.NewSystem(testdb.System(t, pool))}
	for _, tc := range cases {
		if _, err := webhooks.InsertWebhookDelivery(ctx, pool, webhooks.WebhookDelivery{DeliveryID: tc.id, Event: "pull_request", Payload: []byte(tc.payload)}); err != nil {
			t.Fatal(err)
		}
		err := w.Work(ctx, &river.Job[queue.ProcessWebhook]{Args: queue.ProcessWebhook{DeliveryID: tc.id}})
		var cancelled *river.JobCancelError
		if !errors.As(err, &cancelled) || strings.Contains(err.Error(), marker) {
			t.Fatalf("%s: err = %v, want a cancel without payload content", tc.id, err)
		}
		var reason *string
		if err := pool.QueryRow(ctx, `SELECT last_error FROM webhook_deliveries WHERE delivery_id = $1`, tc.id).Scan(&reason); err != nil {
			t.Fatal(err)
		}
		if reason == nil || *reason != tc.want {
			t.Fatalf("%s: last_error = %v, want %q", tc.id, reason, tc.want)
		}
	}
}
