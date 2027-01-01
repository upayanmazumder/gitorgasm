package scorer

import (
	"context"
	"encoding/json"
	"io"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
)

func writeTeams(ctx context.Context, w io.Writer, enc *json.Encoder, q store.DBTX, installationID, userID int64, worker bool) error {
	var rows pgx.Rows
	var err error
	if worker {
		rows, err = people.WorkerScoringTeams(ctx, q, installationID)
	} else {
		rows, err = people.ScoringTeams(ctx, q, installationID, userID)
	}
	if err != nil {
		return err
	}
	defer rows.Close()
	first := true
	for rows.Next() {
		var team struct {
			ID           int64    `json:"teamId"`
			Slug         string   `json:"teamSlug"`
			Name         string   `json:"teamName"`
			Repositories []string `json:"repositoryNames"`
		}
		if err := rows.Scan(&team.ID, &team.Slug, &team.Name, &team.Repositories); err != nil {
			return err
		}
		if team.Repositories == nil {
			team.Repositories = []string{}
		}
		if !first {
			if _, err := io.WriteString(w, ","); err != nil {
				return err
			}
		}
		first = false
		if err := enc.Encode(team); err != nil {
			return err
		}
	}
	return rows.Err()
}

func writeMemberships(ctx context.Context, w io.Writer, enc *json.Encoder, q store.DBTX, installationID, userID int64, worker bool) error {
	var rows pgx.Rows
	var err error
	if worker {
		rows, err = people.WorkerScoringMemberships(ctx, q, installationID)
	} else {
		rows, err = people.ScoringMemberships(ctx, q, installationID, userID)
	}
	if err != nil {
		return err
	}
	defer rows.Close()
	first := true
	for rows.Next() {
		var membership struct {
			UserID int64  `json:"userId"`
			TeamID int64  `json:"teamId"`
			Slug   string `json:"teamSlug"`
			Name   string `json:"teamName"`
		}
		if err := rows.Scan(&membership.UserID, &membership.TeamID, &membership.Slug, &membership.Name); err != nil {
			return err
		}
		if !first {
			if _, err := io.WriteString(w, ","); err != nil {
				return err
			}
		}
		first = false
		if err := enc.Encode(membership); err != nil {
			return err
		}
	}
	return rows.Err()
}
