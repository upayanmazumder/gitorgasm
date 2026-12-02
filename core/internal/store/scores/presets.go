package scores

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

var (
	ErrPresetLimit    = errors.New("too many scoring presets")
	ErrPresetActive   = errors.New("cannot delete the active scoring preset")
	ErrPresetNotFound = errors.New("scoring preset not found")
)

// MaxScoringPresets bounds saved presets per installation, including Default.
const MaxScoringPresets = 50

type ScoringPreset struct {
	Name     string          `json:"name"`
	Query    json.RawMessage `json:"query"`
	IsActive bool            `json:"is_active"`
}

func ListScoringPresets(ctx context.Context, q store.DBTX, installationID, userID int64) ([]ScoringPreset, error) {
	rows, err := q.Query(ctx, `SELECT p.name, p.query, p.is_active FROM scoring_presets p
		JOIN user_installations ui ON ui.installation_id = p.installation_id AND ui.user_id = $2
		WHERE p.installation_id = $1 ORDER BY lower(p.name), p.name`, installationID, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ScoringPreset, error) {
		var preset ScoringPreset
		err := row.Scan(&preset.Name, &preset.Query, &preset.IsActive)
		return preset, err
	})
}

// GetScoringPresetQuery returns the saved body, or nil for a missing or inaccessible preset.
func GetScoringPresetQuery(ctx context.Context, q store.DBTX, installationID, userID int64, name string) (json.RawMessage, error) {
	var query json.RawMessage
	err := q.QueryRow(ctx, `SELECT p.query FROM scoring_presets p
		JOIN user_installations ui ON ui.installation_id = p.installation_id AND ui.user_id = $2
		WHERE p.installation_id = $1 AND p.name = $3`, installationID, userID, name).Scan(&query)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return query, err
}

// ActiveRules reads only global scoring rules; saved period and filter are view options.
func ActiveRules(ctx context.Context, q store.DBTX, installationID, userID int64) (json.RawMessage, error) {
	var rules json.RawMessage
	err := q.QueryRow(ctx, `SELECT NULLIF(p.query->'rules', 'null'::jsonb) FROM scoring_presets p
		JOIN user_installations ui ON ui.installation_id = p.installation_id AND ui.user_id = $2
		WHERE p.installation_id = $1 AND p.is_active`, installationID, userID).Scan(&rules)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return rules, err
}

// WorkerActiveRules is the installation-bound worker equivalent of ActiveRules.
func WorkerActiveRules(ctx context.Context, q store.DBTX, installationID int64) (json.RawMessage, error) {
	var rules json.RawMessage
	err := q.QueryRow(ctx, `SELECT NULLIF(p.query->'rules', 'null'::jsonb) FROM scoring_presets p
		JOIN installations i ON i.github_id = p.installation_id AND i.deleted_at IS NULL
		WHERE p.installation_id = $1 AND p.is_active`, installationID).Scan(&rules)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return rules, err
}

// lockPresets serializes rules changes with contribution and membership publication.
func lockPresets(ctx context.Context, tx pgx.Tx, installationID, userID int64) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:scoring_input:' || $1::bigint::text, 0))`, installationID); err != nil {
		return err
	}
	var granted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_installations ui
		JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
		WHERE ui.installation_id = $1 AND ui.user_id = $2)`, installationID, userID).Scan(&granted); err != nil {
		return err
	}
	if !granted {
		return store.ErrNotFound
	}
	return nil
}

// changedRulesGeneration never scores before the first contribution publication.
func changedRulesGeneration(ctx context.Context, tx pgx.Tx, installationID int64, before json.RawMessage) (int64, error) {
	var generation int64
	err := tx.QueryRow(ctx, `UPDATE scoring_state SET generation = generation + 1
		WHERE installation_id = $1 AND generation > 0
		AND $2::jsonb IS DISTINCT FROM (SELECT NULLIF(query->'rules', 'null'::jsonb)
			FROM scoring_presets WHERE installation_id = $1 AND is_active)
		RETURNING generation`, installationID, before).Scan(&generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return generation, err
}

// UpsertScoringPreset returns the saved preset and any generation requiring a transactional scoring job.
func UpsertScoringPreset(ctx context.Context, tx pgx.Tx, installationID, userID int64, name string, query json.RawMessage) (ScoringPreset, int64, error) {
	var preset ScoringPreset
	if err := lockPresets(ctx, tx, installationID, userID); err != nil {
		return preset, 0, err
	}
	before, err := ActiveRules(ctx, tx, installationID, userID)
	if err != nil {
		return preset, 0, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO scoring_presets (installation_id, name, query)
		SELECT $1, $2, $3 WHERE (SELECT count(*) FROM scoring_presets WHERE installation_id = $1) < $4
			OR EXISTS (SELECT 1 FROM scoring_presets WHERE installation_id = $1 AND name = $2)
		ON CONFLICT (installation_id, name) DO UPDATE SET query = EXCLUDED.query, updated_at = now()
		RETURNING name, query, is_active`, installationID, name, query, MaxScoringPresets).
		Scan(&preset.Name, &preset.Query, &preset.IsActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return preset, 0, ErrPresetLimit
	}
	if err != nil {
		return preset, 0, err
	}
	generation, err := changedRulesGeneration(ctx, tx, installationID, before)
	return preset, generation, err
}

func DeleteScoringPreset(ctx context.Context, tx pgx.Tx, installationID, userID int64, name string) error {
	if err := lockPresets(ctx, tx, installationID, userID); err != nil {
		return err
	}
	var active bool
	err := tx.QueryRow(ctx, `SELECT is_active FROM scoring_presets WHERE installation_id = $1 AND name = $2`, installationID, name).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPresetNotFound
	}
	if err != nil {
		return err
	}
	if active {
		return ErrPresetActive
	}
	_, err = tx.Exec(ctx, `DELETE FROM scoring_presets WHERE installation_id = $1 AND name = $2`, installationID, name)
	return err
}

func ActivateScoringPreset(ctx context.Context, tx pgx.Tx, installationID, userID int64, name string) (ScoringPreset, int64, error) {
	var preset ScoringPreset
	if err := lockPresets(ctx, tx, installationID, userID); err != nil {
		return preset, 0, err
	}
	err := tx.QueryRow(ctx, `SELECT name, query, is_active FROM scoring_presets WHERE installation_id = $1 AND name = $2`, installationID, name).
		Scan(&preset.Name, &preset.Query, &preset.IsActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return preset, 0, ErrPresetNotFound
	}
	if err != nil || preset.IsActive {
		return preset, 0, err
	}
	before, err := ActiveRules(ctx, tx, installationID, userID)
	if err != nil {
		return preset, 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE scoring_presets SET is_active = false, updated_at = now() WHERE installation_id = $1 AND is_active`, installationID); err != nil {
		return preset, 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE scoring_presets SET is_active = true, updated_at = now() WHERE installation_id = $1 AND name = $2`, installationID, name); err != nil {
		return preset, 0, err
	}
	preset.IsActive = true
	generation, err := changedRulesGeneration(ctx, tx, installationID, before)
	return preset, generation, err
}
