package scores

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
)

const maxScoreQueryBytes = 16 << 10

// scoreQuery re-encodes decoded objects with sorted keys for stable cache keys.
type scoreQuery map[string]any

func readScoreQuery(w http.ResponseWriter, r *http.Request) (scoreQuery, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		response.Error(w, r, http.StatusUnsupportedMediaType, "invalid_request", "the request must use application/json")
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxScoreQueryBytes))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			response.Error(w, r, http.StatusRequestEntityTooLarge, "request_too_large", "the query must not exceed 16 KiB")
		} else {
			response.Error(w, r, http.StatusBadRequest, "invalid_query", "the query could not be read")
		}
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var query scoreQuery
	if err := dec.Decode(&query); err != nil || query == nil || !errors.Is(dec.Decode(new(json.RawMessage)), io.EOF) {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "query must be one JSON object")
		return nil, false
	}
	for key := range query {
		if key != "period" && key != "filter" && key != "rules" {
			response.Error(w, r, http.StatusBadRequest, "invalid_query", "query contains an unknown field")
			return nil, false
		}
	}
	// A null as_of means the relative preset, so it gets the same request key as an omitted one.
	if period, ok := query["period"].(map[string]any); ok && period["kind"] == "preset" {
		if asOf, present := period["as_of"]; present && asOf == nil {
			delete(period, "as_of")
		}
	}
	return query, true
}

// withAsOf anchors named periods against current data without changing saved presets.
func (q scoreQuery) withAsOf(asOf time.Time) scoreQuery {
	period, ok := q["period"].(map[string]any)
	if !ok || period["kind"] != "preset" || period["as_of"] != nil {
		return q
	}
	out := make(scoreQuery, len(q))
	maps.Copy(out, q)
	anchored := make(map[string]any, len(period)+1)
	maps.Copy(anchored, period)
	anchored["as_of"] = asOf.UTC().Format(time.RFC3339Nano)
	out["period"] = anchored
	return out
}

func (q scoreQuery) withoutAsOf() scoreQuery {
	period, ok := q["period"].(map[string]any)
	if !ok || period["kind"] != "preset" {
		return q
	}
	delete(period, "as_of")
	return q
}

// sameQuery reports whether a stored preset body encodes to exactly want. Differences in key order
// or whitespace do not count; a number written differently only costs a redundant validation.
func sameQuery(stored, want json.RawMessage) bool {
	dec := json.NewDecoder(bytes.NewReader(stored))
	dec.UseNumber()
	var q scoreQuery
	if err := dec.Decode(&q); err != nil || q == nil || dec.More() {
		return false
	}
	return bytes.Equal(q.encode(), want)
}

func (q scoreQuery) encode() json.RawMessage {
	data, _ := json.Marshal(q) //nolint:errchkjson // Values came from json.Decoder, so encoding cannot fail.
	return data
}

func (s *Handler) validateQuery(w http.ResponseWriter, r *http.Request, installationID, userID int64, query json.RawMessage) bool {
	err := s.Scorer.Validate(r.Context(), installationID, userID, query)
	if err != nil {
		s.scoreError(w, r, err)
	}
	return err == nil
}
