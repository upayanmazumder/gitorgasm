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

const provisionalScoreInterval = 5 * time.Minute

// ProvisionalScoreBucketEnd is the end of the UTC interval that contains now.
func ProvisionalScoreBucketEnd(now time.Time) time.Time {
	return now.UTC().Truncate(provisionalScoreInterval).Add(provisionalScoreInterval)
}

type ScoreProvisional struct {
	InstallationID int64     `json:"installation_id"`
	Bucket         time.Time `json:"bucket"`
}

func (ScoreProvisional) Kind() string { return "score_provisional" }

func (j ScoreProvisional) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue: Scoring, MaxAttempts: 8, ScheduledAt: j.Bucket,
		UniqueOpts: river.UniqueOpts{ByArgs: true},
	}
}
