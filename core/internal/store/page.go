package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// MaxPageLimit bounds every paged store query.
const MaxPageLimit = 100

// ErrInvalidPage reports an offset or limit outside the supported bounds.
var ErrInvalidPage = errors.New("invalid page bounds")

// QueryPage runs a page query and returns its rows and the total matching rows.
// The SQL must take OFFSET and LIMIT as its final two arguments and select
// count(*) OVER () as a column that scan returns as the total. A page past the
// end re-reads the first row so the total stays exact.
func QueryPage[T any](ctx context.Context, q DBTX, sql string, offset, limit int,
	scan func(pgx.CollectableRow) (T, int64, error), args ...any,
) ([]T, int64, error) {
	if offset < 0 || limit < 1 || limit > MaxPageLimit {
		return nil, 0, ErrInvalidPage
	}
	var total int64
	collect := func(off, lim int) ([]T, error) {
		rows, err := q.Query(ctx, sql, append(args, off, lim)...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (T, error) {
			v, n, err := scan(r)
			total = n
			return v, err
		})
	}
	items, err := collect(offset, limit)
	if err != nil {
		return nil, 0, err
	}
	if len(items) == 0 && offset > 0 {
		if _, err := collect(0, 1); err != nil {
			return nil, 0, err
		}
	}
	return items, total, nil
}

// FetchPage validates page bounds and runs fetch for a generated paged query, returning
// its rows and the total matching rows. fetch takes (offset, limit) and returns the page
// with the count(*) OVER () total. A page past the end re-reads the first row so the
// total stays exact, as QueryPage does.
func FetchPage[T any](offset, limit int, fetch func(offset, limit int64) ([]T, int64, error)) ([]T, int64, error) {
	if offset < 0 || limit < 1 || limit > MaxPageLimit {
		return nil, 0, ErrInvalidPage
	}
	items, total, err := fetch(int64(offset), int64(limit))
	if err != nil {
		return nil, 0, err
	}
	if len(items) == 0 && offset > 0 {
		if _, total, err = fetch(0, 1); err != nil {
			return nil, 0, err
		}
	}
	return items, total, nil
}
