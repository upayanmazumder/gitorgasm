package queue

import (
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// SyncPeople requests a complete, resumable installation directory refresh.
type SyncPeople struct {
	InstallationID int64 `json:"installation_id"`
}

func (SyncPeople) Kind() string { return "sync_people" }

// InsertOpts coalesces live jobs within a minute; completed passes never absorb new changes.
func (SyncPeople) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8, UniqueOpts: river.UniqueOpts{
		ByArgs: true, ByPeriod: time.Minute,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
			rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled},
	}}
}
