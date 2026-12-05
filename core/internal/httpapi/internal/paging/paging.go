// Package paging parses page/per_page parameters and builds paged responses.
package paging

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
)

// ErrInvalid reports a malformed or out-of-range page or per_page.
var ErrInvalid = errors.New("invalid page")

const (
	defaultPerPage = 25
	maxPage        = 1_000_000
)

// Params is a validated one-based page request.
type Params struct{ Page, PerPage int }

// PageInfo describes one page of a list and its totals.
type PageInfo struct {
	Page       int64 `json:"page"`
	PerPage    int64 `json:"per_page"`
	TotalItems int64 `json:"total_items"`
	TotalPages int64 `json:"total_pages"`
}

// Page is a list page response.
type Page[T any] struct {
	Data []T      `json:"data"`
	Page PageInfo `json:"page"`
}

// Parse reads page and per_page from q; absent values default to 1 and 25.
func Parse(q url.Values) (Params, error) {
	p := Params{Page: 1, PerPage: defaultPerPage}
	if q.Has("page") {
		n, err := strconv.Atoi(q.Get("page"))
		if err != nil || n < 1 || n > maxPage {
			return Params{}, ErrInvalid
		}
		p.Page = n
	}
	if q.Has("per_page") {
		n, err := strconv.Atoi(q.Get("per_page"))
		if err != nil {
			return Params{}, ErrInvalid
		}
		switch n {
		case 10, 25, 50, 100:
			p.PerPage = n
		default:
			return Params{}, ErrInvalid
		}
	}
	return p, nil
}

// Offset is the number of rows before this page.
func (p Params) Offset() int { return (p.Page - 1) * p.PerPage }

// Info returns page metadata for total matching rows.
func Info(p Params, total int64) PageInfo {
	per := int64(p.PerPage)
	pages := int64(0)
	if total > 0 && per > 0 {
		pages = (total + per - 1) / per
	}
	return PageInfo{Page: int64(p.Page), PerPage: per, TotalItems: total, TotalPages: pages}
}

// New builds a page response; nil data becomes an empty list.
func New[T any](data []T, p Params, total int64) Page[T] {
	if data == nil {
		data = []T{}
	}
	return Page[T]{Data: data, Page: Info(p, total)}
}

// WriteError writes the shared invalid_page error.
func WriteError(w http.ResponseWriter, r *http.Request) {
	response.Error(w, r, http.StatusBadRequest, "invalid_page", "page must be ≥1 and per_page one of 10, 25, 50, 100")
}
