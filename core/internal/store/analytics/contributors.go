package analytics

import (
	"context"
	"encoding/json"
	"maps"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics/analyticsdb"
)

type Repository struct {
	RepositoryID int64  `json:"repository_id"`
	Name         string `json:"name"`
	FullName     string `json:"full_name"`
	Totals
}

// ContributorRepositories returns one page of a contributor's repositories, busiest first,
// with the total number of repositories they touched in the period.
func ContributorRepositories(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64, from, to time.Time, offset, limit int) ([]Repository, int64, error) {
	if offset < 0 || limit < 1 || limit > store.MaxPageLimit {
		return nil, 0, store.ErrInvalidPage
	}
	params := analyticsdb.ContributorRepositoriesParams{
		UserID: userID, InstallationID: installationID, ContributorID: contributorID,
		FromAt: eventBound(from), ToAt: eventBound(to), PageOffset: int64(offset), PageLimit: int64(limit),
	}
	rows, err := queries.ContributorRepositories(ctx, q, params)
	if err != nil {
		return nil, 0, err
	}
	if len(rows) == 0 && offset > 0 {
		// A page past the end re-reads the first row so the total stays exact.
		params.PageOffset, params.PageLimit = 0, 1
		if rows, err = queries.ContributorRepositories(ctx, q, params); err != nil {
			return nil, 0, err
		}
		if len(rows) == 0 {
			return []Repository{}, 0, nil
		}
		return []Repository{}, rows[0].Total, nil
	}
	items := make([]Repository, 0, len(rows))
	var total int64
	for _, r := range rows {
		row := Repository{RepositoryID: r.RepositoryID, Name: r.Name, FullName: r.FullName,
			Counts: EmptyCounts(), Additions: r.Additions, Deletions: r.Deletions}
		var counts Counts
		if err := json.Unmarshal(r.Counts, &counts); err != nil {
			return nil, 0, err
		}
		maps.Copy(row.Counts, counts)
		items = append(items, row)
		total = r.Total
	}
	return items, total, nil
}

type Day struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

// ContributorHeatmap reads whole UTC days from the atomically published rollups.
// ContributorFirstDay returns the contributor's first UTC day with activity before to, or nil.
func ContributorFirstDay(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64, to time.Time) (*time.Time, error) {
	day, err := queries.ContributorFirstDay(ctx, q, analyticsdb.ContributorFirstDayParams{
		UserID: userID, InstallationID: installationID, ContributorID: contributorID, ToAt: to})
	if err != nil || !day.Valid {
		return nil, err
	}
	first := day.Time.UTC()
	return &first, nil
}

func ContributorHeatmap(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64, from, to time.Time) ([]Day, error) {
	rows, err := queries.ContributorHeatmap(ctx, q, analyticsdb.ContributorHeatmapParams{
		UserID: userID, InstallationID: installationID, ContributorID: contributorID, FromAt: from, ToAt: to})
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(rows))
	for _, row := range rows {
		counts[row.Day.Time.Format(time.DateOnly)] = row.EventCount
	}
	days := make([]Day, 0, int(to.Sub(from)/(24*time.Hour)))
	for day := from; day.Before(to); day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		days = append(days, Day{Date: date, Count: counts[date]})
	}
	return days, nil
}

// ContributorSearchLimit is the most contributors SearchContributors returns.
const ContributorSearchLimit = 20

// SearchContributors returns up to ContributorSearchLimit all-time contributors, busiest first,
// whose login contains search as a literal case-insensitive substring. An empty search matches all.
func SearchContributors(ctx context.Context, q store.DBTX, installationID, userID int64, search string) ([]TopContributor, error) {
	rows, err := queries.SearchContributors(ctx, q, analyticsdb.SearchContributorsParams{
		UserID: userID, InstallationID: installationID, Search: store.LikePattern(search), RowLimit: ContributorSearchLimit})
	if err != nil {
		return nil, err
	}
	out := make([]TopContributor, 0, len(rows))
	for _, r := range rows {
		out = append(out, TopContributor{UserID: r.UserID, UserLogin: r.UserLogin, EventCount: r.EventCount})
	}
	return out, nil
}
