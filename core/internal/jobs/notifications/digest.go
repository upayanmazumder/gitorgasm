package notifications

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

// DigestWorker queues the summary of the most recently ended ISO week for every live installation. It
// runs daily and at startup: a run delayed past Monday, or a retry after a partial run, still serves
// that week, and an installation whose digest is already in an inbox is skipped. The ISO week in the
// dedupe key keeps every later run from delivering it twice.
type DigestWorker struct {
	river.WorkerDefaults[queue.WeeklyDigest]
	Notifications *storenotifications.System
	Maintenance   *maintenance.System
	Now           func() time.Time
	Log           *slog.Logger
}

// dueWeek returns the most recently ended Monday-to-Monday UTC week before now.
func dueWeek(now time.Time) (from, to time.Time) {
	now = now.UTC()
	to = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	to = to.AddDate(0, 0, -((int(to.Weekday()) + 6) % 7))
	return to.AddDate(0, 0, -7), to
}

func (w *DigestWorker) Work(ctx context.Context, _ *river.Job[queue.WeeklyDigest]) error {
	from, to := dueWeek(w.Now())
	year, week := from.ISOWeek()
	installations, err := w.Maintenance.LiveInstallations(ctx)
	if err != nil {
		return err
	}
	jobs := river.ClientFromContext[pgx.Tx](ctx)
	queued := 0
	for _, inst := range installations {
		if inst.Suspended {
			continue
		}
		d, err := w.Notifications.LiveInstallationDigest(ctx, inst.ID, from, to)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		args, ok := digestJob(inst.ID, d, year, week)
		if !ok {
			continue
		}
		done, err := w.Notifications.DigestDelivered(ctx, inst.ID, args.DedupeKey)
		if err != nil {
			return err
		}
		if done {
			continue
		}
		if _, err := jobs.Insert(ctx, args, nil); err != nil {
			return err
		}
		queued++
	}
	w.Log.InfoContext(ctx, "weekly digests queued", "installations", queued, "week", fmt.Sprintf("%d-W%02d", year, week))
	return nil
}

// digestJob builds the digest notification. An installation with no activity gets none.
func digestJob(installationID int64, d storenotifications.Digest, year, week int) (queue.NotifyInstallation, bool) {
	if d.Commits+d.Merged+d.Reviews == 0 {
		return queue.NotifyInstallation{}, false
	}
	return queue.NotifyInstallation{
		InstallationID: installationID,
		Category:       "org_weekly_digest",
		DedupeKey:      fmt.Sprintf("digest:%d:%d-W%02d", installationID, year, week),
		Title:          "Last week in " + d.Login,
		Body: fmt.Sprintf("%s, %s merged, %s across %s.",
			count(d.Commits, "commit", "commits"), count(d.Merged, "pull request", "pull requests"),
			count(d.Reviews, "review", "reviews"), count(d.Repositories, "repository", "repositories")),
		URL: "/organizations/" + url.PathEscape(d.Login),
	}, true
}

func count(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.FormatInt(n, 10) + " " + many
}
