package administration

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/jackc/pgx/v5"

	domain "github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

const maxRequestBody = 16 << 10

var errTeamNotFound = errors.New("target team not found")

func decodeSubmit(w http.ResponseWriter, r *http.Request) (domain.Request, string, bool) {
	keys := r.Header.Values("Idempotency-Key")
	key, valid := domain.ParseIdempotencyKey(r.Header.Get("Idempotency-Key"))
	if len(keys) != 1 || !valid {
		response.Error(w, r, http.StatusBadRequest, "invalid_idempotency_key", "send one UUID Idempotency-Key header")
		return domain.Request{}, "", false
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		response.Error(w, r, http.StatusUnsupportedMediaType, "invalid_request", "the request must use application/json")
		return domain.Request{}, "", false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			response.Error(w, r, http.StatusRequestEntityTooLarge, "request_too_large", "administration requests must not exceed 16 KiB")
		} else {
			response.Error(w, r, http.StatusBadRequest, "invalid_request", "the request body could not be read")
		}
		return domain.Request{}, "", false
	}
	input, err := domain.ParseRequest(body)
	if err != nil {
		if invalid, ok := errors.AsType[*domain.InputError](err); ok {
			response.Error(w, r, http.StatusBadRequest, invalid.Code, invalid.Message)
		} else {
			response.Error(w, r, http.StatusBadRequest, "invalid_request", "invalid administration request")
		}
		return domain.Request{}, "", false
	}
	return input, key, true
}

func (h *Handler) probeTeam(w http.ResponseWriter, r *http.Request, u *identity.SessionUser, access *domain.Access, key string, input domain.Request) (error, bool) {
	var teamError error
	if input.Kind == domain.KindTeamMembership {
		var exists bool
		err := store.WithInstallation(r.Context(), h.Pool, u.UserID, access.InstallationID, func(tx pgx.Tx) error {
			var err error
			exists, err = adminstore.HasIdempotencyKey(r.Context(), tx, u.UserID, access.InstallationID, key)
			return err
		})
		if err != nil {
			response.InternalError(h.Log, w, r, errors.New("administration idempotency lookup failed"))
			return nil, false //nolint:nilerr // the failure is already written as the response
		}
		if !exists {
			_, teamError = h.GitHub.OrganizationTeam(r.Context(), access.Token, access.Organization, input.TeamSlug)
			if github.IsKind(teamError, github.KindNotFound) {
				teamError = errTeamNotFound
			}
		}
	}
	return teamError, true
}

func targetInputs(targets []domain.Target) []adminstore.TargetInput {
	inputs := make([]adminstore.TargetInput, len(targets))
	for i, target := range targets {
		inputs[i] = adminstore.TargetInput{Kind: target.Kind, Ref: target.Ref}
		if target.Kind == "login" {
			login := target.Login
			inputs[i].Login = &login
		}
	}
	return inputs
}

func payloadJSON(payload *domain.TeamPayload) (json.RawMessage, error) {
	if payload == nil {
		return json.RawMessage(`{}`), nil
	}
	return json.Marshal(payload)
}
