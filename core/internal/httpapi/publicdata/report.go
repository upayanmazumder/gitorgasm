package publicdata

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/clientip"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
)

// RequestReport queues a report built from public GitHub data. A queued or collecting report is
// returned as is, and a recent ready one is not rebuilt. New builds share one per-process limit.
func (h *Handler) RequestReport(w http.ResponseWriter, r *http.Request) {
	sub, ok := h.resolve(w, r)
	if !ok {
		return
	}
	if sub.Source == sourceInstallation {
		response.Error(w, r, http.StatusConflict, "organization_installed", "Gitorgasm is installed on this organization; its public data needs no report")
		return
	}
	if !h.ReportsEnabled {
		response.Error(w, r, http.StatusServiceUnavailable, "public_reports_disabled", "public reports are not available on this deployment")
		return
	}
	if sub.Source == sourceReport {
		switch rep := sub.Report; {
		case rep.Status == publicreports.StatusQueued || rep.Status == publicreports.StatusCollecting:
			response.JSON(w, http.StatusAccepted, statusOf(*rep))
			return
		case rep.Status == publicreports.StatusReady && rep.FinishedAt != nil && rep.FinishedAt.After(h.Now().Add(-reportFreshFor)):
			response.JSON(w, http.StatusOK, statusOf(*rep))
			return
		}
	}
	source := clientip.Key(r, h.TrustCloudflareIP)
	allowed, retry := h.Sources.Allow(source)
	if allowed {
		if allowed, retry = h.Limiter.Allow(globalKey); !allowed {
			h.Sources.Refund(source)
		}
	}
	if !allowed {
		seconds := max(int64(retry.Seconds())+1, 1)
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		response.Error(w, r, http.StatusTooManyRequests, "public_report_rate_limited", "too many report requests; try again later")
		return
	}
	loginKey := strings.ToLower(r.PathValue("login"))
	var report publicreports.Report
	err := pgx.BeginFunc(r.Context(), h.Pool, func(tx pgx.Tx) error {
		var err error
		if report, err = publicreports.Request(r.Context(), tx, loginKey, r.PathValue("login")); err != nil {
			return err
		}
		_, err = h.Jobs.InsertTx(r.Context(), tx, queue.CollectPublicReport{Login: loginKey}, nil)
		return err
	})
	if err != nil {
		h.Limiter.Refund(globalKey)
		h.Sources.Refund(source)
		response.InternalError(h.Log, w, r, err)
		return
	}
	response.JSON(w, http.StatusAccepted, statusOf(report))
}
