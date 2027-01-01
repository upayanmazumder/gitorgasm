package publicdata

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

type overviewResponse struct {
	Login              string                     `json:"login"`
	Source             string                     `json:"source"`
	DataAsOf           *time.Time                 `json:"data_as_of"`
	From               *time.Time                 `json:"from"`
	To                 *time.Time                 `json:"to"`
	RepositoryCount    int64                      `json:"repository_count"`
	RepositoriesScan   *int64                     `json:"repositories_scanned"`
	RepositoriesPart   *int64                     `json:"repositories_partially_scanned"`
	MemberCount        *int64                     `json:"member_count"`
	MemberCountCapped  bool                       `json:"member_count_capped"`
	ActiveContributors int64                      `json:"active_contributors"`
	Counts             analytics.Counts           `json:"counts"`
	TopContributors    []analytics.TopContributor `json:"top_contributors"`
}

// storedOverview is the overview document a finished report carries; older ones lack partial coverage.
type storedOverview struct {
	RepositoryCount    int64                      `json:"repository_count"`
	RepositoriesScan   *int64                     `json:"repositories_scanned"`
	RepositoriesPart   *int64                     `json:"repositories_partially_scanned"`
	MemberCount        *int64                     `json:"member_count"`
	MemberCountCapped  bool                       `json:"member_count_capped"`
	ActiveContributors int64                      `json:"active_contributors"`
	Counts             map[string]int64           `json:"counts"`
	TopContributors    []analytics.TopContributor `json:"top_contributors"`
}

// Overview returns the activity counts of the last 30 days over public repositories only.
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	sub, ok := h.resolve(w, r)
	if !ok {
		return
	}
	var out overviewResponse
	var err error
	switch {
	case sub.Source == sourceInstallation:
		out, err = h.installedOverview(r, sub)
	case sub.hasReportData():
		out, err = reportOverview(sub)
	default:
		h.notFound(w, r)
		return
	}
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	h.writeJSON(w, r, out)
}

func (h *Handler) installedOverview(r *http.Request, sub subject) (overviewResponse, error) {
	out := overviewResponse{Login: sub.Login, Source: sourceInstallation}
	err := store.WithPublic(r.Context(), h.Pool, sub.InstallationID, statementTimeout, func(tx pgx.Tx) error {
		state, err := scores.GetPublicScoringState(r.Context(), tx, sub.InstallationID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		var from, to *time.Time
		if err == nil && state.ScoredGeneration > 0 && state.DataAsOf != nil {
			end := state.DataAsOf.UTC()
			start := end.AddDate(0, 0, -30)
			out.DataAsOf, out.From, out.To = state.DataAsOf, &start, &end
			from, to = &start, &end
		}
		overview, err := analytics.ReadPublicOverview(r.Context(), tx, sub.InstallationID, from, to)
		if err != nil {
			return err
		}
		out.RepositoryCount, out.ActiveContributors = overview.RepositoryCount, overview.ActiveContributors
		out.Counts, out.TopContributors = overview.Counts, overview.TopContributors
		return nil
	})
	return out, err
}

func reportOverview(sub subject) (overviewResponse, error) {
	var stored storedOverview
	if err := json.Unmarshal(sub.Report.Overview, &stored); err != nil {
		return overviewResponse{}, err
	}
	counts := analytics.EmptyCounts()
	for kind := range counts {
		counts[kind] = stored.Counts[kind]
	}
	top := stored.TopContributors
	if top == nil {
		top = []analytics.TopContributor{}
	}
	return overviewResponse{
		Login: sub.Login, Source: sourceReport, DataAsOf: sub.Report.DataAsOf,
		From: sub.Report.PeriodStart, To: sub.Report.PeriodEnd,
		RepositoryCount: stored.RepositoryCount, RepositoriesScan: stored.RepositoriesScan, RepositoriesPart: stored.RepositoriesPart,
		MemberCount: stored.MemberCount, MemberCountCapped: stored.MemberCountCapped,
		ActiveContributors: stored.ActiveContributors, Counts: counts, TopContributors: top,
	}, nil
}
