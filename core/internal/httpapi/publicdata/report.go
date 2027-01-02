package publicdata

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/clientip"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
)

const failedReportCooldown = 5 * time.Minute

// RequestReport queues a report built from public GitHub data. A queued or collecting report is
// returned as is, and a recent ready one is not rebuilt. New builds share one per-process limit,
// charged only by the request that admits the build.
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
	// A cheap answer without a lock; the decision is repeated under the lock below.
	if kind := h.replyFor(sub.Report); kind != replyBuild {
		h.writeReply(w, r, kind, sub.Report)
		return
	}
	source := clientip.Key(r, h.TrustForwardedIP)
	loginKey := strings.ToLower(r.PathValue("login"))
	var (
		existing, report *publicreports.Report
		kind             = replyBuild
		charged, limited bool
		retry            time.Duration
	)
	err := pgx.BeginFunc(r.Context(), h.Pool, func(tx pgx.Tx) error {
		current, err := publicreports.LockForRequest(r.Context(), tx, loginKey)
		switch {
		case err == nil:
			existing = h.visible(current)
		case !errors.Is(err, store.ErrNotFound):
			return err
		}
		if kind = h.replyFor(existing); kind != replyBuild {
			return nil
		}
		var allowed bool
		if allowed, retry = h.charge(source); !allowed {
			limited = true
			return nil
		}
		charged = true
		if err := publicreports.ClearExpiredData(r.Context(), tx, loginKey, h.Now().Add(-reportRetention)); err != nil {
			return err
		}
		queued, err := publicreports.Request(r.Context(), tx, loginKey, r.PathValue("login"))
		if err != nil {
			return err
		}
		report = &queued
		res, err := h.Jobs.InsertTx(r.Context(), tx, queue.CollectPublicReport{Login: loginKey}, nil)
		if err == nil && res.UniqueSkippedAsDuplicate {
			// An earlier build is still live and would not pick up a new request; keep the row as it was.
			return errBuildLive
		}
		return err
	})
	switch {
	case errors.Is(err, errBuildLive):
		h.refund(source)
		w.Header().Set("Retry-After", strconv.FormatInt(int64(liveBuildRetry.Seconds()), 10))
		response.Error(w, r, http.StatusTooManyRequests, "public_report_rate_limited", "an earlier report build is still finishing; try again shortly")
	case err != nil:
		if charged {
			h.refund(source)
		}
		response.InternalError(h.Log, w, r, err)
	case limited:
		seconds := max(int64(retry.Seconds())+1, 1)
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		response.Error(w, r, http.StatusTooManyRequests, "public_report_rate_limited", "too many report requests; try again later")
	case kind != replyBuild:
		h.writeReply(w, r, kind, existing)
	default:
		response.JSON(w, http.StatusAccepted, statusOf(*report))
	}
}

// errBuildLive rolls back a request whose job River skipped as a duplicate of a live build.
var errBuildLive = errors.New("public report build still live")

// liveBuildRetry is how long a visitor waits before asking again while an earlier build finishes.
const liveBuildRetry = time.Minute

// reply is the answer to a report request.
type reply int

const (
	replyBuild reply = iota
	replyInProgress
	replyFresh
	replyCoolingDown
)

// replyFor decides whether a visible report, or nil for none, needs a new build.
func (h *Handler) replyFor(rep *publicreports.Report) reply {
	switch {
	case rep == nil:
		return replyBuild
	case rep.Status == publicreports.StatusQueued || rep.Status == publicreports.StatusCollecting:
		return replyInProgress
	case rep.Status == publicreports.StatusReady && rep.FinishedAt != nil && rep.FinishedAt.After(h.Now().Add(-reportFreshFor)):
		return replyFresh
	case rep.Status == publicreports.StatusFailed && rep.FinishedAt != nil && rep.FinishedAt.After(h.Now().Add(-failedReportCooldown)):
		return replyCoolingDown
	}
	return replyBuild
}

// writeReply answers a request that starts no build.
func (h *Handler) writeReply(w http.ResponseWriter, r *http.Request, kind reply, rep *publicreports.Report) {
	switch kind {
	case replyInProgress:
		response.JSON(w, http.StatusAccepted, statusOf(*rep))
	case replyFresh:
		response.JSON(w, http.StatusOK, statusOf(*rep))
	default:
		retry := rep.FinishedAt.Add(failedReportCooldown).Sub(h.Now())
		seconds := max(int64(retry.Seconds())+1, 1)
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		response.Error(w, r, http.StatusTooManyRequests, "public_report_rate_limited", "report recently failed; try again later")
	}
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
