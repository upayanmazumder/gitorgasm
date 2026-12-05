package queue

import "github.com/riverqueue/river"

// SyncPeople requests a complete, resumable installation directory refresh.
type SyncPeople struct {
	InstallationID int64 `json:"installation_id"`
}

func (SyncPeople) Kind() string { return "sync_people" }

// InsertOpts coalesces live jobs within a minute; completed passes never absorb new changes.
func (SyncPeople) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8, UniqueOpts: liveUniqueOpts()}
}
