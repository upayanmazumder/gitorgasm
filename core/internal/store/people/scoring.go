package people

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

const scoringTeams = `SELECT t.github_id, t.slug, t.name,
	COALESCE(array_agg(r.full_name ORDER BY r.full_name) FILTER (WHERE r.github_id IS NOT NULL), '{}'::text[])
	FROM teams t
	LEFT JOIN team_repositories tr ON tr.installation_id = t.installation_id AND tr.team_id = t.github_id
	LEFT JOIN repositories r ON r.installation_id = tr.installation_id AND r.github_id = tr.repository_id AND r.deleted_at IS NULL`

// ScoringTeams streams definitions independently of members, including empty teams.
func ScoringTeams(ctx context.Context, q store.DBTX, installationID, userID int64) (pgx.Rows, error) {
	// sqlc cannot express: streams pgx.Rows to the scorer, while generated methods return slices
	return q.Query(ctx, scoringTeams+`
	JOIN session_installations ui ON ui.installation_id = t.installation_id AND ui.user_id = $2
	WHERE t.installation_id = $1 GROUP BY t.github_id, t.slug, t.name ORDER BY t.slug`, installationID, userID)
}

// WorkerScoringTeams binds background scoring to one installation without a user bypass.
func WorkerScoringTeams(ctx context.Context, q store.DBTX, installationID int64) (pgx.Rows, error) {
	// sqlc cannot express: streams pgx.Rows to the scorer, while generated methods return slices
	return q.Query(ctx, scoringTeams+`
	WHERE t.installation_id = $1 GROUP BY t.github_id, t.slug, t.name ORDER BY t.slug`, installationID)
}

const scoringMemberships = `SELECT m.github_user_id, t.github_id, t.slug, t.name FROM team_memberships m
	JOIN teams t ON t.installation_id = m.installation_id AND t.github_id = m.team_id`

// ScoringMemberships streams only stable real GitHub member IDs from the published mirror.
func ScoringMemberships(ctx context.Context, q store.DBTX, installationID, userID int64) (pgx.Rows, error) {
	// sqlc cannot express: streams pgx.Rows to the scorer, while generated methods return slices
	return q.Query(ctx, scoringMemberships+`
	JOIN session_installations ui ON ui.installation_id = m.installation_id AND ui.user_id = $2
	WHERE m.installation_id = $1 ORDER BY t.slug, m.github_user_id`, installationID, userID)
}

// WorkerScoringMemberships is the installation-bound background directory stream.
func WorkerScoringMemberships(ctx context.Context, q store.DBTX, installationID int64) (pgx.Rows, error) {
	// sqlc cannot express: streams pgx.Rows to the scorer, while generated methods return slices
	return q.Query(ctx, scoringMemberships+`
	WHERE m.installation_id = $1 ORDER BY t.slug, m.github_user_id`, installationID)
}
