package contributions

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

const (
	InputVersion     = 2
	runResumeLimit   = 7 * 24 * time.Hour
	runRetention     = 30 * 24 * time.Hour
	commitLookback   = 30 * 24 * time.Hour
	activityLookback = time.Hour
)

var historyStart = time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)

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
	if _, err := q.Exec(ctx, `DELETE FROM contribution_runs WHERE installation_id = $1
		AND ((completed_at IS NULL AND (input_version <> $4 OR started_at < $2)) OR started_at < $3)`,
		installationID, now.Add(-runResumeLimit), now.Add(-runRetention), InputVersion); err != nil {
		return nil, err
	}
	var run ContributionRun
	err := q.QueryRow(ctx, `SELECT id, installation_id, window_end, input_version, full_history FROM contribution_runs
		WHERE installation_id = $1 AND completed_at IS NULL AND source_scope IS NULL ORDER BY id DESC LIMIT 1`, installationID).
		Scan(&run.ID, &run.InstallationID, &run.WindowEnd, &run.InputVersion, &run.FullHistory)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &run, err
}

// BeginContributionRun forces historical collection until complete version-2 coverage exists.
func BeginContributionRun(ctx context.Context, q store.DBTX, installationID int64, windowEnd time.Time) (*ContributionRun, error) {
	run := ContributionRun{InstallationID: installationID, WindowEnd: windowEnd, InputVersion: InputVersion}
	err := q.QueryRow(ctx, `INSERT INTO contribution_runs (installation_id, window_end, input_version, full_history)
		SELECT $1, $2, $3::smallint, COALESCE((SELECT input_version FROM scoring_state WHERE installation_id = $1), 0) < $3::smallint
		RETURNING id, full_history`, installationID, windowEnd, InputVersion).Scan(&run.ID, &run.FullHistory)
	return &run, err
}

