package contributions

import (
	"context"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions/contributionsdb"
)

// RepositoryCollectionKey identifies one dispatch of an exact tenant, run, and repository.
type RepositoryCollectionKey struct {
	InstallationID int64
	RunID          int64
	RepositoryID   int64
	JobID          int64
}

// LoadRepositoryCollection resumes only the dispatch currently assigned to this repository.
func LoadRepositoryCollection(ctx context.Context, tx pgx.Tx, key RepositoryCollectionKey) (name, fullName string, progress RunRepository, err error) {
	row, err := queries.LoadRepositoryCollection(ctx, tx, contributionsdb.LoadRepositoryCollectionParams{
		RunID: key.RunID, RepositoryID: key.RepositoryID, JobID: key.JobID, InstallationID: key.InstallationID,
		InputVersion: InputVersion, ResumeSecs: runResumeLimit.Seconds(), HistoryStart: models.HistoryStart})
	progress.Window = models.ContributionWindow{Until: row.WindowEnd, CommitsSince: row.CommitsSince,
		ActivitySince: row.ActivitySince, HistoryFloor: row.HistoryFloor}
	progress.Cursor = models.ContributionCursor{Phase: row.Phase, Next: row.NextUrl, ItemID: row.ItemID,
		NestedStep: row.NestedStep, NestedURL: row.NestedUrl, NestedState: row.NestedState}
	forkFacts{compare: row.ForkCompare, parent: row.ParentFullName, parentBranch: row.ParentDefaultBranch,
		branch: row.DefaultBranch, ownerKey: row.OwnerKey}.apply(&progress.Window)
	return row.Name, row.FullName, progress, err
}

// LockRepositoryCollection protects a checkpoint write from concurrent revocation or transfer.
func LockRepositoryCollection(ctx context.Context, tx pgx.Tx, key RepositoryCollectionKey) error {
	_, err := queries.LockRepositoryCollection(ctx, tx, contributionsdb.LockRepositoryCollectionParams{
		RunID: key.RunID, RepositoryID: key.RepositoryID, JobID: key.JobID, InstallationID: key.InstallationID,
		InputVersion: InputVersion, ResumeSecs: runResumeLimit.Seconds()})
	return err
}

// DeferRepositoryCollection yields its slot without losing the cursor. A failure is not retried by the same coordinator.
func DeferRepositoryCollection(ctx context.Context, tx pgx.Tx, key RepositoryCollectionKey, delay time.Duration, failureCode string) error {
	if err := queries.DeferRepositoryCollection(ctx, tx, contributionsdb.DeferRepositoryCollectionParams{
		RunID: key.RunID, RepositoryID: key.RepositoryID, JobID: key.JobID, InstallationID: key.InstallationID,
		DelaySecs: delay.Seconds(), FailureCode: failureCode}); err != nil {
		return err
	}
	if failureCode != "" {
		return RecordIngestionFailure(ctx, tx, key.InstallationID, failureCode)
	}
	return nil
}

// MarkRepositoryStatusFailure starts the repository's failure clock if it is not running and returns how
// long the repository has been failing without cursor progress. The caller holds LockRepositoryCollection.
func MarkRepositoryStatusFailure(ctx context.Context, tx pgx.Tx, key RepositoryCollectionKey) (time.Duration, error) {
	secs, err := queries.MarkRepositoryStatusFailure(ctx, tx, contributionsdb.MarkRepositoryStatusFailureParams{
		RunID: key.RunID, RepositoryID: key.RepositoryID, JobID: key.JobID, InstallationID: key.InstallationID})
	return time.Duration(secs * float64(time.Second)), err
}

// RepositoryFailureCooldown is the minimum time before another coordinator can resume a failed collection.
const RepositoryFailureCooldown = time.Minute

// RunProgressedSince reports whether any repository of the run moved its checkpoint after since.
func RunProgressedSince(ctx context.Context, q store.DBTX, runID int64, since time.Time) (bool, error) {
	return queries.RunProgressedSince(ctx, q, contributionsdb.RunProgressedSinceParams{RunID: runID, Since: since})
}
