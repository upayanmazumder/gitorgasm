package queue

import "github.com/riverqueue/river"

// IngestIncremental drains durable dirty contribution sources for one installation.
type IngestIncremental struct {
	InstallationID int64 `json:"installation_id"`
}

func (IngestIncremental) Kind() string { return "ingest_incremental" }

// Dirty revisions coalesce work; job deduplication could lose a request racing worker exit.
func (IngestIncremental) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8}
}
