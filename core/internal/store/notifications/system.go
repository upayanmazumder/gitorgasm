package notifications

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/push"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/notifications/notificationsdb"
)

// Column limits from 00024_notifications.sql.
const (
	MaxTitle = 120
	MaxBody  = 400
)

// purgeBatch caps the rows one DELETE removes, as in store/maintenance.
const purgeBatch = 10_000

// System runs global notification work on the BYPASSRLS system pool, through fixed operations only.
type System struct {
	pool *pgxpool.Pool
}

// NewSystem wraps the system pool.
func NewSystem(pool *pgxpool.Pool) *System { return &System{pool: pool} }

// Recipient is a user who received a new inbox row, with their resolved push choice.
type Recipient struct {
	UserID int64
	Push   bool
}

// InstallationFanOut is one organization event for every current member of the installation.
type InstallationFanOut struct {
	InstallationID int64
	// VerifiedAfter excludes grants that GitHub has not confirmed since then.
	VerifiedAfter time.Time
	Category      string
	DedupeKey     string
	Title         string
	Body          string
	URL           string
}

// Message is a notification for one user.
type Message struct {
	DedupeKey string
	Title     string
	Body      string
	URL       string
}

// OwnedSubscription is a push subscription with its owner. RegisteredAt, with the owner and keys,
// names the registration a push goes to; a later registration of the endpoint changes it.
type OwnedSubscription struct {
	UserID       int64
	Endpoint     string
	P256dh       string
	Auth         string
	RegisteredAt time.Time
}

// Announcement is a product update or a release note for every user.
type Announcement struct {
	Kind        string // product_update or release_note
	Key         string
	Title       string
	Body        string
	URL         string
	PublishedAt time.Time
}

// Digest is one installation's activity over a week.
type Digest struct {
	Login        string
	Commits      int64
	Merged       int64
	Reviews      int64
	Repositories int64
}

// Clip shortens s to at most n characters, ending with an ellipsis when it cut.
func Clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// FanOutInstallation inserts one notification per member who allows the category in their inbox and
// returns every new recipient with their resolved push choice. A repeated dedupe key inserts nothing.
func (s *System) FanOutInstallation(ctx context.Context, in InstallationFanOut) ([]Recipient, error) {
	rows, err := queries.FanOutInstallation(ctx, s.pool, notificationsdb.FanOutInstallationParams{
		Category: in.Category, InstallationID: in.InstallationID, Title: Clip(in.Title, MaxTitle),
		Body: Clip(in.Body, MaxBody), Url: in.URL, DedupeKey: in.DedupeKey, VerifiedAfter: in.VerifiedAfter})
	if err != nil {
		return nil, err
	}
	out := make([]Recipient, len(rows))
	for i, r := range rows {
		out[i] = Recipient{UserID: r.UserID, Push: r.Push}
	}
	return out, nil
}

