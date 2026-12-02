package analytics

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// Counts contains recorded events, including bot and zero-point contributions.
type Counts map[string]int64

func EmptyCounts() Counts {
	return Counts{"commit": 0, "pr_open": 0, "pr_merge": 0, "pr_close_no_merge": 0,
		"review": 0, "review_comment": 0, "comment": 0, "issue_open": 0, "issue_close": 0}
}

type TopContributor struct {
	UserID     int64  `json:"user_id"`
	UserLogin  string `json:"user_login"`
	EventCount int64  `json:"event_count"`
}

type Overview struct {
	RepositoryCount    int64            `json:"repository_count"`
	MemberCount        int64            `json:"member_count"`
	TeamCount          int64            `json:"team_count"`
	ActiveContributors int64            `json:"active_contributors"`
	Counts             Counts           `json:"counts"`
	TopContributors    []TopContributor `json:"top_contributors"`
}

type Totals struct {
	Counts    Counts `json:"counts"`
	Additions int64  `json:"additions"`
	Deletions int64  `json:"deletions"`
}

// visibleEvents always checks the live grant and excludes removed repositories.
const visibleEvents = ` FROM contribution_events e
	JOIN repositories r ON r.installation_id = e.installation_id AND r.github_id = e.repository_id AND r.deleted_at IS NULL
	JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
	JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = $2
	WHERE e.installation_id = $1`

func ReadOverview(ctx context.Context, q store.DBTX, installationID, userID int64, from, to *time.Time) (Overview, error) {
	out := Overview{Counts: EmptyCounts(), TopContributors: []TopContributor{}}
	err := q.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM repositories r WHERE r.installation_id = i.github_id AND r.deleted_at IS NULL),
		(SELECT count(*) FROM organization_members m WHERE m.installation_id = i.github_id),
		(SELECT count(*) FROM teams t WHERE t.installation_id = i.github_id)
		FROM installations i JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = $2
		WHERE i.github_id = $1 AND i.deleted_at IS NULL`, installationID, userID).
		Scan(&out.RepositoryCount, &out.MemberCount, &out.TeamCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, store.ErrNotFound
	}
	if err != nil || from == nil || to == nil {
		return out, err
	}
	totals, err := ReadTotals(ctx, q, installationID, userID, 0, *from, *to)
	if err != nil {
		return out, err
	}
	out.Counts = totals.Counts
	err = q.QueryRow(ctx, `SELECT count(DISTINCT e.user_id)`+visibleEvents+
		` AND e.occurred_at >= $3 AND e.occurred_at < $4`, installationID, userID, eventBound(*from), eventBound(*to)).
		Scan(&out.ActiveContributors)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT e.user_id,
		(array_agg(e.user_login ORDER BY e.occurred_at DESC, e.repository_id DESC, e.event_id DESC))[1], count(*)`+
		visibleEvents+` AND e.occurred_at >= $3 AND e.occurred_at < $4
		GROUP BY e.user_id ORDER BY count(*) DESC, e.user_id LIMIT 10`, installationID, userID, eventBound(*from), eventBound(*to))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var row TopContributor
		if err := rows.Scan(&row.UserID, &row.UserLogin, &row.EventCount); err != nil {
			return out, err
		}
		out.TopContributors = append(out.TopContributors, row)
	}
	return out, rows.Err()
}

// ContributorLogin accepts a stable ID from the published directory or visible history.
func ContributorLogin(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64) (string, error) {
	var login string
	err := q.QueryRow(ctx, `SELECT candidate.login FROM (
		SELECT m.login, 0 AS priority, NULL::timestamptz AS occurred_at, 0::bigint AS repository_id, ''::text AS event_id
		FROM organization_members m
		JOIN installations i ON i.github_id = m.installation_id AND i.deleted_at IS NULL
		JOIN user_installations ui ON ui.installation_id = m.installation_id AND ui.user_id = $2
		WHERE m.installation_id = $1 AND m.github_user_id = $3
		UNION ALL SELECT e.user_login, 1, e.occurred_at, e.repository_id, e.event_id`+
		visibleEvents+` AND e.user_id = $3
		) candidate ORDER BY priority, occurred_at DESC, repository_id DESC, event_id DESC LIMIT 1`,
		installationID, userID, contributorID).Scan(&login)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", store.ErrNotFound
	}
	return login, err
}

// ReadTotals preserves exact intraday half-open bounds rather than rounding to rollup days.
func ReadTotals(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64, from, to time.Time) (Totals, error) {
	out := Totals{Counts: EmptyCounts()}
	rows, err := q.Query(ctx, `SELECT e.kind, count(*),
		COALESCE(sum((e.metadata->>'additions')::bigint), 0),
		COALESCE(sum((e.metadata->>'deletions')::bigint), 0)`+visibleEvents+
		` AND ($3::bigint = 0 OR e.user_id = $3) AND e.occurred_at >= $4 AND e.occurred_at < $5 GROUP BY e.kind`,
		installationID, userID, contributorID, eventBound(from), eventBound(to))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var count, additions, deletions int64
		if err := rows.Scan(&kind, &count, &additions, &deletions); err != nil {
			return out, err
		}
		out.Counts[kind] = count
		out.Additions += additions
		out.Deletions += deletions
	}
	return out, rows.Err()
}

// PostgreSQL stores microseconds; ceiling preserves half-open nanosecond comparisons.
func eventBound(t time.Time) time.Time {
	rounded := t.Truncate(time.Microsecond)
	if rounded.Before(t) {
		return rounded.Add(time.Microsecond)
	}
	return rounded
}
