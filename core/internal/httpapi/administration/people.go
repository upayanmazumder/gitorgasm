package administration

import (
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
)

func mirrorPage(w http.ResponseWriter, r *http.Request, actor, installationID int64, resource, filter string) (cursor, int64, int, bool) {
	c := cursorScope(r, actor, resource, strconv.FormatInt(installationID, 10)+":"+filter)
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			response.Error(w, r, http.StatusBadRequest, "invalid_query", "limit must be between 1 and 100")
			return c, 0, 0, false
		}
		limit = parsed
	}
	var after int64
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		var ok bool
		c, ok = decodeCursor(raw, c)
		if !ok {
			response.Error(w, r, http.StatusBadRequest, "invalid_cursor", "the cursor does not match this directory request")
			return c, 0, 0, false
		}
		after, _ = strconv.ParseInt(c.ID, 10, 64)
	}
	return c, after, limit, true
}

func (h *Handler) Members(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r, "role", "cursor", "limit") {
		return
	}
	role := r.URL.Query().Get("role")
	if role == "" {
		role = "all"
	}
	if role != "all" && role != "member" && role != "admin" {
		response.Error(w, r, http.StatusBadRequest, "invalid_role", "role must be all, member or admin")
		return
	}
	access := h.readOwner(w, r, u)
	if access == nil {
		return
	}
	c, after, limit, ok := mirrorPage(w, r, u.UserID, access.InstallationID, "mirrored_members", role)
	if !ok {
		return
	}
	var data []people.Member
	var state people.SyncState
	err := store.WithInstallation(r.Context(), h.Pool, u.UserID, access.InstallationID, func(tx pgx.Tx) error {
		var err error
		data, err = people.ListMembers(r.Context(), tx, u.UserID, access.InstallationID, role, after, limit+1)
		if err != nil {
			return err
		}
		state, err = people.State(r.Context(), tx, u.UserID, access.InstallationID)
		return err
	})
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	var next *string
	if len(data) > limit {
		data = data[:limit]
		c.ID = strconv.FormatInt(data[len(data)-1].ID, 10)
		next = encodeCursor(c)
	}
	response.JSON(w, http.StatusOK, struct {
		Data       []people.Member  `json:"data"`
		NextCursor *string          `json:"next_cursor"`
		State      people.SyncState `json:"state"`
	}{data, next, state})
}

func (h *Handler) Invitations(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r, "cursor", "limit") {
		return
	}
	access := h.readOwner(w, r, u)
	if access == nil {
		return
	}
	c, after, limit, ok := mirrorPage(w, r, u.UserID, access.InstallationID, "invitations", "")
	if !ok {
		return
	}
	var data []people.Invitation
	var state people.SyncState
	err := store.WithInstallation(r.Context(), h.Pool, u.UserID, access.InstallationID, func(tx pgx.Tx) error {
		var err error
		data, err = people.ListInvitations(r.Context(), tx, u.UserID, access.InstallationID, after, limit+1)
		if err != nil {
			return err
		}
		state, err = people.State(r.Context(), tx, u.UserID, access.InstallationID)
		return err
	})
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	var next *string
	if len(data) > limit {
		data = data[:limit]
		c.ID = strconv.FormatInt(data[len(data)-1].ID, 10)
		next = encodeCursor(c)
	}
	response.JSON(w, http.StatusOK, struct {
		Data       []people.Invitation `json:"data"`
		NextCursor *string             `json:"next_cursor"`
		State      people.SyncState    `json:"state"`
	}{data, next, state})
}
