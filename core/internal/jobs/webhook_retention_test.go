package jobs_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/webhook"
	storemaintenance "github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestPurgeClearsProcessedWebhookPayloadsAfterThreeDays(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	now := time.Now()
	day := 24 * time.Hour
	body := `{"zen":"keep it logically awesome"}`
	deliveries := []struct {
		id        string
		age       time.Duration
		processed bool
		failed    bool
		wantBody  bool
		wantRow   bool
	}{
		{"processed-2d", 2 * day, true, false, true, true},
		{"processed-4d", 4 * day, true, false, false, true},
		{"processed-13d", 13 * day, true, false, false, true},
		{"processed-15d", 15 * day, true, false, false, false},
		{"unprocessed-4d", 4 * day, false, false, true, true},
		{"unprocessed-20d", 20 * day, false, false, true, true},
		{"failed-4d", 4 * day, false, true, true, true},
		{"failed-20d", 20 * day, false, true, true, true},
	}
	for _, d := range deliveries {
		if _, err := pool.Exec(ctx, `
			INSERT INTO webhook_deliveries (delivery_id, event, payload, received_at, processed_at, last_error)
			VALUES ($1, 'ping', convert_to($4, 'UTF8'), $2::timestamptz, CASE WHEN $3::boolean THEN $2::timestamptz END,
			        CASE WHEN $5::boolean THEN 'apply failed' END)`, d.id, now.Add(-d.age), d.processed, body, d.failed); err != nil {
			t.Fatal(err)
		}
	}

	system := storemaintenance.NewSystem(testdb.System(t, pool))
	worker := &maintenance.PurgeWebhookDeliveriesWorker{Maintenance: system, Now: func() time.Time { return now }, Log: slog.New(slog.DiscardHandler)}
	// A second run finds nothing left to clear and changes nothing.
	for range 2 {
		if err := worker.Work(ctx, &river.Job[queue.PurgeWebhookDeliveries]{}); err != nil {
			t.Fatal(err)
		}
	}

	for _, d := range deliveries {
		var size int
		err := pool.QueryRow(ctx, `SELECT octet_length(payload) FROM webhook_deliveries WHERE delivery_id = $1`, d.id).Scan(&size)
		if !d.wantRow {
			if err == nil {
				t.Errorf("%s: row kept, want deleted", d.id)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", d.id, err)
		}
		if want := map[bool]int{true: len(body), false: 0}[d.wantBody]; size != want {
			t.Errorf("%s: payload bytes = %d, want %d", d.id, size, want)
		}
	}

	deliveriesSystem := webhooks.NewSystem(testdb.System(t, pool))
	jobs, err := queue.NewInsertClient(testdb.Worker(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	inserted, err := deliveriesSystem.Accept(ctx, webhooks.WebhookDelivery{DeliveryID: "processed-4d", Event: "ping", Payload: []byte(body)}, jobs)
	if err != nil {
		t.Fatal(err)
	}
	if inserted {
		t.Fatal("redelivery of a cleared delivery was accepted as new")
	}
	var queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1`, (queue.ProcessWebhook{}).Kind()).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 0 {
		t.Fatalf("redelivery queued %d process jobs, want 0", queued)
	}
	// A leftover process job for a cleared delivery finishes without reading the empty body.
	w := &webhook.Worker{Deliveries: deliveriesSystem}
	if err := w.Work(ctx, &river.Job[queue.ProcessWebhook]{Args: queue.ProcessWebhook{DeliveryID: "processed-4d"}}); err != nil {
		t.Fatalf("process cleared delivery: %v", err)
	}
	var lastError *string
	if err := pool.QueryRow(ctx, `SELECT last_error FROM webhook_deliveries WHERE delivery_id = 'processed-4d'`).Scan(&lastError); err != nil {
		t.Fatal(err)
	}
	if lastError != nil {
		t.Fatalf("cleared delivery recorded error %q", *lastError)
	}
}
