package audit

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// Entry is the public, tenant-scoped audit representation.
type Entry struct {
	ID          int64           `json:"id"`
	OccurredAt  time.Time       `json:"occurred_at"`
	ActorUserID *int64          `json:"actor_user_id"`
	Action      string          `json:"action"`
	Target      *string         `json:"target"`
	Metadata    json.RawMessage `json:"metadata"`
	RequestID   *string         `json:"request_id"`
}

type Cursor struct {
	OccurredAt time.Time
	ID         int64
}

// List returns newest-first entries only for a currently granted installation.
func List(ctx context.Context, q store.DBTX, actorUserID, installationID int64, action string, after *Cursor, limit int) ([]Entry, error) {
	var granted bool
	err := q.QueryRow(ctx, `SELECT true FROM installations i
		JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = $1
		WHERE i.github_id = $2 AND i.deleted_at IS NULL`, actorUserID, installationID).Scan(&granted)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var at *time.Time
	var id int64
	if after != nil {
		at, id = &after.OccurredAt, after.ID
	}
	rows, err := q.Query(ctx, `SELECT e.id, e.occurred_at, e.actor_user_id, e.action, e.target, e.metadata, e.request_id
		FROM audit_events e
		JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
		JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = $1
		WHERE e.installation_id = $2 AND ($3 = '' OR e.action = $3)
			AND ($4::timestamptz IS NULL OR (e.occurred_at, e.id) < ($4, $5))
		ORDER BY e.occurred_at DESC, e.id DESC LIMIT $6`, actorUserID, installationID, action, at, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]Entry, 0)
	for rows.Next() {
		var entry Entry
		if err := rows.Scan(&entry.ID, &entry.OccurredAt, &entry.ActorUserID, &entry.Action, &entry.Target, &entry.Metadata, &entry.RequestID); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
