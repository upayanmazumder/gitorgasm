package people

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// InstallationIdentity returns the active installation identity without a GitHub request.
func InstallationIdentity(ctx context.Context, q store.DBTX, installationID int64) (Installation, error) {
	var installation Installation
	err := q.QueryRow(ctx, `SELECT i.github_id, a.login, a.type
		FROM installations i JOIN accounts a ON a.github_id = i.account_id
		WHERE i.github_id = $1 AND i.deleted_at IS NULL AND i.suspended_at IS NULL`, installationID).
		Scan(&installation.ID, &installation.Login, &installation.AccountType)
	if errors.Is(err, pgx.ErrNoRows) {
		return Installation{}, store.ErrNotFound
	}
	if err != nil {
		return Installation{}, fmt.Errorf("read people installation identity: %w", err)
	}
	return installation, nil
}

// StartRun resumes staged pages; callers serialize attempts with the installation session lock.
func StartRun(ctx context.Context, q store.DBTX, installationID int64, at time.Time) (Run, error) {
	var run Run
	var cursor []byte
	err := q.QueryRow(ctx, `WITH active AS MATERIALIZED (
		SELECT github_id FROM installations
		WHERE github_id = $1 AND deleted_at IS NULL AND suspended_at IS NULL FOR UPDATE
	), existing AS MATERIALIZED (
		SELECT r.id, r.installation_id, r.cursor, r.started_at FROM people_sync_runs r
		JOIN active a ON a.github_id = r.installation_id ORDER BY r.id DESC LIMIT 1
	), created AS (
		INSERT INTO people_sync_runs (installation_id, cursor, started_at)
		SELECT github_id, '{"resource":"teams","page_number":1}'::jsonb, $2 FROM active
		WHERE NOT EXISTS (SELECT 1 FROM existing)
		RETURNING id, installation_id, cursor, started_at
	), started AS (
		INSERT INTO people_sync_state (installation_id, last_started_at, last_error_code)
		SELECT github_id, $2, NULL FROM active
		ON CONFLICT (installation_id) DO UPDATE
		SET last_started_at = EXCLUDED.last_started_at, last_error_code = NULL
	)
	SELECT * FROM existing UNION ALL SELECT * FROM created`, installationID, at).
		Scan(&run.ID, &run.InstallationID, &cursor, &run.StartedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, store.ErrNotFound
	}
	if err != nil {
		return Run{}, fmt.Errorf("start people run: %w", err)
	}
	if err := json.Unmarshal(cursor, &run.Cursor); err != nil {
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
	var encoded []byte
	if err := tx.QueryRow(ctx, `SELECT cursor FROM people_sync_runs WHERE id = $1 FOR UPDATE`, runID).Scan(&encoded); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return store.ErrNotFound
		}
		return fmt.Errorf("lock people run: %w", err)
	}
	var replay bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM people_sync_pages
		WHERE run_id = $1 AND resource = $2 AND parent_id = $3 AND page_number = $4)`,
		runID, resource, parentID, pageNumber).Scan(&replay); err != nil {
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
	if _, err := tx.Exec(ctx, `INSERT INTO people_sync_pages (run_id, resource, parent_id, page_number, rows)
		VALUES ($1, $2, $3, $4, $5)`, runID, resource, parentID, pageNumber, payload); err != nil {
		return fmt.Errorf("stage people page: %w", err)
	}
	encoded, err = json.Marshal(next)
	if err != nil {
		return fmt.Errorf("encode people cursor: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE people_sync_runs SET cursor = $2 WHERE id = $1`, runID, encoded); err != nil {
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
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (t.id) t.id, t.slug, t.name, t.description, t.privacy
		FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows)
		AS t(id bigint, slug text, name text, description text, privacy text)
		WHERE p.run_id = $1 AND p.resource = 'teams' ORDER BY t.id, p.page_number DESC`, runID)
	if err != nil {
		return nil, fmt.Errorf("read staged teams: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Team, error) {
		var team Team
		err := row.Scan(&team.ID, &team.Slug, &team.Name, &team.Description, &team.Privacy)
		return team, err
	})
}

// RecordFailure leaves every published row and all staging intact for the next attempt.
func RecordFailure(ctx context.Context, q store.DBTX, installationID int64, code string, at time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO people_sync_state (installation_id, last_finished_at, last_error_code)
		VALUES ($1, $2, $3) ON CONFLICT (installation_id) DO UPDATE
		SET last_finished_at = EXCLUDED.last_finished_at, last_error_code = EXCLUDED.last_error_code`, installationID, at, code)
	if err != nil {
		return fmt.Errorf("record people failure: %w", err)
	}
	return nil
}
