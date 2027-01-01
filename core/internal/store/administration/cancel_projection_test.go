package administration_test

import (
	"reflect"
	"testing"

	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

func TestCancelReturnsTheInterruptedReceiptThatGetShows(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	op := f.insert(t, 1, true)
	if ok, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil || !ok {
		t.Fatalf("claim = %v (%v)", ok, err)
	}
	if err := adminstore.FinishTarget(ctx, f.pool, op.ID, 0, "unchanged", "already_member", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := adminstore.StartTarget(ctx, f.pool, op.ID, 1); err != nil {
		t.Fatal(err)
	}
	// The worker stopped for good: the second target is in flight and the third never started.
	f.exec(t, `UPDATE river_job SET state = 'discarded', attempt = 1, attempted_at = now(), finalized_at = now() WHERE args->>'operation_id' = $1`, op.ID)

	read, err := adminstore.GetOperation(ctx, f.pool, f.actor, 10, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.Status != "interrupted" || read.Results[1].Status != "unknown" || read.Results[2].Status != "not_attempted" {
		t.Fatalf("GET receipt = %+v", read)
	}
	for attempt := range 2 {
		cancelled, err := f.cancel(t, f.actor, 10, op.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(cancelled, read) {
			t.Fatalf("cancel %d receipt = %+v, want the GET receipt %+v", attempt+1, cancelled, read)
		}
	}
	again, err := adminstore.GetOperation(ctx, f.pool, f.actor, 10, op.ID)
	if err != nil || !reflect.DeepEqual(again, read) {
		t.Fatalf("GET after cancel = %+v (%v), want %+v", again, err, read)
	}
	var requested bool
	var audits int
	if err := f.pool.QueryRow(ctx, `SELECT cancel_requested_at IS NOT NULL,
		(SELECT count(*) FROM audit_events WHERE action = 'organization.administration_cancelled')
		FROM administration_operations WHERE id = $1`, op.ID).Scan(&requested, &audits); err != nil {
		t.Fatal(err)
	}
	if requested || audits != 0 {
		t.Fatalf("cancel of an interrupted receipt recorded a request: requested=%v audits=%d", requested, audits)
	}
}
