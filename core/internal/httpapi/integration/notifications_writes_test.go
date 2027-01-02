package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

// serve sends a request without contract validation, so it may run outside the test goroutine.
func (h *harness) serve(method, path, session string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.AddCookie(&http.Cookie{Name: "__Host-gitorgasm_session", Value: session})
	for k, v := range jsonHeaders() {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	return rec
}

// waitForLockWaits returns once n backends of the test database wait on a lock.
func (h *harness) waitForLockWaits(n int) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			h.t.Fatal(err)
		}
		if waiting >= n {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("%d backends wait on a lock, want %d", waiting, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestNotificationPreferencesRejectIncompleteReplacements(t *testing.T) {
	h := newHarness(t)
	alice := h.seedTenant(1, "acme", 100, 10, "api")
	saved := []byte(`{"defaults":[{"category":"product_update","push":false,"inbox":true}],
		"organizations":[{"login":"acme","overrides":[{"category":"org_scores_ready","push":false,"inbox":false}]}]}`)
	if rec := h.do("PUT", "/v1/notifications/preferences", alice, saved, jsonHeaders()); rec.Code != http.StatusOK {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	before := h.do("GET", "/v1/notifications/preferences", alice, nil, nil).Body.String()

	for name, body := range map[string]string{
		"missing push":          `{"defaults":[{"category":"product_update","inbox":true}],"organizations":[]}`,
		"null inbox":            `{"defaults":[{"category":"product_update","push":true,"inbox":null}],"organizations":[]}`,
		"missing override push": `{"defaults":[],"organizations":[{"login":"acme","overrides":[{"category":"org_scores_ready","inbox":true}]}]}`,
		"null override inbox":   `{"defaults":[],"organizations":[{"login":"acme","overrides":[{"category":"org_scores_ready","push":true,"inbox":null}]}]}`,
		"missing overrides":     `{"defaults":[],"organizations":[{"login":"acme"}]}`,
		"null overrides":        `{"defaults":[],"organizations":[{"login":"acme","overrides":null}]}`,
		"null organizations":    `{"defaults":[],"organizations":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := h.with(t)
			rec := h.doInvalid("PUT", "/v1/notifications/preferences", alice, []byte(body), jsonHeaders())
			if rec.Code != http.StatusBadRequest || decode[apiError](t, rec).Error.Code != "invalid_request" {
				t.Fatalf("incomplete replacement = %d %s, want 400 invalid_request", rec.Code, rec.Body)
			}
			if after := h.do("GET", "/v1/notifications/preferences", alice, nil, nil).Body.String(); after != before {
				t.Fatalf("a rejected replacement changed the preferences:\n%s\nwant\n%s", after, before)
			}
		})
	}

	// Explicit false and an empty override list are complete: they turn a channel off and clear overrides.
	off := []byte(`{"defaults":[{"category":"product_update","push":false,"inbox":false}],
		"organizations":[{"login":"acme","overrides":[]}]}`)
	rec := h.do("PUT", "/v1/notifications/preferences", alice, off, jsonHeaders())
	got := decode[notificationPreferences](t, rec)
	if rec.Code != http.StatusOK || len(got.Organizations) != 0 || got.Defaults[0].Category != "product_update" ||
		got.Defaults[0].Push || got.Defaults[0].Inbox {
		t.Fatalf("explicit false = %d %s", rec.Code, rec.Body)
	}
}

func TestConcurrentPreferenceReplacementsKeepOneWholeSet(t *testing.T) {
	h := newHarness(t)
	alice := h.seedTenant(1, "acme", 100, 10, "api")
	aliceID := h.userID(1)
	ctx := t.Context()
	// Holding the user row stalls both writes at their insert, after any delete they ran.
	hold, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := hold.Exec(ctx, `SELECT FROM users WHERE id = $1 FOR UPDATE`, aliceID); err != nil {
		t.Fatal(err)
	}
	sets := []string{"product_update", "release_note"}
	results := make([]*httptest.ResponseRecorder, len(sets))
	var wg gosync.WaitGroup
	for i, category := range sets {
		body := []byte(`{"defaults":[{"category":"` + category + `","push":false,"inbox":false}],"organizations":[]}`)
		wg.Go(func() { results[i] = h.serve("PUT", "/v1/notifications/preferences", alice, body) })
	}
	h.waitForLockWaits(2)
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	for i, rec := range results {
		if rec.Code != http.StatusOK {
			t.Fatalf("replacement %d = %d %s", i, rec.Code, rec.Body)
		}
	}
	var stored []string
	if err := h.pool.QueryRow(ctx, `SELECT coalesce(array_agg(category ORDER BY category), '{}')
		FROM notification_preferences WHERE user_id = $1`, aliceID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 {
		t.Fatalf("stored categories %v, want exactly one submitted set", stored)
	}
}

func TestConcurrentDuplicateAnnouncementsShareOneID(t *testing.T) {
	h := newHarness(t)
	alice := h.seedTenant(1, "acme", 100, 10, "api")
	h.server.Cfg.AdminGitHubIDs = []int64{1}
	h.srv = h.server.Handler()
	ctx := t.Context()
	// Blocking job inserts keeps the first announcement uncommitted while the second one arrives.
	hold, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := hold.Exec(ctx, `LOCK TABLE river_job IN EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	announce := []byte(`{"key":"launch","title":"Hello","body":"News","url":"/"}`)
	results := make([]*httptest.ResponseRecorder, 2)
	var wg gosync.WaitGroup
	for i := range results {
		wg.Go(func() { results[i] = h.serve("POST", "/v1/announcements", alice, announce) })
		h.waitForLockWaits(i + 1)
	}
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	type receipt struct {
		ID        int64 `json:"id"`
		Duplicate bool  `json:"duplicate"`
	}
	var got []receipt
	for _, rec := range results {
		if rec.Code != http.StatusAccepted {
			t.Fatalf("announce = %d %s, want 202", rec.Code, rec.Body)
		}
		var r receipt
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if got[0].ID != got[1].ID || got[0].Duplicate == got[1].Duplicate {
		t.Fatalf("receipts = %+v, want one id and exactly one duplicate", got)
	}
	var jobs int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'notify_announcement'`).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("announcement jobs = %d, err %v", jobs, err)
	}
}

type traceSQL struct{}

// afterStatement runs fn once a statement whose SQL contains match has returned all its rows.
type afterStatement struct {
	match string
	fn    func()
}

func (a afterStatement) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, traceSQL{}, data.SQL)
}

func (a afterStatement) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if sql, _ := ctx.Value(traceSQL{}).(string); strings.Contains(sql, a.match) {
		a.fn()
	}
}

func TestInboxPageAndCountsShareOneSnapshot(t *testing.T) {
	h := newHarness(t)
	alice := h.seedTenant(1, "acme", 100, 10, "api")
	aliceID := h.userID(1)
	ctx := t.Context()
	h.exec(`INSERT INTO notifications (user_id, category, title, body, url, dedupe_key)
		VALUES ($1, 'product_update', 'First', 'b', '/', 'first')`, aliceID)

	// Each inbox read marks everything read right after its page query, before the counts.
	var markErr error
	cfg, err := pgxpool.ParseConfig(h.api.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 2
	cfg.ConnConfig.Tracer = afterStatement{match: "-- name: ListNotifications ", fn: func() {
		_, markErr = h.pool.Exec(context.WithoutCancel(ctx), `UPDATE notifications SET read_at = now() WHERE read_at IS NULL`)
	}}
	traced, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	h.server.Pool = traced
	h.srv = h.server.Handler()

	got := decode[notificationPage](t, h.do("GET", "/v1/notifications?unread=true", alice, nil, nil))
	if markErr != nil {
		t.Fatal(markErr)
	}
	if len(got.Data) != 1 || got.Page.TotalItems != 1 || got.UnreadCount != 1 {
		t.Fatalf("unread page = %+v, want the state before the mark-read", got)
	}

	h.exec(`INSERT INTO notifications (user_id, category, title, body, url, dedupe_key)
		VALUES ($1, 'product_update', 'Second', 'b', '/', 'second')`, aliceID)
	got = decode[notificationPage](t, h.do("GET", "/v1/notifications", alice, nil, nil))
	if markErr != nil {
		t.Fatal(markErr)
	}
	if len(got.Data) != 2 || got.Page.TotalItems != 2 || got.UnreadCount != 1 || got.Data[0].ReadAt != nil {
		t.Fatalf("inbox page = %+v, want the state before the mark-read", got)
	}
}

func TestPushEndpointTransferIsAtomic(t *testing.T) {
	h := newHarness(t)
	alice := h.seedTenant(1, "acme", 100, 10, "api")
	bob := h.seedTenant(2, "globex", 200, 20, "web")
	aliceID, bobID := h.userID(1), h.userID(2)
	h.server.Cfg.VAPID = &config.VAPID{PublicKey: "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"}
	h.srv = h.server.Handler()
	endpoint := "https://fcm.googleapis.com/fcm/send/shared-device"
	sub, err := json.Marshal(map[string]any{"endpoint": endpoint, "keys": map[string]string{"p256dh": testP256dh, "auth": testAuth}})
	if err != nil {
		t.Fatal(err)
	}
	owners := func() []int64 {
		t.Helper()
		var ids []int64
		if err := h.pool.QueryRow(t.Context(), `SELECT coalesce(array_agg(user_id), '{}') FROM push_subscriptions
			WHERE endpoint = $1`, endpoint).Scan(&ids); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if rec := h.do("POST", "/v1/notifications/subscriptions", alice, sub, jsonHeaders()); rec.Code != http.StatusNoContent {
		t.Fatalf("alice subscribes = %d %s", rec.Code, rec.Body)
	}

	// Storing the row for Bob fails: the failed transfer must leave Alice's registration in place.
	h.exec(`CREATE FUNCTION reject_row() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'rejected'; END $$`)
	h.exec(`CREATE TRIGGER reject_bob BEFORE INSERT OR UPDATE ON push_subscriptions FOR EACH ROW
		WHEN (NEW.user_id = ` + itoa(bobID) + `) EXECUTE FUNCTION reject_row()`)
	if rec := h.do("POST", "/v1/notifications/subscriptions", bob, sub, jsonHeaders()); rec.Code != http.StatusInternalServerError {
		t.Fatalf("failing transfer = %d %s, want 500", rec.Code, rec.Body)
	}
	if got := owners(); len(got) != 1 || got[0] != aliceID {
		t.Fatalf("after a failed transfer the endpoint belongs to %v, want only alice", got)
	}

	h.exec(`DROP TRIGGER reject_bob ON push_subscriptions`)
	for _, step := range []struct {
		session string
		want    int64
	}{{bob, bobID}, {alice, aliceID}} {
		if rec := h.do("POST", "/v1/notifications/subscriptions", step.session, sub, jsonHeaders()); rec.Code != http.StatusNoContent {
			t.Fatalf("subscribe = %d %s", rec.Code, rec.Body)
		}
		if got := owners(); len(got) != 1 || got[0] != step.want {
			t.Fatalf("endpoint owners = %v, want only %d", got, step.want)
		}
	}
}

func TestPushSubscribeTakesAnEndpointStoredMidRequest(t *testing.T) {
	h := newHarness(t)
	h.seedTenant(1, "acme", 100, 10, "api")
	bob := h.seedTenant(2, "globex", 200, 20, "web")
	aliceID, bobID := h.userID(1), h.userID(2)
	h.server.Cfg.VAPID = &config.VAPID{PublicKey: "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"}
	h.srv = h.server.Handler()
	ctx := t.Context()
	endpoint := "https://fcm.googleapis.com/fcm/send/racing-device"
	sub, err := json.Marshal(map[string]any{"endpoint": endpoint, "keys": map[string]string{"p256dh": testP256dh, "auth": testAuth}})
	if err != nil {
		t.Fatal(err)
	}
	// Another account's uncommitted registration: the claim sees no row and the save waits on its key.
	hold, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := hold.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth) VALUES ($1, $2, 'k', 'a')`,
		endpoint, aliceID); err != nil {
		t.Fatal(err)
	}
	var rec *httptest.ResponseRecorder
	var wg gosync.WaitGroup
	wg.Go(func() { rec = h.serve("POST", "/v1/notifications/subscriptions", bob, sub) })
	h.waitForLockWaits(1)
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if rec.Code != http.StatusNoContent {
		t.Fatalf("subscribe while the endpoint appears = %d %s", rec.Code, rec.Body)
	}
	var owner int64
	var p256dh string
	if err := h.pool.QueryRow(ctx, `SELECT user_id, p256dh FROM push_subscriptions WHERE endpoint = $1`, endpoint).
		Scan(&owner, &p256dh); err != nil {
		t.Fatal(err)
	}
	if owner != bobID || p256dh != testP256dh {
		t.Fatalf("endpoint stored for %d with key %q, want the subscribing account's registration", owner, p256dh)
	}
}
