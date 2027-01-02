package contributions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions/contributionsdb"
)

const (
	InputVersion     = 3
	runResumeLimit   = 7 * 24 * time.Hour
	runRetention     = 30 * 24 * time.Hour
	commitLookback   = 30 * 24 * time.Hour
	activityLookback = time.Hour
)

// forkFacts are a repository's fork compare inputs, read by the same queries as its history floor.
type forkFacts struct {
	compare, own                           bool
	parent, parentBranch, branch, ownerKey string
}

func (f forkFacts) apply(w *models.ContributionWindow) {
	parentOwner, _, _ := strings.Cut(f.parent, "/")
	switch {
	case f.compare && parentOwner != "":
		w.ForkCompare = &models.ForkCompare{Base: parentOwner + ":" + f.parentBranch, Head: f.ownerKey + ":" + f.branch}
	case f.own && parentOwner != "" && f.branch != "":
		// A parent the installation cannot read cannot be compared, so only the fork's own merged pull requests count.
		w.ForkOwnCommits = &models.ForkOwnCommits{ParentOwner: parentOwner, Branch: f.branch}
	}
}

// ContributionRun is a durable full-installation or independently scoped ingestion pass.
type ContributionRun struct {
	ID             int64
	InstallationID int64
	WindowEnd      time.Time
	InputVersion   int
	FullHistory    bool
	SourceScope    string
	RepositoryID   int64
}

