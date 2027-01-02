package contributions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions/contributionsdb"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// DirtySource captures one immutable claimed revision while newer deliveries remain pending.
type DirtySource struct {
	InstallationID int64
	RepositoryID   int64
	SourceScope    string
	Revision       int64
	IsDeleted      bool
	FullHistory    bool
	// HintLead is how far a newly claimed source's hint was ahead of the window end, from UncappedHintLead; otherwise 0.
	HintLead time.Duration
	// ClaimedAt is the window end of the claim that returned the source; a later wake counts hints from it.
	ClaimedAt time.Time
	Run       *ContributionRun
}

// MaxHintLead caps how far past the database clock a written hint may be, so a wrong timestamp cannot hold
// its source back. A stored hint UncappedHintLead or more ahead was written uncapped and is claimed at once.
// The dirty-source queries spell the same bounds as intervals.
const (
	MaxHintLead      = 5 * time.Minute
	UncappedHintLead = 2 * MaxHintLead
)

// MarkDirtySource accepts only an active installation's live repository.
// Force-push intent remains sticky until the final matching revision is acknowledged.
func MarkDirtySource(ctx context.Context, q store.DBTX, installationID, repositoryID int64, scope string, eventTime time.Time, isDeleted, fullHistory bool) error {
	affected, err := queries.MarkDirtySource(ctx, q, contributionsdb.MarkDirtySourceParams{
		InstallationID: installationID, RepositoryID: repositoryID, SourceScope: scope,
		EventTime: eventTime, IsDeleted: isDeleted, FullHistory: fullHistory})
	if err == nil && affected == 0 {
		return pgx.ErrNoRows
	}
	return err
}

// DirtyRepository looks up a live owned repository without exposing an API authorization bypass.
func DirtyRepository(ctx context.Context, q store.DBTX, installationID, repositoryID int64) (tenancy.Repository, error) {
	row, err := queries.GetDirtyRepository(ctx, q, contributionsdb.GetDirtyRepositoryParams{InstallationID: installationID, RepositoryID: repositoryID})
	return tenancy.Repository{
		GitHubID: row.GithubID, Name: row.Name, FullName: row.FullName, Description: row.Description, Private: row.Private,
		Fork: row.Fork, Archived: row.Archived, Visibility: row.Visibility, DefaultBranch: row.DefaultBranch,
		Language: row.Language, Stargazers: int(row.Stargazers), PushedAt: row.PushedAt, SyncedAt: row.SyncedAt,
	}, err
}

