// Package notifications runs notification fan-out, release polling, the weekly digest, and retention.
package notifications

import (
	"context"
	"errors"
	"log/slog"
	gosync "sync"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/push"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

const (
	sendConcurrency = 4
	sendTimeout     = 10 * time.Second
	// recordTimeout bounds storing one send's outcome after the job itself was cancelled.
	recordTimeout = 5 * time.Second
	// peopleSyncRecheck and peopleSyncPatience bound how long an organization event waits for a
	// pending people sync; after the patience it is dropped rather than sent on stale membership.
	peopleSyncRecheck  = 30 * time.Second
	peopleSyncPatience = 24 * time.Hour
)

// Pusher sends one Web Push message; *push.Sender is the production implementation.
type Pusher interface {
	Send(ctx context.Context, sub push.Subscription, p push.Payload) error
}

// Delivery holds what every fan-out worker needs. A nil Push skips sending; the inbox row is the record.
type Delivery struct {
	Notifications *storenotifications.System
	Push          Pusher
	Log           *slog.Logger
	// GrantMaxAge is the session lifetime: a grant GitHub has not confirmed within it receives no
	// organization notifications, as its holder could not open the organization either.
	GrantMaxAge time.Duration
}

// send pushes p to every subscription of the recipients that allow push. Send failures never fail the
// job: a retry would insert no inbox row but would push again to everyone who already got it.
func (d Delivery) send(ctx context.Context, recipients []storenotifications.Recipient, p push.Payload) {
	if d.Push == nil {
		return
	}
	ids := make([]int64, 0, len(recipients))
	for _, r := range recipients {
		if r.Push {
			ids = append(ids, r.UserID)
		}
	}
	if len(ids) == 0 {
		return
	}
	subs, err := d.Notifications.Subscriptions(ctx, ids)
	if err != nil {
		d.Log.WarnContext(ctx, "push subscriptions unavailable", "error", err)
		return
	}
	var (
		mu                 gosync.Mutex
		sent, gone, failed int
		wg                 gosync.WaitGroup
	)
	slots := make(chan struct{}, sendConcurrency)
	skipped := 0
	for i, s := range subs {
		// A stopped job starts no more sends; a slot that frees at the same moment must not win.
		select {
		case <-ctx.Done():
		case slots <- struct{}{}:
			if ctx.Err() != nil {
				<-slots
			}
		}
		if ctx.Err() != nil {
			mu.Lock()
			skipped += len(subs) - i
			mu.Unlock()
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
			err := d.Push.Send(sendCtx, push.Subscription{Endpoint: s.Endpoint, P256dh: s.P256dh, Auth: s.Auth}, p)
			cancel()
			// A failure caused by the job stopping says nothing about the endpoint, so it is not counted.
			stopped := err != nil && ctx.Err() != nil && !errors.Is(err, push.ErrGone)
			if !stopped {
				recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
				if recordErr := d.Notifications.RecordSend(recordCtx, s, err); recordErr != nil {
					d.Log.WarnContext(ctx, "push outcome not recorded", "error", recordErr)
				}
				cancelRecord()
			}
			mu.Lock()
			defer mu.Unlock()
			switch {
			case stopped:
				skipped++
			case err == nil:
				sent++
			case errors.Is(err, push.ErrGone):
				gone++
			default:
				failed++
			}
		})
	}
	wg.Wait()
	d.Log.InfoContext(ctx, "push delivered", "tag", p.Tag, "sent", sent, "gone", gone, "failed", failed, "skipped", skipped)
}

// InstallationWorker delivers one organization event.
type InstallationWorker struct {
	river.WorkerDefaults[queue.NotifyInstallation]
	Delivery
}

func (w *InstallationWorker) Work(ctx context.Context, job *river.Job[queue.NotifyInstallation]) error {
	a := job.Args
	if !storenotifications.IsOrgCategory(a.Category) {
		return river.JobCancel(errors.New("notify_installation: not an organization category"))
	}
	// A member removal queues a people sync and changes organization_members only when it finishes.
	// Wait for it, so a person removed minutes ago gets nothing about the organization.
	pending, err := w.Notifications.PeopleSyncPending(ctx, a.InstallationID)
	if err != nil {
		return err
	}
	if pending {
		if time.Since(job.CreatedAt) > peopleSyncPatience {
			return river.JobCancel(errors.New("notify_installation: people sync did not settle in time"))
		}
		return river.JobSnooze(peopleSyncRecheck)
	}
	recipients, err := w.Notifications.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
		InstallationID: a.InstallationID, VerifiedAfter: time.Now().Add(-w.GrantMaxAge),
		Category: a.Category, DedupeKey: a.DedupeKey, Title: a.Title, Body: a.Body, URL: a.URL})
	if err != nil {
		return err
	}
	w.send(ctx, recipients, organizationPush)
	return nil
}

// organizationPush is the only push an organization event sends. The member mirror can lag a removal
// (a queued people sync coalesces into a running one that fetched pages earlier), so a push may reach
// someone GitHub already removed. It therefore names no organization and carries no detail; the inbox
// shows the event only to a caller whose access the API re-checks with GitHub.
var organizationPush = push.Payload{
	Title: "Gitorgasm",
	Body:  "There is new activity in your organizations. Open Gitorgasm to see it.",
	URL:   "/organizations",
	Tag:   "organization-activity",
}

// AnnouncementWorker delivers a stored announcement to every user.
type AnnouncementWorker struct {
	river.WorkerDefaults[queue.NotifyAnnouncement]
	Delivery
}

func (w *AnnouncementWorker) Work(ctx context.Context, job *river.Job[queue.NotifyAnnouncement]) error {
	recipients, err := w.Notifications.FanOutAnnouncement(ctx, job.Args.AnnouncementID)
	if err != nil {
		return err
	}
	a, err := w.Notifications.Announcement(ctx, job.Args.AnnouncementID)
	if err != nil {
		return err
	}
	w.send(ctx, recipients, push.Payload{Title: a.Title, Body: a.Body, URL: a.URL, Tag: "announcement:" + a.Key})
	return nil
}

// UserWorker delivers a notification the user asked for.
type UserWorker struct {
	river.WorkerDefaults[queue.NotifyUser]
	Delivery
}

func (w *UserWorker) Work(ctx context.Context, job *river.Job[queue.NotifyUser]) error {
	a := job.Args
	inserted, err := w.Notifications.NotifyUser(ctx, a.UserID, storenotifications.Message{
		DedupeKey: a.DedupeKey, Title: a.Title, Body: a.Body, URL: a.URL})
	if err != nil || !inserted {
		return err
	}
	w.send(ctx, []storenotifications.Recipient{{UserID: a.UserID, Push: true}},
		push.Payload{Title: a.Title, Body: a.Body, URL: a.URL, Tag: a.DedupeKey})
	return nil
}
