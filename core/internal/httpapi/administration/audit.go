package administration

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

var auditActionPattern = regexp.MustCompile(`^[a-z][a-z_]*(\.[a-z][a-z_]*)+$`)

type auditCursor struct {
	Actor          int64     `json:"actor"`
	InstallationID int64     `json:"installation_id"`
	Action         string    `json:"action"`
	OccurredAt     time.Time `json:"occurred_at"`
	ID             int64     `json:"id"`
}

func (h *Handler) Audit(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r, "cursor", "action", "limit") {
		return
	}
	action := r.URL.Query().Get("action")
	if len(action) > 100 || (action != "" && !auditActionPattern.MatchString(action)) {
		response.Error(w, r, http.StatusBadRequest, "invalid_action", "invalid audit action")
		return
	}
	limit := 50
	if raw, present := r.URL.Query()["limit"]; present {
		n, err := strconv.Atoi(raw[0])
		if err != nil || n < 1 || n > 100 {
			response.Error(w, r, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 100")
			return
		}
		limit = n
	}
	var decoded *auditCursor
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		data, err := base64.RawURLEncoding.DecodeString(raw)
		var c auditCursor
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if len(raw) > 2048 || err != nil || dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF ||
			c.Actor != u.UserID || c.Action != action || c.InstallationID <= 0 || c.ID <= 0 || c.OccurredAt.IsZero() {
			response.Error(w, r, http.StatusBadRequest, "invalid_cursor", "the cursor does not match this audit history")
			return
		}
		decoded = &c
	}
	access := h.readOwner(w, r, u)
	if access == nil {
		return
	}
	var after *audit.Cursor
	if decoded != nil {
		if decoded.InstallationID != access.InstallationID {
			response.Error(w, r, http.StatusBadRequest, "invalid_cursor", "the cursor does not match this audit history")
			return
		}
		after = &audit.Cursor{OccurredAt: decoded.OccurredAt, ID: decoded.ID}
	}
	var entries []audit.Entry
	err := store.WithInstallation(r.Context(), h.Pool, u.UserID, access.InstallationID, func(tx pgx.Tx) error {
		var err error
		entries, err = audit.List(r.Context(), tx, u.UserID, access.InstallationID, action, after, limit+1)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		return
	}
	if err != nil {
		response.InternalError(h.Log, w, r, errors.New("administration audit history lookup failed"))
		return
	}
	var next *string
	if len(entries) > limit {
		entries = entries[:limit]
		last := entries[len(entries)-1]
		data, err := json.Marshal(auditCursor{Actor: u.UserID, InstallationID: access.InstallationID, Action: action, OccurredAt: last.OccurredAt, ID: last.ID})
		if err != nil {
			response.InternalError(h.Log, w, r, errors.New("administration audit cursor encoding failed"))
			return
		}
		raw := base64.RawURLEncoding.EncodeToString(data)
		next = &raw
	}
	response.JSON(w, http.StatusOK, struct {
		Data       []audit.Entry `json:"data"`
		NextCursor *string       `json:"next_cursor"`
	}{entries, next})
}