// ClaimDirtySource resumes staged work first, fixing the source window and revision at creation.
func ClaimDirtySource(ctx context.Context, tx pgx.Tx, installationID int64, now time.Time) (*DirtySource, error) {
	// sqlc cannot express: pg_advisory_xact_lock is a function call with no table to type.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:dirty_claim:' || $1::bigint::text, 0))`, installationID); err != nil {
		return nil, err
	}
	if err := queries.DeleteStaleDirtyRuns(ctx, tx, contributionsdb.DeleteStaleDirtyRunsParams{
		InstallationID: installationID, InputVersion: InputVersion, ResumeCutoff: now.Add(-runResumeLimit)}); err != nil {
		return nil, err
	}
	if err := queries.DeleteDirtySourcesOfDeletedRepositories(ctx, tx, installationID); err != nil {
		return nil, err
	}
	d := &DirtySource{InstallationID: installationID, ClaimedAt: now, Run: &ContributionRun{InstallationID: installationID, InputVersion: InputVersion}}
	open, err := queries.ClaimOpenDirtyRun(ctx, tx, installationID)
	if err == nil {
		d.Run.ID, d.RepositoryID, d.SourceScope, d.Revision = open.ID, deref(open.SourceRepositoryID), deref(open.SourceScope), deref(open.DirtyRevision)
		d.IsDeleted, d.FullHistory, d.Run.WindowEnd = open.SourceDeleted, open.FullHistory, open.WindowEnd
	} else if errors.Is(err, pgx.ErrNoRows) {
		next, err := queries.ClaimNextDirtySource(ctx, tx, contributionsdb.ClaimNextDirtySourceParams{InstallationID: installationID, WindowEnd: now})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		d.RepositoryID, d.SourceScope, d.Revision, d.IsDeleted, d.FullHistory = next.RepositoryID, next.SourceScope, next.Revision, next.IsDeleted, next.FullHistory
		if lead := next.EventTime.Sub(now); lead >= UncappedHintLead {
			d.HintLead = lead
		}
		d.Run.WindowEnd = now
		d.Run.ID, err = queries.InsertDirtyRun(ctx, tx, contributionsdb.InsertDirtyRunParams{
			InstallationID: installationID, WindowEnd: now, InputVersion: InputVersion, FullHistory: d.FullHistory,
			SourceRepositoryID: d.RepositoryID, SourceScope: d.SourceScope, DirtyRevision: d.Revision, SourceDeleted: d.IsDeleted})
		if err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	d.Run.SourceScope, d.Run.RepositoryID, d.Run.FullHistory = d.SourceScope, d.RepositoryID, d.FullHistory
	return d, nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// PublishDirtySource replaces the completely read source, then acknowledges only its claimed revision.
// The caller must insert scoring in this same transaction.
func PublishDirtySource(ctx context.Context, tx pgx.Tx, d *DirtySource) (int64, error) {
	if err := lockInputs(ctx, tx, d.InstallationID); err != nil {
		return 0, err
	}
	locked, err := queries.LockDirtyRunForPublish(ctx, tx, contributionsdb.LockDirtyRunForPublishParams{
		RunID: d.Run.ID, InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope,
		Revision: d.Revision, InputVersion: InputVersion})
	if err != nil {
		return 0, err
	}
	until := locked.WindowEnd
	deleted, err := queries.DeleteSourceEvents(ctx, tx, contributionsdb.DeleteSourceEventsParams{
		InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope,
		FullHistory: locked.FullHistory, Since: locked.CommitsSince, Until: until, RunID: d.Run.ID,
		RetiredScope: retiredAlias(d.SourceScope, locked.CompletedScopes)})
	if err != nil {
		return 0, err
	}
	written, err := insertStaged(ctx, tx, d.Run.ID, d.InstallationID)
	if err != nil {
		return 0, err
	}
	if err := refreshRollups(ctx, tx, d.InstallationID, []int64{d.RepositoryID}, locked.FullHistory, append(buckets(deleted), written...)); err != nil {
		return 0, err
	}
	generation, err := queries.AdvanceScoringGeneration(ctx, tx, contributionsdb.AdvanceScoringGenerationParams{
		InstallationID: d.InstallationID, DataAsOf: until})
	if err != nil {
		return 0, err
	}
	if err := finishRun(ctx, tx, d.Run.ID, d.InstallationID); err != nil {
		return 0, err
	}
	acknowledged, err := queries.AcknowledgeDirtySource(ctx, tx, contributionsdb.AcknowledgeDirtySourceParams{
		InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope, Revision: d.Revision})
	if err != nil || acknowledged > 0 {
		return generation, err
	}
	return generation, queries.AdvanceDirtySourceFirstRequest(ctx, tx, contributionsdb.AdvanceDirtySourceFirstRequestParams{
		RunID: d.Run.ID, InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope, Revision: d.Revision})
}

// RetireDirtySource publishes a deleted source empty in the caller's scoring transaction, or only drops its run if a newer revision landed.
func RetireDirtySource(ctx context.Context, tx pgx.Tx, d *DirtySource) (generation int64, published bool, err error) {
	if err := lockInputs(ctx, tx, d.InstallationID); err != nil {
		return 0, false, err
	}
	if _, err := queries.LockDirtySourceRevision(ctx, tx, contributionsdb.LockDirtySourceRevisionParams{
		InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope, Revision: d.Revision}); errors.Is(err, pgx.ErrNoRows) {
		return 0, false, DropDirtyRun(ctx, tx, d)
	} else if err != nil {
		return 0, false, err
	}
	if err := SkipRunRepository(ctx, tx, d.Run.ID, d.RepositoryID); err != nil {
		return 0, false, err
	}
	if err := StageContributionPage(ctx, tx, d.Run.ID, d.RepositoryID, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}}); err != nil {
		return 0, false, err
	}
	generation, err = PublishDirtySource(ctx, tx, d)
	return generation, err == nil, err
}

// retiredAlias is issue:<n> when the collector proved that this pull:<n> source is the same object, or empty.
func retiredAlias(scope string, completed []string) string {
	kind, ref, ok := strings.Cut(scope, ":")
	if !ok || kind != "pull" || !slices.Contains(completed, "issue:"+ref) {
		return ""
	}
	return "issue:" + ref
}

// FailDirtySource deletes the claimed unpublished run and backs off or quarantines only the claimed revision.
// A newer revision that arrived meanwhile keeps its own clean failure state and stays eligible.
// It returns the retry time it wrote, nil for a quarantine or when the run was already gone.
func FailDirtySource(ctx context.Context, tx pgx.Tx, d *DirtySource, code string, quarantine bool) (*time.Time, error) {
	return failDirtySource(ctx, tx, d, code, quarantine, false, false)
}

// HoldDirtySource backs a source off for exactly one hour, returning the retry time it wrote.
func HoldDirtySource(ctx context.Context, tx pgx.Tx, d *DirtySource, code string) (*time.Time, error) {
	return failDirtySource(ctx, tx, d, code, false, false, true)
}

