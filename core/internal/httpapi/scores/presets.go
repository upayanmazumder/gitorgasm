package scores

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	domain "github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/requestid"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

const maxPresetNameRunes = 80

// presetName trims the path value and accepts 1 to 80 printable characters.
func presetName(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := strings.TrimSpace(r.PathValue("name"))
	n := utf8.RuneCountInString(name)
	valid := utf8.ValidString(name) && n >= 1 && n <= maxPresetNameRunes &&
		strings.IndexFunc(name, func(c rune) bool { return !unicode.IsPrint(c) }) < 0
	if !valid {
		response.Error(w, r, http.StatusBadRequest, "invalid_name", "preset name must contain 1 to 80 printable characters")
	}
	return name, valid
}

func (s *Handler) ListPresets(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var presets []scores.ScoringPreset
	err := store.WithInstallation(r.Context(), s.Pool, u.Principal(), id, func(tx pgx.Tx) error {
		var err error
		presets, err = scores.ListScoringPresets(r.Context(), tx, id, u.UserID)
		return err
	})
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, map[string]any{"data": presets})
}

func (s *Handler) presetOwner(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) (int64, bool) {
	authorizer := domain.Authorizer{Pool: s.Pool, GitHub: s.GitHub, Keyring: s.Keyring, TokenRefreshSkew: s.TokenRefreshSkew, Now: s.Now}
	actor, err := authorizer.CheckOwner(r.Context(), u.UserID, u.SessionHash, r.PathValue("login"))
	if err != nil {
		if denied, ok := errors.AsType[*domain.AccessError](err); ok {
			if denied.RetryAfter > 0 || denied.Code == "github_rate_limited" {
				seconds := max(1, int((denied.RetryAfter+time.Second-1)/time.Second))
				w.Header().Set("Retry-After", strconv.Itoa(seconds))
			}
			response.Error(w, r, denied.Status, denied.Code, denied.Message)
		} else {
			response.InternalError(s.Log, w, r, errors.New("preset authorization failed"))
		}
		return 0, false
	}
	if !actor.CanManage {
		code := "not_owner"
		if actor.Reason != nil {
			code = *actor.Reason
		}
		response.Error(w, r, http.StatusForbidden, code, "current organization owner access is required")
		return 0, false
	}
	return actor.InstallationID, true
}

// presetValidationAnchor is a non-midnight UTC instant so calendar presets never collapse to start == end.
var presetValidationAnchor = time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)

func (s *Handler) validatePresetQuery(w http.ResponseWriter, r *http.Request, id, userID int64, stored scoreQuery) bool {
	anchored := stored.withAsOf(presetValidationAnchor)
	if _, err := resolvePeriod(anchored); err != nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "score query is invalid")
		return false
	}
	return s.validateQuery(w, r, id, userID, anchored.encode())
}

func (s *Handler) SavePreset(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := s.presetOwner(w, r, u)
	if !ok {
		return
	}
	name, ok := presetName(w, r)
	if !ok {
		return
	}
	decoded, ok := readScoreQuery(w, r)
	if !ok {
		return
	}
	stored := decoded.withoutAsOf()
	query := stored.encode()
	var unchanged json.RawMessage
	err := store.WithInstallation(r.Context(), s.Pool, u.Principal(), id, func(tx pgx.Tx) error {
		var err error
		unchanged, err = scores.GetScoringPresetQuery(r.Context(), tx, id, u.UserID, name)
		return err
	})
	if err != nil {
		s.scoreError(w, r, err)
		return
	}
	// Validation needs an anchor for named periods; a fixed non-midnight instant avoids UTC midnight flakes.
	if (stored["rules"] != nil || unchanged == nil || !sameQuery(unchanged, query)) &&
		!s.validatePresetQuery(w, r, id, u.UserID, stored) {
		return
	}
	preset, ok := s.mutatePreset(w, r, u, id, "saved", func(tx pgx.Tx) (scores.ScoringPreset, int64, error) {
		return scores.UpsertScoringPreset(r.Context(), tx, id, u.UserID, name, query)
	})
	if ok {
		response.JSON(w, http.StatusOK, preset)
	}
}

func (s *Handler) DeletePreset(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := s.presetOwner(w, r, u)
	if !ok {
		return
	}
	name, ok := presetName(w, r)
	if !ok {
		return
	}
	_, ok = s.mutatePreset(w, r, u, id, "deleted", func(tx pgx.Tx) (scores.ScoringPreset, int64, error) {
		return scores.ScoringPreset{}, 0, scores.DeleteScoringPreset(r.Context(), tx, id, u.UserID, name)
	})
	if ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Handler) ActivatePreset(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := s.presetOwner(w, r, u)
	if !ok {
		return
	}
	name, ok := presetName(w, r)
	if !ok {
		return
	}
	var query json.RawMessage
	err := store.WithInstallation(r.Context(), s.Pool, u.Principal(), id, func(tx pgx.Tx) error {
		var err error
		query, err = scores.GetScoringPresetQuery(r.Context(), tx, id, u.UserID, name)
		return err
	})
	if err != nil {
		s.presetError(w, r, err)
		return
	}
	if query == nil {
		s.presetError(w, r, scores.ErrPresetNotFound)
		return
	}
	var decoded scoreQuery
	if err := json.Unmarshal(query, &decoded); err != nil || decoded == nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "score query is invalid")
		return
	}
	if !s.validatePresetQuery(w, r, id, u.UserID, decoded) {
		return
	}
	preset, ok := s.mutatePreset(w, r, u, id, "activated", func(tx pgx.Tx) (scores.ScoringPreset, int64, error) {
		return scores.ActivateScoringPreset(r.Context(), tx, id, u.UserID, name)
	})
	if ok {
		response.JSON(w, http.StatusOK, preset)
	}
}

func (s *Handler) mutatePreset(w http.ResponseWriter, r *http.Request, u *identity.SessionUser, id int64, action string,
	mutate func(pgx.Tx) (scores.ScoringPreset, int64, error)) (scores.ScoringPreset, bool) {
	var preset scores.ScoringPreset
	err := store.WithInstallation(r.Context(), s.Pool, u.Principal(), id, func(tx pgx.Tx) error {
		var generation int64
		var err error
		preset, generation, err = mutate(tx)
		if err != nil {
			return err
		}
		if generation > 0 {
			if s.Jobs == nil {
				return errors.New("scoring jobs are not configured")
			}
			if _, err := s.Jobs.InsertTx(r.Context(), tx, queue.ScoreOrganization{InstallationID: id, Generation: generation}, nil); err != nil {
				return err
			}
		}
		return audit.Audit(r.Context(), tx, audit.AuditEvent{
			ActorUserID: &u.UserID, InstallationID: &id, Action: "organization.scoring_preset_" + action,
			Target: "installation:" + strconv.FormatInt(id, 10), RequestID: requestid.From(r.Context()),
			Metadata: map[string]any{"installation_id": id, "generation": generation},
		})
	})
	if err != nil {
		s.presetError(w, r, err)
	}
	return preset, err == nil
}

func (s *Handler) presetError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, scores.ErrPresetNotFound):
		response.Error(w, r, http.StatusNotFound, "preset_not_found", "preset not found")
	case errors.Is(err, scores.ErrPresetActive):
		response.Error(w, r, http.StatusConflict, "preset_active", "activate another preset before deleting this preset")
	default:
		s.scoreError(w, r, err)
	}
}