// PeopleSyncPending reports whether a people sync of the installation is queued or running. A member
// removal reaches organization_members only through that job, so fan-out waits for it.
func (s *System) PeopleSyncPending(ctx context.Context, installationID int64) (bool, error) {
	var pending bool
	// sqlc cannot express: river_job tables are not in the migrations schema
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM river_job
		 WHERE kind = 'sync_people' AND (args->>'installation_id')::bigint = $1
		   AND state IN ('available', 'pending', 'retryable', 'running', 'scheduled'))`,
		installationID).Scan(&pending)
	return pending, err
}

// FanOutAnnouncement inserts the announcement into every user's inbox that allows its category.
func (s *System) FanOutAnnouncement(ctx context.Context, announcementID int64) ([]Recipient, error) {
	rows, err := queries.FanOutAnnouncement(ctx, s.pool, announcementID)
	if err != nil {
		return nil, err
	}
	out := make([]Recipient, len(rows))
	for i, r := range rows {
		out[i] = Recipient{UserID: r.UserID, Push: r.Push}
	}
	return out, nil
}

// NotifyUser inserts a notification the user asked for, ignoring preferences. It reports whether the
// row is new.
func (s *System) NotifyUser(ctx context.Context, userID int64, in Message) (bool, error) {
	n, err := queries.NotifyUser(ctx, s.pool, notificationsdb.NotifyUserParams{
		UserID: userID, Title: Clip(in.Title, MaxTitle), Body: Clip(in.Body, MaxBody), Url: in.URL,
		DedupeKey: in.DedupeKey})
	return n > 0, err
}

// Subscriptions returns the push subscriptions of the given users.
func (s *System) Subscriptions(ctx context.Context, userIDs []int64) ([]OwnedSubscription, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	rows, err := queries.SubscriptionsForUsers(ctx, s.pool, userIDs)
	if err != nil {
		return nil, err
	}
	out := make([]OwnedSubscription, len(rows))
	for i, r := range rows {
		out[i] = OwnedSubscription{UserID: r.UserID, Endpoint: r.Endpoint, P256dh: r.P256dh, Auth: r.Auth,
			RegisteredAt: r.LastSeenAt}
	}
	return out, nil
}

// RecordSend stores the outcome of one push to sub. push.ErrGone deletes the subscription. An outcome
// for a registration that the endpoint no longer holds changes nothing.
func (s *System) RecordSend(ctx context.Context, sub OwnedSubscription, sendErr error) error {
	switch {
	case sendErr == nil:
		return queries.RecordSendSuccess(ctx, s.pool, registration(sub))
	case errors.Is(sendErr, push.ErrGone):
		return queries.DeleteSubscription(ctx, s.pool, notificationsdb.DeleteSubscriptionParams(registration(sub)))
	default:
		return queries.RecordSendFailure(ctx, s.pool, notificationsdb.RecordSendFailureParams(registration(sub)))
	}
}

func registration(sub OwnedSubscription) notificationsdb.RecordSendSuccessParams {
	return notificationsdb.RecordSendSuccessParams{Endpoint: sub.Endpoint, UserID: sub.UserID, P256dh: sub.P256dh,
		Auth: sub.Auth, RegisteredAt: sub.RegisteredAt}
}

// ClaimEndpoint moves a stored endpoint, whoever saved it, to userID with the new keys in one statement.
// It reports false when no row holds the endpoint; SaveSubscription then stores it.
func (s *System) ClaimEndpoint(ctx context.Context, userID int64, sub PushSubscription) (bool, error) {
	n, err := queries.ClaimEndpoint(ctx, s.pool, notificationsdb.ClaimEndpointParams{
		UserID: userID, P256dh: sub.P256dh, Auth: sub.Auth, UserAgent: sub.UserAgent, Endpoint: sub.Endpoint})
	return n > 0, err
}

// InsertAnnouncement stores a and, when the row is new, queues its delivery in the same transaction.
// A repeated key keeps the stored row and queues nothing. It returns the id and whether the row is new.
func (s *System) InsertAnnouncement(ctx context.Context, a Announcement, jobs *river.Client[pgx.Tx]) (int64, bool, error) {
	var id int64
	var created bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		id, err = queries.InsertAnnouncement(ctx, tx, notificationsdb.InsertAnnouncementParams{
			Kind: a.Kind, Key: a.Key, Title: Clip(a.Title, MaxTitle), Body: Clip(a.Body, MaxBody), Url: a.URL,
			PublishedAt: a.PublishedAt})
		if errors.Is(err, pgx.ErrNoRows) {
			// The key is taken, possibly by a transaction that committed after the insert began.
			id, err = queries.AnnouncementIDByKey(ctx, tx, a.Key)
			return err
		}
		if err != nil {
			return err
		}
		created = true
		_, err = jobs.InsertTx(ctx, tx, queue.NotifyAnnouncement{AnnouncementID: id}, nil)
		return err
	})
	if err != nil {
		return 0, false, err
	}
	return id, created, nil
}

// Announcement reads one stored announcement. It returns store.ErrNotFound when none has the id.
func (s *System) Announcement(ctx context.Context, id int64) (Announcement, error) {
	row, err := queries.GetAnnouncement(ctx, s.pool, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Announcement{}, store.ErrNotFound
	}
	if err != nil {
		return Announcement{}, err
	}
	return Announcement{Kind: row.Kind, Key: row.Key, Title: row.Title, Body: row.Body, URL: row.Url,
		PublishedAt: row.PublishedAt}, nil
}

// NewestReleaseKey returns the newest stored release note's key and publication time, or "" when none.
func (s *System) NewestReleaseKey(ctx context.Context) (string, time.Time, error) {
	row, err := queries.NewestRelease(ctx, s.pool)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return row.Key, row.PublishedAt, err
}

// KnownAnnouncements reports which of keys are already stored.
func (s *System) KnownAnnouncements(ctx context.Context, keys []string) (map[string]bool, error) {
	rows, err := queries.KnownAnnouncementKeys(ctx, s.pool, keys)
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(rows))
	for _, k := range rows {
		known[k] = true
	}
	return known, nil
}

// DigestDelivered reports whether a grant holder of the installation already holds the digest with dedupeKey.
func (s *System) DigestDelivered(ctx context.Context, installationID int64, dedupeKey string) (bool, error) {
	return queries.DigestDelivered(ctx, s.pool, notificationsdb.DigestDeliveredParams{
		InstallationID: installationID, DedupeKey: dedupeKey})
}

// LiveInstallationDigest counts human activity of one live installation over the UTC days [from, to).
// It returns store.ErrNotFound for a deleted or suspended installation.
func (s *System) LiveInstallationDigest(ctx context.Context, installationID int64, from, to time.Time) (Digest, error) {
	row, err := queries.InstallationDigest(ctx, s.pool, notificationsdb.InstallationDigestParams{
		FromDay: pgtype.Date{Time: from.UTC(), Valid: true}, ToDay: pgtype.Date{Time: to.UTC(), Valid: true},
		InstallationID: installationID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Digest{}, store.ErrNotFound
	}
	if err != nil {
		return Digest{}, err
	}
	return Digest{Login: row.Login, Commits: row.Commits, Merged: row.Merged, Reviews: row.Reviews,
		Repositories: row.Repositories}, nil
}

// PurgeNotifications deletes read notifications created before readBefore and any created before
// anyBefore, in batches.
func (s *System) PurgeNotifications(ctx context.Context, readBefore, anyBefore time.Time) (int64, error) {
	return purge(ctx, func(ctx context.Context) (int64, error) {
		return queries.PurgeNotifications(ctx, s.pool, notificationsdb.PurgeNotificationsParams{
			ReadBefore: readBefore, AnyBefore: anyBefore, Batch: purgeBatch})
	})
}

// PurgePushSubscriptions deletes subscriptions unseen since idleBefore or with maxFailures failures.
func (s *System) PurgePushSubscriptions(ctx context.Context, idleBefore time.Time, maxFailures int) (int64, error) {
	return purge(ctx, func(ctx context.Context) (int64, error) {
		return queries.PurgePushSubscriptions(ctx, s.pool, notificationsdb.PurgePushSubscriptionsParams{
			IdleBefore: idleBefore, MaxFailures: int32(min(maxFailures, 1<<30)), Batch: purgeBatch}) //nolint:gosec // clamped
	})
}

// purge commits each batch separately so cancellation keeps completed deletions.
func purge(ctx context.Context, batch func(context.Context) (int64, error)) (int64, error) {
	var total int64
	for {
		n, err := batch(ctx)
		if err != nil {
			return total, err
		}
		total += n
		if n < purgeBatch {
			return total, nil
		}
	}
}
