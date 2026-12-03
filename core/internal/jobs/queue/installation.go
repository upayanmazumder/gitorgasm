package queue

import (
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// SyncInstallation requests a full repository sync of one installation.
type SyncInstallation struct {
	InstallationID int64 `json:"installation_id"`
}

func (SyncInstallation) Kind() string { return "sync_installation" }

// InsertOpts coalesces live jobs within a minute; completed passes never absorb new requests.
func (SyncInstallation) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8, UniqueOpts: river.UniqueOpts{
		ByArgs: true, ByPeriod: time.Minute,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
			rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled},
	}}
}

// IngestionTimeout bounds one full or incremental ingestion attempt.
const IngestionTimeout = 50 * time.Minute

type IngestContributions struct {
	InstallationID int64 `json:"installation_id"`
}

func (IngestContributions) Kind() string { return "ingest_contributions" }

// Sync coalesces queued work transactionally, without dropping requests behind a running job.
func (IngestContributions) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8}
}
