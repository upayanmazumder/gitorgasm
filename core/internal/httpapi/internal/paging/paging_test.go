package paging_test

import (
	"net/url"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		query   string
		want    paging.Params
		invalid bool
	}{
		{"", paging.Params{Page: 1, PerPage: 25}, false},
		{"page=3&per_page=100", paging.Params{Page: 3, PerPage: 100}, false},
		{"per_page=10", paging.Params{Page: 1, PerPage: 10}, false},
		{"page=1000000", paging.Params{Page: 1_000_000, PerPage: 25}, false},
		{"page=0", paging.Params{}, true},
		{"page=1000001", paging.Params{}, true},
		{"page=-1", paging.Params{}, true},
		{"page=", paging.Params{}, true},
		{"page=x", paging.Params{}, true},
		{"per_page=7", paging.Params{}, true},
		{"per_page=", paging.Params{}, true},
		{"per_page=101", paging.Params{}, true},
	} {
		q, err := url.ParseQuery(tc.query)
		if err != nil {
			t.Fatal(err)
		}
		got, err := paging.Parse(q)
		if tc.invalid != (err != nil) || (!tc.invalid && got != tc.want) {
			t.Errorf("Parse(%q) = %+v, %v; want %+v invalid=%v", tc.query, got, err, tc.want, tc.invalid)
		}
	}
}

func TestInfoAndOffset(t *testing.T) {
	p := paging.Params{Page: 3, PerPage: 10}
	if p.Offset() != 20 {
		t.Fatalf("Offset = %d", p.Offset())
	}
	for _, tc := range []struct{ total, pages int64 }{{0, 0}, {1, 1}, {10, 1}, {11, 2}, {100, 10}} {
		if got := paging.Info(p, tc.total); got.TotalPages != tc.pages || got.TotalItems != tc.total || got.Page != 3 || got.PerPage != 10 {
			t.Errorf("Info(total=%d) = %+v", tc.total, got)
		}
	}
	if page := paging.New[int](nil, p, 0); page.Data == nil {
		t.Fatal("nil data must become an empty list")
	}
}
