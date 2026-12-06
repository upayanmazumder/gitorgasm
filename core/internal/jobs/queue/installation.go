package queue

import (
	"time"

	"github.com/riverqueue/river"
)

// SyncInstallation requests a full repository sync of one installation.
type SyncInstallation struct {
	InstallationID int64 `json:"installation_id"`
	// Refresh marks a request that store.SyncGap limits: Sync now and the reconcile job. The worker
	// skips it when a recent sync already covers it. Events that change what GitHub reports, such as
	// a webhook or a sign-in, leave it false and always run.
	Refresh bool `json:"refresh,omitempty"`
}

func (SyncInstallation) Kind() string { return "sync_installation" }

// InsertOpts coalesces live jobs within a minute; completed passes never absorb new requests.
func (SyncInstallation) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8, UniqueOpts: liveUniqueOpts()}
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