// IngestionInputVersion reports the last complete installation input version.
func IngestionInputVersion(ctx context.Context, q store.DBTX, installationID int64) (int, error) {
	var version int
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT input_version FROM scoring_state WHERE installation_id = $1), 0)`, installationID).Scan(&version)
	return version, err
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
	err := q.QueryRow(ctx, `
		WITH claimed AS (
		  INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase)
		  SELECT cr.id, r.github_id,
		         CASE WHEN cr.full_history THEN $3 ELSE LEAST(COALESCE(s.ingested_until - make_interval(secs => $4), $3), $6) END,
		         CASE WHEN cr.full_history OR cr.source_scope IS NOT NULL THEN $3 ELSE LEAST(COALESCE(s.ingested_until - make_interval(secs => $5), $3), $6) END,
		         'commits'
		    FROM contribution_runs cr JOIN repositories r ON r.installation_id = cr.installation_id AND r.github_id = $2
		    LEFT JOIN repository_ingest_state s ON s.repository_id = r.github_id
		   WHERE cr.id = $1 AND cr.installation_id = $7 AND cr.completed_at IS NULL
		     AND (cr.source_repository_id IS NULL OR cr.source_repository_id = r.github_id)
		  ON CONFLICT (run_id, repository_id) DO NOTHING
		  RETURNING commits_since, activity_since, phase, next_url, item_id, nested_step, nested_url, nested_state
		)
		SELECT * FROM claimed
		UNION ALL
		SELECT rr.commits_since, rr.activity_since, rr.phase, rr.next_url, rr.item_id, rr.nested_step, rr.nested_url, rr.nested_state
		  FROM contribution_run_repositories rr JOIN contribution_runs cr ON cr.id = rr.run_id
		 WHERE rr.run_id = $1 AND rr.repository_id = $2 AND cr.installation_id = $7
		LIMIT 1`, run.ID, repositoryID, historyStart, commitLookback.Seconds(), activityLookback.Seconds(), run.WindowEnd.Add(-time.Second), run.InstallationID).
		Scan(&r.Window.CommitsSince, &r.Window.ActivitySince, &r.Cursor.Phase, &r.Cursor.Next,
			&r.Cursor.ItemID, &r.Cursor.NestedStep, &r.Cursor.NestedURL, &r.Cursor.NestedState)
	return r, err
}

// StageContributionPage commits events, immutable facts and normalized nested progress together.
// Database triggers maintain the public checkpoint for both current and older workers.
func StageContributionPage(ctx context.Context, tx pgx.Tx, runID, repositoryID int64, page models.ContributionPage) error {
	var installationID int64
	if err := tx.QueryRow(ctx, `SELECT cr.installation_id FROM contribution_runs cr
		JOIN contribution_run_repositories rr ON rr.run_id = cr.id
		JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
		WHERE cr.id = $1 AND rr.repository_id = $2 AND cr.completed_at IS NULL FOR UPDATE OF rr`, runID, repositoryID).Scan(&installationID); err != nil {
		return err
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
		if _, err := tx.Exec(ctx, `INSERT INTO contribution_commit_details (installation_id, repository_id, sha, additions, deletions)
			SELECT $1, $2, t.sha, t.additions, t.deletions FROM unnest($3::text[], $4::bigint[], $5::bigint[]) AS t(sha, additions, deletions)
			ON CONFLICT (installation_id, repository_id, sha) DO NOTHING`, installationID, repositoryID, sha, additions, deletions); err != nil {
			return err
		}
	}
	state := page.Next.NestedState
	if len(state) == 0 {
		state = json.RawMessage(`{}`)
	}
	_, err := tx.Exec(ctx, `UPDATE contribution_run_repositories SET phase = $3, next_url = $4,
		item_id = $5, nested_step = $6, nested_url = $7, nested_state = $8,
		completed_scopes = ARRAY(SELECT DISTINCT scope FROM unnest(completed_scopes || $9::text[]) scope ORDER BY scope),
		completed_kinds = ARRAY(SELECT DISTINCT kind FROM unnest(completed_kinds || $10::text[]) kind ORDER BY kind)
		WHERE run_id = $1 AND repository_id = $2`, runID, repositoryID, page.Next.Phase, page.Next.Next,
		page.Next.ItemID, page.Next.NestedStep, page.Next.NestedURL, state, page.CompletedScopes, page.CompletedKinds)
	return err
}

// CommitDetail returns only successfully fetched immutable statistics, not PR associations.
func CommitDetail(ctx context.Context, q store.DBTX, installationID, repositoryID int64, sha string) (models.ContributionCommitDetail, bool, error) {
	var detail models.ContributionCommitDetail
	err := q.QueryRow(ctx, `SELECT sha, additions, deletions FROM contribution_commit_details
		WHERE installation_id = $1 AND repository_id = $2 AND sha = $3`, installationID, repositoryID, sha).
		Scan(&detail.SHA, &detail.Additions, &detail.Deletions)
	if errors.Is(err, pgx.ErrNoRows) {
		return detail, false, nil
	}
	return detail, err == nil, err
}

// SkipRunRepository drops unpublished staging only; existing events and watermarks survive.
func SkipRunRepository(ctx context.Context, tx pgx.Tx, runID, repositoryID int64) error {
	if _, err := tx.Exec(ctx, `UPDATE contribution_run_repositories SET phase = 'skipped', next_url = '',
		item_id = '', nested_step = '', nested_url = '', nested_state = '{}', completed_scopes = '{}', completed_kinds = '{}'
		WHERE run_id = $1 AND repository_id = $2`, runID, repositoryID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM staged_contributions WHERE run_id = $1 AND repository_id = $2`, runID, repositoryID)
	return err
}

// PendingRunKind prevents a newer scoped pass from overtaking a paused full pass, or vice versa.
// Callers inspect this while holding the shared installation ingestion session lock.
func PendingRunKind(ctx context.Context, q store.DBTX, installationID int64) (string, error) {
	var kind string
	err := q.QueryRow(ctx, `SELECT CASE WHEN source_scope IS NULL THEN 'full' ELSE 'scoped' END
		FROM contribution_runs WHERE installation_id = $1 AND input_version = $2 AND completed_at IS NULL
		ORDER BY id LIMIT 1`, installationID, InputVersion).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return kind, err
}
