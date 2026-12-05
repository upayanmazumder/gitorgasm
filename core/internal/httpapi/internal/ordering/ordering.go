// Package ordering parses sort, order and enum filter query parameters.
package ordering

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
)

// Sort is a validated sort key and direction.
type Sort struct {
	Key        string
	Descending bool
}

// Direction returns the order query value for s.
func (s Sort) Direction() string {
	if s.Descending {
		return "desc"
	}
	return "asc"
}

// ParseSort reads sort and order from q. Absent sort selects fallback; absent order
// selects ascending when ascendingFirst reports true for the key, otherwise descending.
// A bad value writes 400 invalid_sort and reports false.
func ParseSort(w http.ResponseWriter, r *http.Request, q url.Values, keys []string, fallback string, ascendingFirst func(key string) bool) (Sort, bool) {
	s := Sort{Key: fallback}
	if q.Has("sort") {
		s.Key = q.Get("sort")
	}
	if !slices.Contains(keys, s.Key) {
		response.Error(w, r, http.StatusBadRequest, "invalid_sort", "sort is not supported")
		return Sort{}, false
	}
	switch {
	case !q.Has("order"):
		s.Descending = !ascendingFirst(s.Key)
	case q.Get("order") == "asc":
	case q.Get("order") == "desc":
		s.Descending = true
	default:
		response.Error(w, r, http.StatusBadRequest, "invalid_sort", "order must be asc or desc")
		return Sort{}, false
	}
	return s, true
}

// Choice reads an enum filter from q. Absent selects fallback; a value outside allowed
// writes 400 invalid_filter and reports false.
func Choice(w http.ResponseWriter, r *http.Request, q url.Values, name string, allowed []string, fallback string) (string, bool) {
	if !q.Has(name) {
		return fallback, true
	}
	v := q.Get(name)
	if !slices.Contains(allowed, v) {
		response.Error(w, r, http.StatusBadRequest, "invalid_filter", name+" is not supported")
		return "", false
	}
	return v, true
}
