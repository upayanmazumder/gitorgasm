package contributions_test

import (
	"testing"
	"time"
)

// The claim goes by the first request, so a source that keeps being re-marked still gets its turn.
func TestClaimOrdersByFirstRequest(t *testing.T) {
	f := newFixture(t)
	f.mark(t, "issue:1", false, false)
	f.mark(t, "issue:2", false, false)
	f.exec(t, `UPDATE contribution_dirty_sources SET first_requested_at = now() - interval '2 hours', requested_at = now() WHERE source_scope = 'issue:1';
		UPDATE contribution_dirty_sources SET first_requested_at = now() - interval '1 hour', requested_at = now() - interval '1 hour' WHERE source_scope = 'issue:2'`)
	if d := f.dirty(t, sourceTime.Add(time.Hour)); d == nil || d.SourceScope != "issue:1" {
		t.Fatalf("claimed %+v, want the source waiting since its first request", d)
	}
}
