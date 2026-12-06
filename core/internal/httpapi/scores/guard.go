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

// scoreCharge identifies the exact events one calculation reserved, so a refund never
// removes a later calculation's charge.
type scoreCharge struct {
	installationID, userID int64
	user, installation     time.Time
}

// allow charges one calculation. It returns the wait until a slot frees when it refuses.
func (g *ScoreGuard) allow(installationID, userID int64) (*scoreCharge, time.Duration, bool) {
	c := &scoreCharge{installationID: installationID, userID: userID}
	if userID != 0 {
		at, ok, wait := g.users.Reserve(userKey(userID))
		if !ok {
			return nil, wait, false
		}
		c.user = at
	}
	at, ok, wait := g.installations.Reserve(installationKey(installationID))
	if !ok {
		g.refund(&scoreCharge{userID: userID, user: c.user})
		return nil, wait, false
	}
	c.installation = at
	return c, 0, true
}

// refund returns the charge of a calculation that never started.
func (g *ScoreGuard) refund(c *scoreCharge) {
	if c.userID != 0 {
		g.users.RefundAt(userKey(c.userID), c.user)
	}
	if !c.installation.IsZero() {
		g.installations.RefundAt(installationKey(c.installationID), c.installation)
	}
}
