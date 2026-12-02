package analytics

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	analyticsstore "github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
)

func queryValues(r *http.Request, allowed ...string) (url.Values, error) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, errInvalidQuery
	}
	for key, entries := range values {
		known := false
		for _, candidate := range allowed {
			if key == candidate {
				known = true
				break
			}
		}
		if !known || len(entries) != 1 || entries[0] == "" {
			return nil, errInvalidQuery
		}
	}
	return values, nil
}

func timestamp(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || parsed.Year() < 1 || parsed.Year() > 9999 {
		return nil, errInvalidQuery
	}
	utc := parsed.UTC()
	if utc.Year() < 1 || utc.Year() > 9999 {
		return nil, errInvalidQuery
	}
	return &utc, nil
}

func requestedBounds(q url.Values) (*time.Time, *time.Time, error) {
	from, err := timestamp(q.Get("from"))
	if err != nil {
		return nil, nil, err
	}
	to, err := timestamp(q.Get("to"))
	if err != nil || from != nil && to != nil && !from.Before(*to) {
		return nil, nil, errInvalidQuery
	}
	return from, to, nil
}

func anchoredBounds(from, to, lastIngestedAt *time.Time) (*time.Time, *time.Time, error) {
	if to == nil && lastIngestedAt != nil {
		utc := lastIngestedAt.UTC()
		to = &utc
	}
	if from == nil && to != nil {
		start := to.AddDate(0, 0, -30)
		from = &start
	}
	if from != nil && to != nil && !from.Before(*to) {
		return nil, nil, errInvalidQuery
	}
	if from != nil && from.Year() < 1 || to != nil && to.Year() > 9999 {
		return nil, nil, errInvalidQuery
	}
	return from, to, nil
}

func contributorID(r *http.Request) (int64, error) {
	value := r.PathValue("userID")
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return 0, errInvalidQuery
		}
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, errInvalidQuery
	}
	return id, nil
}

type profileCursor struct {
	InstallationID int64     `json:"installation_id"`
	ContributorID  int64     `json:"contributor_id"`
	From           time.Time `json:"from"`
	To             time.Time `json:"to"`
	Name           string    `json:"name"`
	ID             int64     `json:"id"`
}

func decodeCursor(value string, installationID, contributorID int64, from, to *time.Time) (*analyticsstore.RepositoryCursor, error) {
	if value == "" {
		return nil, nil
	}
	if len(value) > 2048 || from == nil || to == nil {
		return nil, errInvalidCursor
	}
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, errInvalidCursor
	}
	var cursor profileCursor
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cursor); err != nil {
		return nil, errInvalidCursor
	}
	if err := decoder.Decode(new(any)); err != io.EOF || cursor.ID <= 0 || cursor.Name == "" || cursor.Name != strings.ToLower(cursor.Name) ||
		cursor.InstallationID != installationID || cursor.ContributorID != contributorID || !cursor.From.Equal(*from) || !cursor.To.Equal(*to) {
		return nil, errInvalidCursor
	}
	return &analyticsstore.RepositoryCursor{Name: cursor.Name, ID: cursor.ID}, nil
}

func encodeCursor(installationID, contributorID int64, from, to time.Time, last analyticsstore.Repository) (string, error) {
	data, err := json.Marshal(profileCursor{InstallationID: installationID, ContributorID: contributorID,
		From: from, To: to, Name: strings.ToLower(last.Name), ID: last.RepositoryID})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}
