package people

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people/peopledb"
)

// State returns freshness separately from directory rows, including before the first pass.
func State(ctx context.Context, q store.DBTX, userID, installationID int64) (SyncState, error) {
	row, err := queries.GetSyncState(ctx, q, peopledb.GetSyncStateParams{UserID: userID, InstallationID: installationID})
	if errors.Is(err, pgx.ErrNoRows) {
		return SyncState{}, store.ErrNotFound
	}
	if err != nil {
		return SyncState{}, fmt.Errorf("read people freshness: %w", err)
	}
	return SyncState{
		LastStartedAt:   row.LastStartedAt,
		LastSucceededAt: row.LastSucceededAt,
		LastFinishedAt:  row.LastFinishedAt,
		LastErrorCode:   row.LastErrorCode,
	}, nil
}

// ListMembers returns one page of members ordered by sort (login or role) and direction,
// optionally filtered by role and a case-insensitive literal login substring, with the total matching count.
func ListMembers(ctx context.Context, q store.DBTX, userID, installationID int64, role, search, sort string, descending bool,
	offset, limit int,
) ([]Member, int64, error) {
	if role == "all" {
		role = ""
	}
	if role != "" && role != "member" && role != "admin" {
		return nil, 0, errors.New("invalid directory member role")
	}
	if _, err := State(ctx, q, userID, installationID); err != nil {
		return nil, 0, err
	}
	pattern := store.LikePattern(search)
	members, total, err := store.FetchPage(offset, limit, func(pageOffset, pageLimit int64) ([]Member, int64, error) {
		rows, err := queries.ListMembers(ctx, q, peopledb.ListMembersParams{
			UserID: userID, InstallationID: installationID, Role: role, SearchPattern: pattern,
			Sort: sort, Descending: descending,
			PageOffset: pageOffset, PageLimit: pageLimit,
		})
		if err != nil {
			return nil, 0, err
		}
		page := make([]Member, len(rows))
		var total int64
		for i, row := range rows {
			page[i] = Member{ID: row.GithubUserID, Login: row.Login, Role: row.Role}
			total = row.Total
		}
		return page, total, nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list directory members: %w", err)
	}
	return members, total, nil
}

// ListInvitations returns one page of invitations, newest first, and never reads or
// reconstructs an invitation email address.
func ListInvitations(ctx context.Context, q store.DBTX, userID, installationID int64, offset, limit int) ([]Invitation, int64, error) {
	if _, err := State(ctx, q, userID, installationID); err != nil {
		return nil, 0, err
	}
	invitations, total, err := store.FetchPage(offset, limit, func(pageOffset, pageLimit int64) ([]Invitation, int64, error) {
		rows, err := queries.ListInvitations(ctx, q, peopledb.ListInvitationsParams{
			UserID: userID, InstallationID: installationID, PageOffset: pageOffset, PageLimit: pageLimit,
		})
		if err != nil {
			return nil, 0, err
		}
		page := make([]Invitation, len(rows))
		var total int64
		for i, row := range rows {
			page[i] = Invitation{
				ID: row.GithubID, InviteeID: row.InviteeID, InviteeLogin: row.InviteeLogin,
				Role: row.Role, InvitedAt: row.InvitedAt, TeamCount: int(row.TeamCount),
			}
			total = row.Total
		}
		return page, total, nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list directory invitations: %w", err)
	}
	return invitations, total, nil
}
