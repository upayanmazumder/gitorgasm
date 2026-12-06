package organization

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/requestid"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type syncAccepted struct {
	JobID     int64 `json:"job_id"`
	Duplicate bool  `json:"duplicate"`
}

// cooldownError means the organization synced successfully within tenancy.SyncCooldown.
type cooldownError struct{ until time.Time }

func (e *cooldownError) Error() string { return "sync cooldown until " + e.until.Format(time.RFC3339) }

// Sync deduplicates pending syncs for the same installation. A sync that succeeded within
// tenancy.SyncCooldown blocks the next request with 429; a failed one does not.
func (s *Handler) Sync(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	instID, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var res syncAccepted
	err := store.WithInstallation(r.Context(), s.Pool, u.UserID, instID, func(tx pgx.Tx) error {
		status, err := tenancy.GetSyncStatus(r.Context(), tx, u.UserID, instID)
		if err != nil {
			return err
		}
		if status.NextSyncAt != nil {
			return &cooldownError{until: *status.NextSyncAt}
		}
		// A pass that is still queued or running absorbs the request. Job uniqueness covers
		// only one minute, so without this a second pass would follow the first inside the gap.
		joined := false
		if status.State == "queued" || status.State == "running" {
			if id, found, err := tenancy.LiveSyncJobID(r.Context(), tx, instID); err != nil {
				return err
			} else if found {
				res, joined = syncAccepted{JobID: id, Duplicate: true}, true
			}
		}
		if !joined {
			if err := tenancy.SyncRequested(r.Context(), tx, instID); err != nil {
				return err
			}
			ins, err := s.Jobs.InsertTx(r.Context(), tx, queue.SyncInstallation{InstallationID: instID}, nil)
			if err != nil {
				return err
			}
			res = syncAccepted{JobID: ins.Job.ID, Duplicate: ins.UniqueSkippedAsDuplicate}
		}
		return audit.Audit(r.Context(), tx, audit.AuditEvent{
			ActorUserID: &u.UserID, InstallationID: &instID, Action: "installation.sync_requested", RequestID: requestid.From(r.Context()),
			Target: "installation:" + strconv.FormatInt(instID, 10),
		})
	})
	if cooldown, ok := errors.AsType[*cooldownError](err); ok {
		seconds := max(int64(time.Until(cooldown.until).Seconds())+1, 1)
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		response.Error(w, r, http.StatusTooManyRequests, "sync_cooldown", "this organization synced in the last 24 hours; try again later")
		return
	}
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	response.JSON(w, http.StatusAccepted, res)
}
