package analytics

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics/analyticsdb"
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

func ReadOverview(ctx context.Context, q store.DBTX, installationID, userID, viewerGitHubID int64, from, to *time.Time) (Overview, error) {
	out := Overview{Counts: EmptyCounts(), TopContributors: []TopContributor{}}
	counts, err := queries.OverviewCounts(ctx, q, analyticsdb.OverviewCountsParams{UserID: userID, InstallationID: installationID, ViewerGithubID: viewerGitHubID})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, store.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	out.RepositoryCount, out.MemberCount, out.TeamCount = counts.RepositoryCount, counts.MemberCount, counts.TeamCount
	if from == nil || to == nil {
		return out, nil
	}
	totals, err := ReadTotals(ctx, q, installationID, userID, 0, *from, *to)
	if err != nil {
		return out, err
	}
	out.Counts = totals.Counts
	out.ActiveContributors, err = queries.CountActiveContributors(ctx, q, analyticsdb.CountActiveContributorsParams{
		UserID: userID, InstallationID: installationID, FromAt: eventBound(*from), ToAt: eventBound(*to)})
	if err != nil {
		return out, err
	}
	top, err := queries.TopContributors(ctx, q, analyticsdb.TopContributorsParams{
		UserID: userID, InstallationID: installationID, FromAt: eventBound(*from), ToAt: eventBound(*to)})
	if err != nil {
		return out, err
	}
	for _, row := range top {
		out.TopContributors = append(out.TopContributors, TopContributor(row))
	}
	return out, nil
}

// LastActivity returns 00:00 UTC of the latest day with visible activity, optionally for one
// contributor (contributorID 0 means everyone), or nil when nothing was recorded.
func LastActivity(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64) (*time.Time, error) {
	var day time.Time
	var err error
	if contributorID == 0 {
		day, err = queries.OrganizationLastActivityDay(ctx, q, analyticsdb.OrganizationLastActivityDayParams{
			UserID: userID, InstallationID: installationID})
	} else {
		day, err = queries.ContributorLastActivityDay(ctx, q, analyticsdb.ContributorLastActivityDayParams{
			UserID: userID, InstallationID: installationID, ContributorID: contributorID})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	utc := day.UTC()
	return &utc, nil
}

// ContributorLogin accepts a stable ID from the published directory or visible history.
func ContributorLogin(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64) (string, error) {
	login, err := queries.ContributorLogin(ctx, q, analyticsdb.ContributorLoginParams{
		UserID: userID, InstallationID: installationID, ContributorID: contributorID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", store.ErrNotFound
	}
	return login, err
}

// ReadTotals preserves exact intraday half-open bounds rather than rounding to rollup days.
// contributorID 0 reads the whole organization.
func ReadTotals(ctx context.Context, q store.DBTX, installationID, userID, contributorID int64, from, to time.Time) (Totals, error) {
	out := Totals{Counts: EmptyCounts()}
	var rows []analyticsdb.ReadOrganizationTotalsRow
	var err error
	if contributorID == 0 {
		rows, err = queries.ReadOrganizationTotals(ctx, q, analyticsdb.ReadOrganizationTotalsParams{
			UserID: userID, InstallationID: installationID, FromAt: eventBound(from), ToAt: eventBound(to)})
	} else {
		var contributorRows []analyticsdb.ReadContributorTotalsRow
		contributorRows, err = queries.ReadContributorTotals(ctx, q, analyticsdb.ReadContributorTotalsParams{
			UserID: userID, InstallationID: installationID, ContributorID: contributorID, FromAt: eventBound(from), ToAt: eventBound(to)})
		for _, row := range contributorRows {
			rows = append(rows, analyticsdb.ReadOrganizationTotalsRow(row))
		}
	}
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		out.Counts[row.Kind] = row.EventCount
		out.Additions += row.Additions
		out.Deletions += row.Deletions
	}
	return out, nil
}

// PostgreSQL stores microseconds; ceiling preserves half-open nanosecond comparisons.
func eventBound(t time.Time) time.Time {
	rounded := t.Truncate(time.Microsecond)
	if rounded.Before(t) {
		return rounded.Add(time.Microsecond)
	}
	return rounded
}

// PublicOverview is the public-repository slice of an installed organization's activity.
type PublicOverview struct {
	RepositoryCount int64
	PublicActivity
}

// PublicActivity is the event activity of public, live repositories in one window.
type PublicActivity struct {
	ActiveContributors int64            `json:"active_contributors"`
	Counts             Counts           `json:"counts"`
	TopContributors    []TopContributor `json:"top_contributors"`
}

// PublicActivityWindow is the 30 days ending at a public board's watermark.
func PublicActivityWindow(asOf time.Time) (from, to time.Time) {
	to = asOf.UTC()
	return to.AddDate(0, 0, -30), to
}

// ReadPublicOverview counts only public, live repositories and never touches membership.
// A nil from or to returns the repository count with zero activity.
func ReadPublicOverview(ctx context.Context, q store.DBTX, installationID int64, from, to *time.Time) (PublicOverview, error) {
	out := PublicOverview{Counts: EmptyCounts(), TopContributors: []TopContributor{}}
	var err error
	if out.RepositoryCount, err = queries.PublicRepositoryCount(ctx, q, installationID); err != nil {
		return out, err
	}
	if from == nil || to == nil {
		return out, nil
	}
	out.PublicActivity, err = ReadPublicActivity(ctx, q, installationID, *from, *to)
	return out, err
}

// ReadPublicActivity reads the activity of public, live repositories in [from, to).
func ReadPublicActivity(ctx context.Context, q store.DBTX, installationID int64, from, to time.Time) (PublicActivity, error) {
	out := PublicActivity{Counts: EmptyCounts(), TopContributors: []TopContributor{}}
	fromAt, toAt := eventBound(from), eventBound(to)
	rows, err := queries.ReadPublicTotals(ctx, q, analyticsdb.ReadPublicTotalsParams{InstallationID: installationID, FromAt: fromAt, ToAt: toAt})
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		out.Counts[row.Kind] = row.EventCount
	}
	if out.ActiveContributors, err = queries.CountPublicActiveContributors(ctx, q,
		analyticsdb.CountPublicActiveContributorsParams{InstallationID: installationID, FromAt: fromAt, ToAt: toAt}); err != nil {
		return out, err
	}
	top, err := queries.PublicTopContributors(ctx, q, analyticsdb.PublicTopContributorsParams{InstallationID: installationID, FromAt: fromAt, ToAt: toAt})
	if err != nil {
		return out, err
	}
	for _, row := range top {
		out.TopContributors = append(out.TopContributors, TopContributor(row))
	}
	return out, nil
}
