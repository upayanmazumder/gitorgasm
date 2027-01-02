package administration

import (
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/jackc/pgx/v5"

	domain "github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/requestid"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

func noOperationBody(w http.ResponseWriter, r *http.Request) bool {
	if !validateQuery(w, r) {
		return false
	}
	if r.Body != nil {
		var b [1]byte
		n, err := io.ReadFull(r.Body, b[:])
		if n != 0 || !errors.Is(err, io.EOF) {
			response.Error(w, r, http.StatusBadRequest, "invalid_request", "this operation does not accept a request body")
			return false
		}
	}
	if !operationIDPattern.MatchString(r.PathValue("id")) {
		response.Error(w, r, http.StatusNotFound, "operation_not_found", "operation not found")
		return false
	}
	return true
}

func (h *Handler) ExecutePlan(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !noOperationBody(w, r) {
		return
	}
	key, valid := domain.ParseIdempotencyKey(r.Header.Get("Idempotency-Key"))
	if len(r.Header.Values("Idempotency-Key")) != 1 || !valid {
		response.Error(w, r, http.StatusBadRequest, "invalid_idempotency_key", "send one UUID Idempotency-Key header")
		return
	}
	access := h.authorize(w, r, u, true)
	if access == nil {
		return
	}
	var operation adminstore.Operation
	err := store.WithInstallation(r.Context(), h.Pool, u.Principal(), access.InstallationID, func(tx pgx.Tx) error {
		var created bool
		var err error
		operation, created, err = adminstore.ConfirmPlan(r.Context(), tx, adminstore.Confirmation{
			ID: secure.RandomToken(), PlanID: r.PathValue("id"), InstallationID: access.InstallationID,
			AccountID: access.AccountID, ActorUserID: u.UserID, SessionHash: u.SessionHash, IdempotencyKey: key,
		})
		if err != nil {
			return err
		}
		if !created {
			operation, err = adminstore.GetOperation(r.Context(), tx, u.UserID, access.InstallationID, operation.ID)
			return err
		}
		job, err := h.Jobs.InsertTx(r.Context(), tx, queue.AdministerOrganization{OperationID: operation.ID, InstallationID: access.InstallationID}, nil)
		if err != nil {
			return err
		}
		if err := adminstore.SetJobID(r.Context(), tx, operation.ID, u.UserID, job.Job.ID); err != nil {
			return err
		}
		return audit.Audit(r.Context(), tx, audit.AuditEvent{
			ActorUserID: &u.UserID, InstallationID: &access.InstallationID, Action: "organization.administration_confirmed",
			Target: "administration_operation:" + operation.ID, RequestID: requestid.From(r.Context()),
			Metadata: map[string]any{"plan_id": r.PathValue("id"), "kind": operation.Kind, "target_count": operation.TargetCount},
		})
	})
	if err != nil {
		h.transitionError(w, r, err)
		return
	}
	status := http.StatusAccepted
	if operation.Status == "ready" || operation.Status == "completed" || operation.Status == "interrupted" {
		status = http.StatusOK
	}
	w.Header().Set("Location", "/v2/organizations/"+url.PathEscape(access.Organization)+"/administration/operations/"+operation.ID)
	response.JSON(w, status, operationResponse{operation})
}

func (h *Handler) CancelOperation(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !noOperationBody(w, r) {
		return
	}
	access := h.authorize(w, r, u, true)
	if access == nil {
		return
	}
	var operation adminstore.Operation
	err := store.WithInstallation(r.Context(), h.Pool, u.Principal(), access.InstallationID, func(tx pgx.Tx) error {
		var err error
		operation, err = adminstore.CancelOperation(r.Context(), tx, u.UserID, access.InstallationID, r.PathValue("id"), requestid.From(r.Context()))
		return err
	})
	if err != nil {
		h.transitionError(w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, operationResponse{operation})
}

func (h *Handler) transitionError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		response.Error(w, r, http.StatusNotFound, "operation_not_found", "operation not found")
	case errors.Is(err, adminstore.ErrPlanNotReady):
		response.Error(w, r, http.StatusConflict, "plan_not_ready", "the plan is not ready for execution")
	case errors.Is(err, adminstore.ErrPlanExpired):
		response.Error(w, r, http.StatusConflict, "plan_expired", "the plan has expired; create a new plan")
	case errors.Is(err, adminstore.ErrIdempotencyConflict):
		response.Error(w, r, http.StatusConflict, "idempotency_conflict", "this idempotency key was already used for a different request")
	case errors.Is(err, adminstore.ErrOperationLimit):
		w.Header().Set("Retry-After", "60")
		response.Error(w, r, http.StatusTooManyRequests, "too_many_operations", "too many administration operations are still queued or running; wait for one to finish")
	default:
		response.InternalError(h.Log, w, r, errors.New("administration transition transaction failed"))
	}
}
