package scores

import (
	"strconv"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/middleware/admission"
)

// Two API scorer slots are shared by every tenant. These allowances keep one user or one
// organization from forcing a new calculation continuously with cache-busting queries;
// cached snapshots are never charged.
const (
	scoreRunUserLimit         = 6
	scoreRunInstallationLimit = 12
	scoreRunWindow            = time.Minute
)

// ScoreGuard bounds new score calculations per user and per installation for one API process.
type ScoreGuard struct {
	users         *admission.WindowLimiter
	installations *admission.WindowLimiter
}

// NewScoreGuard returns a guard whose windows follow now.
func NewScoreGuard(now func() time.Time) *ScoreGuard {
	return &ScoreGuard{
		users:         admission.NewWindowLimiter(scoreRunUserLimit, scoreRunWindow, now),
		installations: admission.NewWindowLimiter(scoreRunInstallationLimit, scoreRunWindow, now),
	}
}

func userKey(userID int64) string { return "user:" + strconv.FormatInt(userID, 10) }

func installationKey(installationID int64) string {
	return "installation:" + strconv.FormatInt(installationID, 10)
}

// allow charges one calculation. It returns the wait until a slot frees when it refuses.
func (g *ScoreGuard) allow(installationID, userID int64) (time.Duration, bool) {
	if userID != 0 {
		if ok, wait := g.users.Allow(userKey(userID)); !ok {
			return wait, false
		}
	}
	ok, wait := g.installations.Allow(installationKey(installationID))
	if !ok && userID != 0 {
		g.users.Refund(userKey(userID))
	}
	return wait, ok
}

// refund returns a charge whose calculation never started.
func (g *ScoreGuard) refund(installationID, userID int64) {
	if userID != 0 {
		g.users.Refund(userKey(userID))
	}
	g.installations.Refund(installationKey(installationID))
}
