package httpapi

import (
	"net/http"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
)

// unrouted renders the mux's own 404 and 405 answers in the shared error envelope.
func unrouted(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		probe := &statusProbe{header: http.Header{}}
		h.ServeHTTP(probe, r)
		switch probe.status {
		case http.StatusMethodNotAllowed:
			if allow := probe.header.Get("Allow"); allow != "" {
				w.Header().Set("Allow", allow)
			}
			response.Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "this method is not allowed for this path")
		default:
			response.Error(w, r, http.StatusNotFound, "not_found", "no route matches this path")
		}
	})
}

// statusProbe records the status and headers of the mux's fallback handler and drops its text body.
type statusProbe struct {
	header http.Header
	status int
}

func (p *statusProbe) Header() http.Header { return p.header }

func (p *statusProbe) Write(b []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	return len(b), nil
}

func (p *statusProbe) WriteHeader(status int) {
	if p.status == 0 {
		p.status = status
	}
}