// DirtySourceHeldAnHour reports that the claimed revision's last failure was code, recorded at least an hour ago.
func DirtySourceHeldAnHour(ctx context.Context, q store.DBTX, d *DirtySource, code string) (bool, error) {
	return queries.DirtySourceHeldAnHour(ctx, q, contributionsdb.DirtySourceHeldAnHourParams{
		InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope, Revision: d.Revision, Code: code})
}

// BackOffDirtySource starts a source's backoff after failed attempts that kept its run for resumption, returning the retry time it wrote.
func BackOffDirtySource(ctx context.Context, tx pgx.Tx, d *DirtySource, code string) (*time.Time, error) {
	return failDirtySource(ctx, tx, d, code, false, true, false)
}

// DropDirtyRun deletes the claimed unpublished run of a superseded revision; the newer revision starts clean.
func DropDirtyRun(ctx context.Context, tx pgx.Tx, d *DirtySource) error {
	_, err := dropDirtyRun(ctx, tx, d)
	return err
}

func dropDirtyRun(ctx context.Context, tx pgx.Tx, d *DirtySource) (bool, error) {
	n, err := queries.DeleteUnpublishedDirtyRun(ctx, tx, contributionsdb.DeleteUnpublishedDirtyRunParams{
		RunID: d.Run.ID, InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope, Revision: d.Revision})
	return n > 0, err
}

// failDirtySource penalizes the row only if its exact run was open; a row recreated after a transfer can reuse the revision.
func failDirtySource(ctx context.Context, tx pgx.Tx, d *DirtySource, code string, quarantine, restart, hold bool) (*time.Time, error) {
	dropped, err := dropDirtyRun(ctx, tx, d)
	if err != nil || !dropped {
		return nil, err
	}
	retryAt, err := queries.FailDirtySource(ctx, tx, contributionsdb.FailDirtySourceParams{
		InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope, Revision: d.Revision,
		Code: code, Quarantine: quarantine, Restart: restart, Hold: hold})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return retryAt, err
}

// NoteDirtySourceAttempt counts a failed attempt that keeps its run; 0 means a newer revision landed or the run is gone.
func NoteDirtySourceAttempt(ctx context.Context, tx pgx.Tx, d *DirtySource, code string) (int32, error) {
	attempts, err := queries.NoteDirtySourceAttempt(ctx, tx, contributionsdb.NoteDirtySourceAttemptParams{
		InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope, Revision: d.Revision,
		RunID: d.Run.ID, Code: code})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return attempts, err
}

// NextDirtyRetry is the earliest wake for a backed-off source of a live repository, or for a hint that is
// not before claimedAt, the window end of the last claim, and so waits for a later window; it can be in the past.
func NextDirtyRetry(ctx context.Context, q store.DBTX, installationID int64, claimedAt time.Time) (*time.Time, error) {
	wake, err := queries.NextDirtyRetry(ctx, q, contributionsdb.NextDirtyRetryParams{InstallationID: installationID, WindowEnd: claimedAt})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &wake, nil
}

// ReclassifyDirtySource moves a claimed issue revision that is a pull request to the pull source, keeping newer revisions.
func ReclassifyDirtySource(ctx context.Context, tx pgx.Tx, d *DirtySource, target string) error {
	kind, ref, ok := strings.Cut(d.SourceScope, ":")
	if !ok || kind != "issue" || target != "pull:"+ref {
		return fmt.Errorf("contributions: cannot reclassify %q as %q", d.SourceScope, target)
	}
	old, err := queries.LockDirtySourceRevision(ctx, tx, contributionsdb.LockDirtySourceRevisionParams{
		InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope, Revision: d.Revision})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// A newer delivery advanced the source; only the claimed run is closed here.
	case err != nil:
		return err
	default:
		if err := queries.EnsureDirtySourceCovers(ctx, tx, contributionsdb.EnsureDirtySourceCoversParams{
			InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: target,
			RequestedAt: old.RequestedAt, FirstRequestedAt: old.FirstRequestedAt, EventTime: old.EventTime}); err != nil {
			return err
		}
		covered, err := queries.DirtySourceCovers(ctx, tx, contributionsdb.DirtySourceCoversParams{
			InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: target, EventTime: old.EventTime})
		if err != nil {
			return err
		}
		if !covered {
			return fmt.Errorf("contributions: %s is not pending for repository %d", target, d.RepositoryID)
		}
		if _, err := queries.AcknowledgeDirtySource(ctx, tx, contributionsdb.AcknowledgeDirtySourceParams{
			InstallationID: d.InstallationID, RepositoryID: d.RepositoryID, SourceScope: d.SourceScope, Revision: d.Revision}); err != nil {
			return err
		}
	}
	return DropDirtyRun(ctx, tx, d)
}
