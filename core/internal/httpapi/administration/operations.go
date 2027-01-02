package administration

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/requestid"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

type operationResponse struct {
	Data adminstore.Operation `json:"data"`
}

func (h *Handler) Submit(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r) {
		return
	}
	input, key, ok := decodeSubmit(w, r)
	if !ok {
		return
	}
	access := h.authorize(w, r, u, true)
	if access == nil {
		return
	}
	teamError, ok := h.probeTeam(w, r, u, access, key, input)
	if !ok {
		return
	}
	targets := targetInputs(input.Targets)
	payload, err := payloadJSON(input.Payload)
	if err != nil {
		response.InternalError(h.Log, w, r, errors.New("administration payload encoding failed"))
		return
	}
	var operation adminstore.Operation
	err = store.WithInstallation(r.Context(), h.Pool, u.Principal(), access.InstallationID, func(tx pgx.Tx) error {
		var created bool
		var err error
		operation, created, err = adminstore.InsertOperation(r.Context(), tx, adminstore.NewOperation{
			ID: secure.RandomToken(), InstallationID: access.InstallationID, AccountID: access.AccountID,
			ActorUserID: u.UserID, SessionHash: u.SessionHash, IdempotencyKey: key, Fingerprint: input.Fingerprint(),
			Kind: input.Kind, Mode: input.Mode, TeamSlug: input.TeamSlug, Role: input.Role,
			Payload: payload, Targets: targets,
		})
		if err != nil {
			return err
		}
		if !created {
			operation, err = adminstore.GetOperation(r.Context(), tx, u.UserID, access.InstallationID, operation.ID)
			return err
		}
		if teamError != nil {
			return teamError
		}
		job, err := h.Jobs.InsertTx(r.Context(), tx, queue.AdministerOrganization{OperationID: operation.ID, InstallationID: access.InstallationID}, nil)
		if err != nil {
			return err
		}
		if err := adminstore.SetJobID(r.Context(), tx, operation.ID, u.UserID, job.Job.ID); err != nil {
			return err
		}
		return audit.Audit(r.Context(), tx, audit.AuditEvent{
			ActorUserID: &u.UserID, InstallationID: &access.InstallationID, Action: "organization.administration_requested",
			Target: "administration_operation:" + operation.ID, RequestID: requestid.From(r.Context()),
			Metadata: map[string]any{"kind": input.Kind, "mode": input.Mode, "target_count": len(input.Targets), "installation_id": access.InstallationID},
		})
	})
	if err != nil {
		switch {
		case errors.Is(err, adminstore.ErrIdempotencyConflict):
			response.Error(w, r, http.StatusConflict, "idempotency_conflict", "this idempotency key was already used for a different request")
		case errors.Is(err, adminstore.ErrOperationLimit):
			w.Header().Set("Retry-After", "60")
			response.Error(w, r, http.StatusTooManyRequests, "too_many_operations", "too many administration operations are still queued or running; wait for one to finish")
		case errors.Is(err, errTeamNotFound):
			response.Error(w, r, http.StatusUnprocessableEntity, "team_not_found", "the selected team is no longer available")
		case errors.Is(err, store.ErrNotFound):
			response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		default:
			var upstream *github.APIError
			if errors.Is(err, teamError) || errors.As(err, &upstream) {
				h.githubError(w, r, err)
			} else {
				response.InternalError(h.Log, w, r, errors.New("administration enqueue transaction failed"))
			}
		}
		return
	}
	status := http.StatusAccepted
	if operation.Status == "ready" || operation.Status == "completed" || operation.Status == "interrupted" {
		status = http.StatusOK
	}
	w.Header().Set("Location", "/v2/organizations/"+url.PathEscape(access.Organization)+"/administration/operations/"+operation.ID)
	response.JSON(w, status, operationResponse{operation})
}

func (h *Handler) GetOperation(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r) {
		return
	}
	id := r.PathValue("id")
	if !operationIDPattern.MatchString(id) {
		response.Error(w, r, http.StatusNotFound, "operation_not_found", "operation not found")
		return
	}
	access := h.authorize(w, r, u, true)
	if access == nil {
		return
	}
	var operation adminstore.Operation
	err := store.WithInstallation(r.Context(), h.Pool, u.Principal(), access.InstallationID, func(tx pgx.Tx) error {
		var err error
		operation, err = adminstore.GetOperation(r.Context(), tx, u.UserID, access.InstallationID, id)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "operation_not_found", "operation not found")
		return
	}
	if err != nil {
		response.InternalError(h.Log, w, r, errors.New("administration receipt lookup failed"))
		return
	}
	response.JSON(w, http.StatusOK, operationResponse{operation})
}

func (h *Handler) ListOperations(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r, "page", "per_page") {
		return
	}
	page, err := paging.Parse(r.URL.Query())
	if err != nil {
		paging.WriteError(w, r)
		return
	}
	access := h.authorize(w, r, u, true)
	if access == nil {
		return
	}
	var operations []adminstore.OperationSummary
	var total int64
	err = store.WithInstallationReadOnly(r.Context(), h.Pool, u.Principal(), access.InstallationID, func(tx pgx.Tx) error {
		var err error
		operations, total, err = adminstore.ListOperations(r.Context(), tx, u.UserID, access.InstallationID, page.Offset(), page.PerPage)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		return
	}
	if err != nil {
		response.InternalError(h.Log, w, r, errors.New("administration history lookup failed"))
		return
	}
	response.JSON(w, http.StatusOK, paging.New(operations, page, total))
}
