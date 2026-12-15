package publicdata

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/clientip"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
)

const failedReportCooldown = 5 * time.Minute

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
		case rep.Status == publicreports.StatusFailed && rep.FinishedAt != nil && rep.FinishedAt.After(h.Now().Add(-failedReportCooldown)):
			retry := rep.FinishedAt.Add(failedReportCooldown).Sub(h.Now())
			seconds := max(int64(retry.Seconds())+1, 1)
			w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
			response.Error(w, r, http.StatusTooManyRequests, "public_report_rate_limited", "report recently failed; try again later")
			return
		}
	}
	source := clientip.Key(r, h.TrustForwardedIP)
	if allowed, retry := h.charge(source); !allowed {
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
		h.refund(source)
		response.InternalError(h.Log, w, r, err)
		return
	}
	response.JSON(w, http.StatusAccepted, statusOf(report))
}

// charge spends one global report and, when the visitor is known, one report of that visitor.
// Global quota is checked first so spoofed sources cannot allocate per-source state after exhaustion.
func (h *Handler) charge(source string) (bool, time.Duration) {
	if ok, retry := h.Limiter.Allow(globalKey); !ok {
		return false, retry
	}
	if source != "" {
		if ok, retry := h.Sources.Allow(source); !ok {
			h.Limiter.Refund(globalKey)
			return false, retry
		}
	}
	return true, 0
}

// refund returns the charge of a request that queued no report.
func (h *Handler) refund(source string) {
	h.Limiter.Refund(globalKey)
	if source != "" {
		h.Sources.Refund(source)
	}
}
