package people

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people/peopledb"
)

var queries = peopledb.New()

// InstallationIdentity returns the active installation identity without a GitHub request.
func InstallationIdentity(ctx context.Context, q store.DBTX, installationID int64) (Installation, error) {
	row, err := queries.GetInstallationIdentity(ctx, q, installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Installation{}, store.ErrNotFound
	}
	if err != nil {
		return Installation{}, fmt.Errorf("read people installation identity: %w", err)
	}
	return Installation{ID: row.GithubID, Login: row.Login, AccountType: row.Type}, nil
}

const peopleRunResumeLimit = 24 * time.Hour

// StartRun resumes staged pages of a run newer than afterRun; callers serialize attempts with the
// installation session lock. Older runs are discarded, since they may predate the request.
func StartRun(ctx context.Context, q store.DBTX, installationID int64, at time.Time, afterRun int64) (Run, error) {
	row, err := queries.StartRun(ctx, q, peopledb.StartRunParams{
		InstallationID: installationID, At: at, ResumeCutoff: at.Add(-peopleRunResumeLimit), AfterRun: afterRun,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, store.ErrNotFound
	}
	if err != nil {
		return Run{}, fmt.Errorf("start people run: %w", err)
	}
	run := Run{ID: row.ID, InstallationID: row.InstallationID, StartedAt: row.StartedAt}
	if err := json.Unmarshal(row.Cursor, &run.Cursor); err != nil {
		return Run{}, fmt.Errorf("decode people cursor: %w", err)
	}
	if run.Cursor.Resource == "" {
		run.Cursor = Cursor{Resource: ResourceTeams, PageNumber: 1}
	}
	return run, nil
}

// StagePage commits only normalized rows and their next cursor; replay never rewinds progress.
func StagePage(ctx context.Context, tx pgx.Tx, runID int64, resource string, parentID int64, pageNumber int, rows any, next Cursor) error {
	if pageNumber < 1 || !validCursor(next) {
		return errors.New("invalid people page cursor")
	}
	payload, err := normalizedPage(resource, rows)
	if err != nil {
		return err
	}
	encoded, err := queries.LockRunCursor(ctx, tx, runID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return store.ErrNotFound
		}
		return fmt.Errorf("lock people run: %w", err)
	}
	page := peopledb.StagedPageExistsParams{RunID: runID, Resource: resource, ParentID: parentID, PageNumber: int32(pageNumber)} //nolint:gosec // validated positive cursor page
	replay, err := queries.StagedPageExists(ctx, tx, page)
	if err != nil {
		return fmt.Errorf("check staged people page: %w", err)
	}
	if replay {
		return nil
	}
	var current Cursor
	if err := json.Unmarshal(encoded, &current); err != nil {
		return fmt.Errorf("decode people cursor: %w", err)
	}
	if current.Resource == "" {
		current = Cursor{Resource: ResourceTeams, PageNumber: 1}
	}
	if current.Resource != resource || current.TeamID != parentID || current.PageNumber != pageNumber {
		return ErrCursorChanged
	}
	if err := queries.InsertStagedPage(ctx, tx, peopledb.InsertStagedPageParams{
		RunID: runID, Resource: resource, ParentID: parentID, PageNumber: page.PageNumber, Payload: payload,
	}); err != nil {
		return fmt.Errorf("stage people page: %w", err)
	}
	encoded, err = json.Marshal(next)
	if err != nil {
		return fmt.Errorf("encode people cursor: %w", err)
	}
	if err := queries.AdvanceRunCursor(ctx, tx, peopledb.AdvanceRunCursorParams{RunID: runID, Cursor: encoded}); err != nil {
		return fmt.Errorf("advance people cursor: %w", err)
	}
	return nil
}

func validCursor(cursor Cursor) bool {
	switch cursor.Resource {
	case ResourceComplete:
		return cursor.TeamID == 0 && cursor.TeamSlug == "" && cursor.NextURL == "" && cursor.PageNumber == 0
	case ResourceTeams, ResourceMembers, ResourceOwners, ResourceInvitations:
		return cursor.TeamID == 0 && cursor.TeamSlug == "" && cursor.PageNumber > 0
	case ResourceTeamMembers, ResourceTeamMaintainers, ResourceTeamRepositories:
		return cursor.TeamID > 0 && cursor.TeamSlug != "" && cursor.PageNumber > 0
	default:
		return false
	}
}

func normalizedPage(resource string, rows any) ([]byte, error) {
	valid := false
	switch resource {
	case ResourceTeams:
		_, valid = rows.([]Team)
	case ResourceMembers, ResourceOwners, ResourceTeamMembers, ResourceTeamMaintainers:
		_, valid = rows.([]Member)
	case ResourceTeamRepositories:
		_, valid = rows.([]Repository)
	case ResourceInvitations:
		_, valid = rows.([]Invitation)
	}
	if !valid {
		return nil, errors.New("invalid normalized people page type")
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return nil, fmt.Errorf("encode people page: %w", err)
	}
	if string(payload) == "null" {
		payload = []byte("[]")
	}
	return payload, nil
}

// RunTeams supplies a deterministic team sequence for nested read passes.
func RunTeams(ctx context.Context, q store.DBTX, runID int64) ([]Team, error) {
	rows, err := queries.ListRunTeams(ctx, q, runID)
	if err != nil {
		return nil, fmt.Errorf("read staged teams: %w", err)
	}
	teams := make([]Team, 0, len(rows))
	for _, row := range rows {
		team := Team{ID: row.ID, Slug: row.Slug, Name: row.Name, Privacy: row.Privacy}
		if len(row.Description) > 0 {
			if err := json.Unmarshal(row.Description, &team.Description); err != nil {
				return nil, fmt.Errorf("decode staged team description: %w", err)
			}
		}
		teams = append(teams, team)
	}
	return teams, nil
}

// RecordFailure leaves every published row and all staging intact for the next attempt.
func RecordFailure(ctx context.Context, q store.DBTX, installationID int64, code string, at time.Time) error {
	err := queries.RecordFailure(ctx, q, peopledb.RecordFailureParams{InstallationID: installationID, At: at, Code: code})
	if err != nil {
		return fmt.Errorf("record people failure: %w", err)
	}
	return nil
}

// DiscardRun drops an unfinished staged run so the next attempt can restart from fresh team slugs.
func DiscardRun(ctx context.Context, q store.DBTX, installationID, runID int64) error {
	if err := queries.DiscardRun(ctx, q, peopledb.DiscardRunParams{InstallationID: installationID, RunID: runID}); err != nil {
		return fmt.Errorf("discard people run: %w", err)
	}
	return nil
}
