package analytics

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	analyticsstore "github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

func (s *Handler) Heatmap(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	query, err := queryValues(r, "start", "end")
	if err != nil {
		s.readError(w, r, err)
		return
	}
	contributor, err := contributorID(r)
	if err != nil {
		s.readError(w, r, err)
		return
	}
	end, err := timestamp(query.Get("end"))
	if err != nil {
		s.readError(w, r, err)
		return
	}
	start, err := timestamp(query.Get("start"))
	if err != nil {
		s.readError(w, r, err)
		return
	}
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	out := HeatmapResponse{Days: []analyticsstore.Day{}}
	err = pgx.BeginTxFunc(r.Context(), s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := store.BindInstallation(r.Context(), tx, u.UserID, id); err != nil {
			return err
		}
		raw, err := scores.GetScoringState(r.Context(), tx, id, u.UserID)
		if err != nil {
			return err
		}
		out.State = s.state(raw)
		if _, err := analyticsstore.ContributorLogin(r.Context(), tx, id, u.UserID, contributor); err != nil {
			return err
		}
		if end == nil {
			if raw.LastIngestedAt == nil {
				return nil
			}
			// The ingestion watermark is exclusive; its UTC date is not fully covered.
			last := utcDate(*raw.LastIngestedAt).AddDate(0, 0, -1)
			end = &last
		}
		to := utcDate(*end).AddDate(0, 0, 1)
		from, err := heatmapStart(start, to, func() (*time.Time, error) {
			return analyticsstore.ContributorFirstDay(r.Context(), tx, id, u.UserID, contributor, to)
		})
		if err != nil {
			return err
		}
		if from.Year() < 1 || to.Year() > 9999 {
			return errInvalidQuery
		}
		out.From, out.To = &from, &to
		out.Days, err = analyticsstore.ContributorHeatmap(r.Context(), tx, id, u.UserID, contributor, from, to)
		return err
	})
	if err != nil {
		s.readError(w, r, err)
		return
	}
	if err := response.CachedJSON(w, r, out); err != nil {
		response.InternalError(s.Log, w, r, err)
	}
}

func utcDate(t time.Time) time.Time {
	utc := t.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
}

// Heatmap windows: one year by default, never longer than ten.
const (
	defaultHeatmapDays = 365
	maxHeatmapDays     = 3650
)

// heatmapStart picks the first UTC day of the window that ends before to. Without start it is one year.
// A start that reaches back more than a year begins at the contributor's first active day instead, so all
// time is not years of empty squares, but never inside the last year and never more than ten years back.
func heatmapStart(start *time.Time, to time.Time, firstDay func() (*time.Time, error)) (time.Time, error) {
	year := to.AddDate(0, 0, -defaultHeatmapDays)
	if start == nil {
		return year, nil
	}
	from := utcDate(*start)
	if !from.Before(to) {
		return time.Time{}, errInvalidQuery
	}
	if from.Before(year) {
		first, err := firstDay()
		if err != nil {
			return time.Time{}, err
		}
		switch {
		case first == nil || !first.Before(year):
			from = year
		case first.After(from):
			from = *first
		}
	}
	if limit := to.AddDate(0, 0, -maxHeatmapDays); from.Before(limit) {
		from = limit
	}
	return from, nil
}
