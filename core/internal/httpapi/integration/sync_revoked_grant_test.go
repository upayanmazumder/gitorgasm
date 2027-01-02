package integration_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A grant withdrawn after the organization resolved answers 404, not 500, and records nothing.
func TestSyncRequestAfterGrantWithdrawnReturnsNotFound(t *testing.T) {
	h := newHarness(t)
	s := h.seedTenant(1, "acme", 100, 10)
	ctx := t.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The uncommitted delete stays invisible to resolution; the lock holds the status read until it commits.
	if _, err := tx.Exec(ctx, `DELETE FROM session_installations WHERE installation_id = 10`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `LOCK TABLE sync_state IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- h.serve("POST", "/v1/organizations/acme/sync", s, nil) }()
	h.waitForLockWaits(1)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	if rec.Code != http.StatusNotFound || decode[apiError](t, rec).Error.Code != "organization_not_found" {
		t.Fatalf("sync after withdrawn grant = %d %s, want 404", rec.Code, rec.Body.String())
	}
	var jobs, audits int
	if err := h.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM river_job WHERE kind = 'sync_installation'),
		(SELECT count(*) FROM audit_events WHERE action = 'installation.sync_requested')`).Scan(&jobs, &audits); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 || audits != 0 {
		t.Fatalf("jobs = %d, audits = %d, want none", jobs, audits)
	}
}
