package integration_test

import (
	"net/http"
	"strings"
)

// pageInfo mirrors the PageInfo schema.
type pageInfo struct {
	Page       int64 `json:"page"`
	PerPage    int64 `json:"per_page"`
	TotalItems int64 `json:"total_items"`
	TotalPages int64 `json:"total_pages"`
}

// assertInvalidPages checks that unsupported page parameters return 400 invalid_page.
func assertInvalidPages(h *harness, path, session string) {
	h.t.Helper()
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	for _, query := range []string{"per_page=7", "page=0", "page=x", "page=1000001"} {
		rec := h.doInvalid(http.MethodGet, path+sep+query, session, nil, nil)
		if rec.Code != http.StatusBadRequest || decode[adminError](h.t, rec).Error.Code != "invalid_page" {
			h.t.Fatalf("%s%s%s = %d %s", path, sep, query, rec.Code, rec.Body)
		}
	}
}

// assertNotModified checks that revalidating an unchanged GET returns an empty 304.
func assertNotModified(h *harness, path, session string) {
	h.t.Helper()
	first := h.do(http.MethodGet, path, session, nil, nil)
	etag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || !strings.HasPrefix(etag, `W/"`) || first.Header().Get("Cache-Control") != "private, no-cache" {
		h.t.Fatalf("%s cache headers = %d %v", path, first.Code, first.Header())
	}
	again := h.do(http.MethodGet, path, session, nil, map[string]string{"If-None-Match": `"other", ` + etag})
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 || again.Header().Get("ETag") != etag {
		h.t.Fatalf("%s revalidation = %d %q", path, again.Code, again.Body)
	}
	changed := h.do(http.MethodGet, path, session, nil, map[string]string{"If-None-Match": `W/"stale"`})
	if changed.Code != http.StatusOK || changed.Body.Len() == 0 {
		h.t.Fatalf("%s stale validator = %d", path, changed.Code)
	}
}
