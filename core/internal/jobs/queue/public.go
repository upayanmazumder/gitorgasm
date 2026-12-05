package queue

import (
	"time"

	"github.com/riverqueue/river"
)

// Public is the queue for reports built from public GitHub data.
const Public = "public"

// PublicReportTimeout bounds one public report attempt.
const PublicReportTimeout = 15 * time.Minute

// CollectPublicReport builds the report for one organization login, lower-cased.
type CollectPublicReport struct {
	Login string `json:"login"`
}

func (CollectPublicReport) Kind() string { return "collect_public_report" }
func (CollectPublicReport) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: Public, MaxAttempts: 3, UniqueOpts: liveUniqueOpts()}
}
