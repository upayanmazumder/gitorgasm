package organization

import (
	"context"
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

// cooldownError means the organization synced successfully within store.SyncGap.
type cooldownError struct{ until time.Time }

func (e *cooldownError) Error() string { return "sync cooldown until " + e.until.Format(time.RFC3339) }

// syncReads is what a sync request reads before it queues anything.
type syncReads interface {
	status(ctx context.Context) (tenancy.SyncStatus, error)
	liveJob(ctx context.Context) (id int64, found bool, err error)
}

type txReads struct {
	tx                     pgx.Tx
	userID, installationID int64
}

func (r txReads) status(ctx context.Context) (tenancy.SyncStatus, error) {
	return tenancy.GetSyncStatus(ctx, r.tx, r.userID, r.installationID)
}

func (r txReads) liveJob(ctx context.Context) (int64, bool, error) {
	return tenancy.LiveSyncJobID(ctx, r.tx, r.installationID)
}

// syncDecision is what a sync request does: refuse inside the gap, join a live pass, or queue one.
type syncDecision struct {
	cooldownUntil *time.Time
	joinJobID     int64
}

// decideSync refuses a request inside the 24-hour gap and joins a pass that is still queued or
// running, because job uniqueness covers only one minute. A pass can finish between the two
// reads, and a success starts the gap, so a missing live job sends the request back to the status.
func decideSync(ctx context.Context, reads syncReads) (syncDecision, error) {
	status, err := reads.status(ctx)
	if err != nil {
		return syncDecision{}, err
	}
	if status.NextSyncAt != nil {
		return syncDecision{cooldownUntil: status.NextSyncAt}, nil
	}
	if status.State != "queued" && status.State != "running" {
		return syncDecision{}, nil
	}
	id, found, err := reads.liveJob(ctx)
	if err != nil || found {
		return syncDecision{joinJobID: id}, err
	}
	status, err = reads.status(ctx)
	if err != nil {
		return syncDecision{}, err
	}
	return syncDecision{cooldownUntil: status.NextSyncAt}, nil
}

// Sync deduplicates pending syncs for the same installation. A sync that succeeded within
// store.SyncGap blocks the next request with 429; a failed one does not.
func (s *Handler) Sync(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	instID, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var res syncAccepted
	err := store.WithInstallation(r.Context(), s.Pool, u.Principal(), instID, func(tx pgx.Tx) error {
		decision, err := decideSync(r.Context(), txReads{tx: tx, userID: u.UserID, installationID: instID})
		if err != nil {
			return err
		}
		if decision.cooldownUntil != nil {
			return &cooldownError{until: *decision.cooldownUntil}
		}
		joined := decision.joinJobID != 0
		if joined {
			res = syncAccepted{JobID: decision.joinJobID, Duplicate: true}
		}
		if !joined {
			if err := tenancy.SyncRequested(r.Context(), tx, instID); err != nil {
				return err
			}
			ins, err := s.Jobs.InsertTx(r.Context(), tx, queue.SyncInstallation{InstallationID: instID, Refresh: true}, nil)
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
