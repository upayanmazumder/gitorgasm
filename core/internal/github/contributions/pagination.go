package contributions

import (
	"context"
	"net/http"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
)

// contributionPages rejects null or cyclic pages; visit may stop before the next page.
func contributionPages[T any](ctx context.Context, api API, path, operation string, visit func(page []T, next string) (stop bool, err error)) error {
	seen := make(map[string]struct{})
	for path != "" {
		if _, ok := seen[path]; ok {
			return &github.APIError{Operation: operation, Status: http.StatusOK, Kind: github.KindInvalid, Message: "pagination loop", Err: github.ErrInvalidLink}
		}
		seen[path] = struct{}{}
		var page []T
		next, err := api.GetPage(ctx, path, operation, &page)
		if err != nil {
			return err
		}
		if page == nil {
			return &github.APIError{Operation: operation, Status: http.StatusOK, Kind: github.KindInvalid, Message: "null page", Err: github.ErrNullPage, Malformed: true}
		}
		stop, err := visit(page, next)
		if err != nil || stop {
			return err
		}
		path = next
	}
	return nil
}

func contributionParentPages[T any](ctx context.Context, api API, path, operation string, saved []T, savedNext string, visit func([]T, string) (bool, error)) error {
	if saved != nil {
		stop, err := visit(saved, savedNext)
		if err != nil || stop {
			return err
		}
		path = savedNext
	}
	return contributionPages(ctx, api, path, operation, visit)
}
