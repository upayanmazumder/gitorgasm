package analytics

import (
	"context"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

type Repository struct {
	RepositoryID int64  `json:"repository_id"`
	Name         string `json:"name"`
	FullName     string `json:"full_name"`
	Totals
}

type RepositoryCursor struct {
	Name string
	ID   int64
}

func ContributorRepositories(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64, from, to time.Time, after *RepositoryCursor, limit int) ([]Repository, error) {
	name, id := "", int64(0)
	if after != nil {
		name, id = after.Name, after.ID
	}
	rows, err := q.Query(ctx, `WITH kinds AS (
		SELECT e.repository_id, r.name, r.full_name, e.kind, count(*) AS event_count,
		COALESCE(sum((e.metadata->>'additions')::bigint), 0) AS additions,
		COALESCE(sum((e.metadata->>'deletions')::bigint), 0) AS deletions`+visibleEvents+`
		AND e.user_id = $3 AND e.occurred_at >= $4 AND e.occurred_at < $5
		AND ($7::bigint = 0 OR (lower(r.name), r.github_id) > ($6, $7))
		GROUP BY e.repository_id, r.name, r.full_name, e.kind
		) SELECT repository_id, name, full_name, jsonb_object_agg(kind, event_count), sum(additions), sum(deletions)
		FROM kinds GROUP BY repository_id, name, full_name ORDER BY lower(name), repository_id LIMIT $8`,
		installationID, userID, contributorID, eventBound(from), eventBound(to), name, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Repository{}
	for rows.Next() {
		row := Repository{Totals: Totals{Counts: EmptyCounts()}}
		var counts Counts
		if err := rows.Scan(&row.RepositoryID, &row.Name, &row.FullName, &counts, &row.Additions, &row.Deletions); err != nil {
			return nil, err
		}
		for kind, count := range counts {
			row.Counts[kind] = count
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

type Day struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

// ContributorHeatmap reads whole UTC days from the atomically published rollups.
func ContributorHeatmap(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64, from, to time.Time) ([]Day, error) {
	rows, err := q.Query(ctx, `SELECT d.day, COALESCE(sum(d.event_count), 0)
		FROM contribution_daily_rollups d
		JOIN repositories r ON r.installation_id = d.installation_id AND r.github_id = d.repository_id AND r.deleted_at IS NULL
		JOIN installations i ON i.github_id = d.installation_id AND i.deleted_at IS NULL
		JOIN user_installations ui ON ui.installation_id = d.installation_id AND ui.user_id = $2
		WHERE d.installation_id = $1 AND d.user_id = $3 AND d.day >= ($4::timestamptz AT TIME ZONE 'UTC')::date
		AND d.day < ($5::timestamptz AT TIME ZONE 'UTC')::date GROUP BY d.day ORDER BY d.day`,
		installationID, userID, contributorID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]int64)
	for rows.Next() {
		var date time.Time
		var count int64
		if err := rows.Scan(&date, &count); err != nil {
			return nil, err
		}
		counts[date.Format(time.DateOnly)] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	days := make([]Day, 0, 365)
	for day := from; day.Before(to); day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		days = append(days, Day{Date: date, Count: counts[date]})
	}
	return days, nil
}
