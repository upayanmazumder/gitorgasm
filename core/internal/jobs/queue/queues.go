package queue

import (
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

const GitHub = "github"

const Scoring = "scoring"

// Public is the queue for reports built from public GitHub data.
const Public = "public"

const RepositoryIngestion = "repository_ingestion"

// Administration is deliberately separate from read-only ingestion work.
const Administration = "administration"

// liveUniqueOpts coalesces live jobs with equal args within a minute; finished jobs never absorb new requests.
func liveUniqueOpts() river.UniqueOpts {
	return river.UniqueOpts{
		ByArgs: true, ByPeriod: time.Minute,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
			rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled},
	}
}