// OpenContributionRun discards incompatible unpublished staging, never published history.
func OpenContributionRun(ctx context.Context, q store.DBTX, installationID int64, now time.Time) (*ContributionRun, error) {
	if err := queries.DeleteStaleRuns(ctx, q, contributionsdb.DeleteStaleRunsParams{
		InstallationID: installationID, InputVersion: InputVersion,
		ResumeCutoff: now.Add(-runResumeLimit), RetentionCutoff: now.Add(-runRetention)}); err != nil {
		return nil, err
	}
	row, err := queries.GetOpenFullRun(ctx, q, installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &ContributionRun{ID: row.ID, InstallationID: row.InstallationID, WindowEnd: row.WindowEnd,
		InputVersion: int(row.InputVersion), FullHistory: row.FullHistory}, err
}

// BeginContributionRun forces historical collection until complete current-version coverage exists.
func BeginContributionRun(ctx context.Context, q store.DBTX, installationID int64, windowEnd time.Time) (*ContributionRun, error) {
	run := ContributionRun{InstallationID: installationID, WindowEnd: windowEnd, InputVersion: InputVersion}
	row, err := queries.BeginRun(ctx, q, contributionsdb.BeginRunParams{
		InstallationID: installationID, WindowEnd: windowEnd, InputVersion: InputVersion})
	run.ID, run.FullHistory = row.ID, row.FullHistory
	return &run, err
}

// Collection is the latest finished full pass of one installation.
type Collection struct {
	WindowEnd    time.Time
	InputVersion int
}

// LastFullCollection returns the latest finished full pass, or nil when none finished. A pass counts
// whatever its coverage, because starting another one within store.SyncGap would collect the same
// repositories again.
func LastFullCollection(ctx context.Context, q store.DBTX, installationID int64) (*Collection, error) {
	row, err := queries.LastFullCollection(ctx, q, installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &Collection{WindowEnd: row.WindowEnd, InputVersion: int(row.InputVersion)}, nil
}

// NeedsRebuild reports whether the installation has no finished full pass of the current input version,
// so a pass must run whatever the sync gap says.
func NeedsRebuild(last *Collection) bool {
	return last == nil || last.InputVersion != InputVersion
}

// CollectionWait is how long until a full pass may start again after last. It is zero when no pass
// finished, when the last one used an older input version, which must be rebuilt, or when the gap is over.
func CollectionWait(last *Collection, now time.Time) time.Duration {
	if last == nil || last.InputVersion != InputVersion {
		return 0
	}
	return max(0, last.WindowEnd.Add(store.SyncGap).Sub(now))
}

// IngestionInputVersion reports the last complete installation input version.
func IngestionInputVersion(ctx context.Context, q store.DBTX, installationID int64) (int, error) {
	version, err := queries.GetIngestionInputVersion(ctx, q, installationID)
	return int(version), err
}

// RunRepository is the progress of one repository inside a run.
type RunRepository struct {
	Window models.ContributionWindow
	Cursor models.ContributionCursor
}

func (r RunRepository) Finished() bool {
	return r.Cursor.Phase == models.PhaseDone || r.Cursor.Phase == "skipped"
}

// ClaimRunRepository resumes every nested cursor and uses only this installation's watermark.
func ClaimRunRepository(ctx context.Context, q store.DBTX, run *ContributionRun, repositoryID int64) (RunRepository, error) {
	r := RunRepository{Window: models.ContributionWindow{Until: run.WindowEnd}}
	row, err := queries.ClaimRunRepository(ctx, q, contributionsdb.ClaimRunRepositoryParams{
		RunID: run.ID, RepositoryID: repositoryID, HistoryStart: models.HistoryStart,
		CommitLookbackSecs: commitLookback.Seconds(), ActivityLookbackSecs: activityLookback.Seconds(),
		WindowCap: run.WindowEnd.Add(-time.Second), InstallationID: run.InstallationID})
	r.Window.CommitsSince, r.Window.ActivitySince, r.Window.HistoryFloor = row.CommitsSince, row.ActivitySince, row.HistoryFloor
	r.Cursor = models.ContributionCursor{Phase: row.Phase, Next: row.NextUrl, ItemID: row.ItemID,
		NestedStep: row.NestedStep, NestedURL: row.NestedUrl, NestedState: row.NestedState}
	forkFacts{compare: row.ForkCompare, own: row.ForkOwnCommits, parent: row.ParentFullName, parentBranch: row.ParentDefaultBranch,
		branch: row.DefaultBranch, ownerKey: row.OwnerKey}.apply(&r.Window)
	return r, err
}

// StageContributionPage commits events, immutable facts and normalized nested progress together.
// Database triggers maintain the public checkpoint for both current and older workers.
func StageContributionPage(ctx context.Context, tx pgx.Tx, runID, repositoryID int64, page models.ContributionPage) error {
	installationID, err := queries.LockRunRepository(ctx, tx, contributionsdb.LockRunRepositoryParams{RunID: runID, RepositoryID: repositoryID})
	if err != nil {
		return err
	}
	if page.ResetCommits {
		if err := queries.DeleteStagedCommits(ctx, tx, contributionsdb.DeleteStagedCommitsParams{RunID: runID, RepositoryID: repositoryID}); err != nil {
			return err
		}
	}
	for _, scope := range page.KeptScopes {
		if !keptScope(scope) {
			return fmt.Errorf("contributions: cannot keep scope %q", scope)
		}
		// The source's own retries record why it could not be read, and publish it once it can.
		if err := queries.EnsureDirtySourcePending(ctx, tx, contributionsdb.EnsureDirtySourcePendingParams{
			InstallationID: installationID, RepositoryID: repositoryID, SourceScope: scope}); err != nil {
			return err
		}
	}
	if len(page.Events) > 0 {
		n := len(page.Events)
		ids, users, logins, kinds := make([]string, n), make([]int64, n), make([]string, n), make([]string, n)
		at, bots := make([]time.Time, n), make([]bool, n)
		metadata, scopes := make([]string, n), make([]string, n)
		for i := range page.Events {
			e := &page.Events[i]
			ids[i], users[i], logins[i], kinds[i], at[i], bots[i], scopes[i] = e.EventID, e.UserID, e.Login, e.Kind, e.OccurredAt, e.IsBot, e.SourceScope
			m := e.Metadata
			m.IsBot = e.IsBot
			encoded, err := json.Marshal(m)
			if err != nil {
				return err
			}
			metadata[i] = string(encoded)
		}
		// sqlc cannot express: unnest with eight array arguments in FROM.
		if _, err := tx.Exec(ctx, `INSERT INTO staged_contributions
			(run_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
			SELECT $1, $2, t.id, t.uid, t.login, t.kind, t.at, t.bot, t.metadata::jsonb, NULLIF(t.scope, '')
			  FROM unnest($3::text[], $4::bigint[], $5::text[], $6::text[], $7::timestamptz[], $8::bool[], $9::text[], $10::text[])
			       AS t(id, uid, login, kind, at, bot, metadata, scope)
			ON CONFLICT (run_id, repository_id, event_id) DO UPDATE SET user_id = EXCLUDED.user_id,
			user_login = EXCLUDED.user_login, kind = EXCLUDED.kind, occurred_at = EXCLUDED.occurred_at,
			is_bot = EXCLUDED.is_bot, metadata = EXCLUDED.metadata, source_scope = EXCLUDED.source_scope`,
			runID, repositoryID, ids, users, logins, kinds, at, bots, metadata, scopes); err != nil {
			return err
		}
	}
	if len(page.CommitDetails) > 0 {
		n := len(page.CommitDetails)
		sha, additions, deletions := make([]string, n), make([]int64, n), make([]int64, n)
		for i, d := range page.CommitDetails {
			sha[i], additions[i], deletions[i] = d.SHA, d.Additions, d.Deletions
		}
		// sqlc cannot express: unnest with three array arguments in FROM.
		if _, err := tx.Exec(ctx, `INSERT INTO contribution_commit_details (installation_id, repository_id, sha, additions, deletions)
			SELECT $1, $2, t.sha, t.additions, t.deletions FROM unnest($3::text[], $4::bigint[], $5::bigint[]) AS t(sha, additions, deletions)
			ON CONFLICT (installation_id, repository_id, sha) DO NOTHING`, installationID, repositoryID, sha, additions, deletions); err != nil {
			return err
		}
	}
	for _, scope := range page.UnlistedIssues {
		if !issueScope(scope) {
			return fmt.Errorf("contributions: cannot list scope %q as an unlisted issue", scope)
		}
	}
	if len(page.RevalidateScopes) > 0 {
		if err := queries.ReopenUnlistedQuarantinedSources(ctx, tx, contributionsdb.ReopenUnlistedQuarantinedSourcesParams{
			RunID: runID, RepositoryID: repositoryID, Scopes: page.RevalidateScopes}); err != nil {
			return err
		}
		if err := queries.MarkRevalidatedSources(ctx, tx, contributionsdb.MarkRevalidatedSourcesParams{
			RunID: runID, RepositoryID: repositoryID, Scopes: page.RevalidateScopes}); err != nil {
			return err
		}
	}
	state := page.Next.NestedState
	if len(state) == 0 {
		state = json.RawMessage(`{}`)
	}
	return queries.SaveRunRepositoryProgress(ctx, tx, contributionsdb.SaveRunRepositoryProgressParams{
		RunID: runID, RepositoryID: repositoryID, Phase: page.Next.Phase, NextUrl: page.Next.Next,
		ItemID: page.Next.ItemID, NestedStep: page.Next.NestedStep, NestedUrl: page.Next.NestedURL, NestedState: state,
		CompletedScopes: page.CompletedScopes, CompletedKinds: page.CompletedKinds, KeptScopes: page.KeptScopes,
		UnlistedIssues: page.UnlistedIssues})
}

// keptScope accepts an issue source and a repository's commits, the kinds a pass keeps.
func keptScope(scope string) bool {
	return scope == "commits" || issueScope(scope)
}

// issueScope accepts only an issue source.
func issueScope(scope string) bool {
	ref, ok := strings.CutPrefix(scope, "issue:")
	n, err := strconv.ParseInt(ref, 10, 64)
	return ok && err == nil && n > 0 && strconv.FormatInt(n, 10) == ref
}

// issueInventoryEvery spreads complete issue inventories over a week of daily full passes.
const issueInventoryEvery = 7

// IssueInventoryDue reports whether a full pass lists every issue of the repository: on one day in
// issueInventoryEvery, and never when the pass already reads every issue's whole history.
func IssueInventoryDue(w models.ContributionWindow, repositoryID int64) bool {
	floor := models.HistoryStart
	if w.HistoryFloor.After(floor) {
		floor = w.HistoryFloor
	}
	day := w.Until.Unix() / int64(24*time.Hour/time.Second)
	return w.ActivitySince.After(floor) && (day+repositoryID)%issueInventoryEvery == 0
}

// MaxInventoryIssues bounds the stored issues one inventory checks, so its checkpoint stays small.
const MaxInventoryIssues = 5000

// StoredIssueNumbers lists the issues whose events are published for one repository, as InventoryBatch selects them.
func StoredIssueNumbers(ctx context.Context, q store.DBTX, installationID, repositoryID int64, w models.ContributionWindow) ([]int64, error) {
	numbers, err := queries.ListStoredIssueNumbers(ctx, q, contributionsdb.ListStoredIssueNumbersParams{InstallationID: installationID, RepositoryID: repositoryID})
	return InventoryBatch(numbers, w), err
}

// InventoryBatch keeps at most MaxInventoryIssues of the sorted stored numbers. A larger repository is checked
// in turn: each week's inventory starts where the previous week's stopped, wrapping around.
func InventoryBatch(numbers []int64, w models.ContributionWindow) []int64 {
	if len(numbers) <= MaxInventoryIssues {
		return numbers
	}
	week := w.Until.Unix() / int64(issueInventoryEvery*24*time.Hour/time.Second)
	start := int(week * MaxInventoryIssues % int64(len(numbers)))
	batch := slices.Clone(numbers[start:min(len(numbers), start+MaxInventoryIssues)])
	return append(batch, numbers[:MaxInventoryIssues-len(batch)]...)
}

// CommitDetails returns the stored immutable statistics of shas, not PR associations; a SHA without a record is absent.
func CommitDetails(ctx context.Context, q store.DBTX, installationID, repositoryID int64, shas []string) (map[string]models.ContributionCommitDetail, error) {
	rows, err := queries.GetCommitDetails(ctx, q, contributionsdb.GetCommitDetailsParams{InstallationID: installationID, RepositoryID: repositoryID, Shas: shas})
	if err != nil {
		return nil, err
	}
	details := make(map[string]models.ContributionCommitDetail, len(rows))
	for _, row := range rows {
		details[row.Sha] = models.ContributionCommitDetail{SHA: row.Sha, Additions: row.Additions, Deletions: row.Deletions}
	}
	return details, nil
}

// SkipRunRepository drops unpublished staging only; existing events and watermarks survive.
func SkipRunRepository(ctx context.Context, tx pgx.Tx, runID, repositoryID int64) error {
	if err := queries.ResetRunRepository(ctx, tx, contributionsdb.ResetRunRepositoryParams{RunID: runID, RepositoryID: repositoryID}); err != nil {
		return err
	}
	return queries.DeleteStagedRepository(ctx, tx, contributionsdb.DeleteStagedRepositoryParams{RunID: runID, RepositoryID: repositoryID})
}

// ResumeCutoff is the earliest start of an unfinished run the worker still resumes.
func ResumeCutoff(now time.Time) time.Time {
	return now.Add(-runResumeLimit)
}

// PendingRunKind keeps scoped passes behind a paused full pass. A scoped attempt older than any full run
// is not pending: the full pass discards it. Callers hold the exclusive installation ingestion session lock.
func PendingRunKind(ctx context.Context, q store.DBTX, installationID int64, now time.Time) (string, error) {
	kind, err := queries.GetPendingRunKind(ctx, q, contributionsdb.GetPendingRunKindParams{
		InstallationID: installationID, InputVersion: InputVersion, ResumeCutoff: ResumeCutoff(now)})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return kind, err
}

// AbandonScopedRuns deletes unpublished scoped attempts and their staging; their dirty revisions stay pending.
// The caller holds the exclusive installation ingestion lock, so no scoped writer is running.
func AbandonScopedRuns(ctx context.Context, q store.DBTX, installationID int64) error {
	return queries.AbandonScopedRuns(ctx, q, installationID)
}

// HasStagedRepositoryEvents reports whether the run staged any event of the repository.
func HasStagedRepositoryEvents(ctx context.Context, q store.DBTX, runID, repositoryID int64) (bool, error) {
	return queries.HasStagedRepositoryEvents(ctx, q, contributionsdb.HasStagedRepositoryEventsParams{RunID: runID, RepositoryID: repositoryID})
}
