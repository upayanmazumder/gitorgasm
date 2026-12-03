package queue

import (
	"time"

	"github.com/riverqueue/river"
)

// ScoringTimeout bounds one score job attempt.
const ScoringTimeout = 10 * time.Minute

type ScoreOrganization struct {
	InstallationID int64 `json:"installation_id"`
	Generation     int64 `json:"generation"`
}

func (ScoreOrganization) Kind() string { return "score_organization" }
func (ScoreOrganization) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: Scoring, MaxAttempts: 8, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}
