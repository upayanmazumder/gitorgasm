package organization

import (
	"context"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type fakeReads struct {
	statuses []tenancy.SyncStatus
	live     int64
	reads    int
}

func (f *fakeReads) status(context.Context) (tenancy.SyncStatus, error) {
	s := f.statuses[min(f.reads, len(f.statuses)-1)]
	f.reads++
	return s, nil
}

func (f *fakeReads) liveJob(context.Context) (int64, bool, error) { return f.live, f.live != 0, nil }

func TestDecideSync(t *testing.T) {
	gap := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name        string
		reads       fakeReads
		cooldown    bool
		join        int64
		statusReads int
	}{
		{"never synced queues a pass", fakeReads{statuses: []tenancy.SyncStatus{{State: "never"}}}, false, 0, 1},
		{"a failed sync can be retried", fakeReads{statuses: []tenancy.SyncStatus{{State: "failed"}}}, false, 0, 1},
		{"a success inside the gap is refused", fakeReads{statuses: []tenancy.SyncStatus{{State: "succeeded", NextSyncAt: &gap}}}, true, 0, 1},
		{"a running pass is joined", fakeReads{statuses: []tenancy.SyncStatus{{State: "running"}}, live: 7}, false, 7, 1},
		{"a queued pass is joined", fakeReads{statuses: []tenancy.SyncStatus{{State: "queued"}}, live: 9}, false, 9, 1},
		{
			// The pass succeeded between the status read and the job lookup. Queuing would run a
			// second pass inside the gap, so the request must be refused.
			"a pass that finishes between the reads starts the gap",
			fakeReads{statuses: []tenancy.SyncStatus{{State: "running"}, {State: "succeeded", NextSyncAt: &gap}}}, true, 0, 2,
		},
		{
			"a pass that finishes with an error between the reads can be retried",
			fakeReads{statuses: []tenancy.SyncStatus{{State: "running"}, {State: "failed"}}}, false, 0, 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decideSync(t.Context(), &tc.reads)
			if err != nil {
				t.Fatal(err)
			}
			if (got.cooldownUntil != nil) != tc.cooldown || got.joinJobID != tc.join || tc.reads.reads != tc.statusReads {
				t.Fatalf("decision = %+v after %d status reads, want cooldown=%v join=%d reads=%d",
					got, tc.reads.reads, tc.cooldown, tc.join, tc.statusReads)
			}
		})
	}
}
