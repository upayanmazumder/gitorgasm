package people

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// State returns freshness separately from directory rows, including before the first pass.
func State(ctx context.Context, q store.DBTX, userID, installationID int64) (SyncState, error) {
	var state SyncState
	err := q.QueryRow(ctx, `SELECT s.last_started_at, s.last_succeeded_at, s.last_finished_at, s.last_error_code
		FROM installations i JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = $1
		LEFT JOIN people_sync_state s ON s.installation_id = i.github_id
		WHERE i.github_id = $2 AND i.deleted_at IS NULL`, userID, installationID).
		Scan(&state.LastStartedAt, &state.LastSucceededAt, &state.LastFinishedAt, &state.LastErrorCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return SyncState{}, store.ErrNotFound
	}
	if err != nil {
		return SyncState{}, fmt.Errorf("read people freshness: %w", err)
	}
	return state, nil
}

// ListMembers uses stable GitHub identity keysets, not mutable usernames.
func ListMembers(ctx context.Context, q store.DBTX, userID, installationID int64, role string, afterID int64, limit int) ([]Member, error) {
	if role == "all" {
		role = ""
	}
	if role != "" && role != "member" && role != "admin" {
		return nil, errors.New("invalid directory member role")
	}
	if limit < 1 || limit > 101 || afterID < 0 {
		return nil, errors.New("invalid directory page bounds")
	}
	if _, err := State(ctx, q, userID, installationID); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT m.github_user_id, m.login, m.role
		FROM organization_members m JOIN user_installations ui
		ON ui.installation_id = m.installation_id AND ui.user_id = $1
		JOIN installations i ON i.github_id = m.installation_id AND i.deleted_at IS NULL
		WHERE m.installation_id = $2 AND ($3 = '' OR m.role = $3) AND m.github_user_id > $4
		ORDER BY m.github_user_id LIMIT $5`, userID, installationID, role, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list directory members: %w", err)
	}
	members, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Member, error) {
		var member Member
		err := row.Scan(&member.ID, &member.Login, &member.Role)
		return member, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan directory members: %w", err)
	}
	if members == nil {
		members = []Member{}
	}
	return members, nil
}

// ListInvitations never reads or reconstructs an invitation email address.
func ListInvitations(ctx context.Context, q store.DBTX, userID, installationID, afterID int64, limit int) ([]Invitation, error) {
	if limit < 1 || limit > 101 || afterID < 0 {
		return nil, errors.New("invalid directory page bounds")
	}
	if _, err := State(ctx, q, userID, installationID); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT invitation.github_id, invitation.invitee_id, invitation.invitee_login,
		invitation.role, invitation.invited_at, invitation.team_count
		FROM organization_invitations invitation JOIN user_installations ui
		ON ui.installation_id = invitation.installation_id AND ui.user_id = $1
		JOIN installations i ON i.github_id = invitation.installation_id AND i.deleted_at IS NULL
		WHERE invitation.installation_id = $2 AND invitation.github_id > $3
		ORDER BY invitation.github_id LIMIT $4`, userID, installationID, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list directory invitations: %w", err)
	}
	invitations, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Invitation, error) {
		var invitation Invitation
		err := row.Scan(&invitation.ID, &invitation.InviteeID, &invitation.InviteeLogin,
			&invitation.Role, &invitation.InvitedAt, &invitation.TeamCount)
		return invitation, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan directory invitations: %w", err)
	}
	if invitations == nil {
		invitations = []Invitation{}
	}
	return invitations, nil
}
