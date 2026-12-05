package response

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

// ETag returns the first 16 hex characters of the SHA-256 of b.
func ETag(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// CachedJSON writes a 200 JSON body whose ETag is a hash of the encoded body,
// or 304 when the client already holds it.
func CachedJSON(w http.ResponseWriter, r *http.Request, v any) error {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		return err
	}
	if Cacheable(w, r, ETag(buf.Bytes())) {
		return nil
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
	return nil
}

// Cacheable marks a per-user response as revalidatable with a weak ETag and
// writes 304 Not Modified when If-None-Match already matches it. It returns
// true when the response is complete.
func Cacheable(w http.ResponseWriter, r *http.Request, etag string) bool {
	tag := `W/"` + etag + `"`
	h := w.Header()
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", tag)
	h.Add("Vary", "Cookie")
	if !NotModified(r, etag) {
		return false
	}
	w.WriteHeader(http.StatusNotModified)
	return true
}

// NotModified reports whether If-None-Match weakly matches etag.
func NotModified(r *http.Request, etag string) bool {
	opaque := `"` + etag + `"`
	headers := r.Header.Values("If-None-Match")
	for _, header := range headers {
		for candidate := range strings.SplitSeq(header, ",") {
			candidate = strings.TrimSpace(candidate)
			if candidate == "*" || strings.TrimPrefix(candidate, "W/") == opaque {
				return true
			}
		}
	}
	return false
}
