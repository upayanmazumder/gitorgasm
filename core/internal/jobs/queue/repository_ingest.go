package queue

import "github.com/riverqueue/river"

const RepositoryIngestion = "repository_ingestion"

// IngestRepository collects one resumable slice of a repository in a full installation pass.
type IngestRepository struct {
	InstallationID int64 `json:"installation_id"`
	RunID          int64 `json:"run_id"`
	RepositoryID   int64 `json:"repository_id"`
}

func (IngestRepository) Kind() string { return "ingest_repository" }

func (IngestRepository) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: RepositoryIngestion, MaxAttempts: 8}
}
