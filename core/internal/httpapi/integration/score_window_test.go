package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// TestScoreQueryWindowKeepsCompleteResults compares each bounded query's scorer output with the
// output of the same query over the complete event history.
func TestScoreQueryWindowKeepsCompleteResults(t *testing.T) {
	bin := os.Getenv("SCORING_BIN")
	if bin == "" {
		t.Fatal("SCORING_BIN required")
	}
	dir := t.TempDir()
	captured := filepath.Join(dir, "input")
	wrapper := filepath.Join(dir, "score")
	script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = --validate-query ]; then exec %q \"$@\"; fi\ncat > %q\nexec %q \"$@\" < %q\n", bin, captured, bin, captured)
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	h, session := newScoreProcessHarness(t, scorer.New(wrapper, 2, 5*time.Second))
	// Each period is a new calculation; a later clock keeps them under the per-minute allowance.
	var skew time.Duration
	h.server.Now = func() time.Time { return time.Now().Add(skew) }
	h.srv = h.server.Handler()
	asOf := time.Date(2026, time.June, 10, 3, 4, 5, 123456000, time.UTC)
	h.exec(`UPDATE scoring_state SET data_as_of = $1 WHERE installation_id = 10`, asOf)
	h.exec(`INSERT INTO teams (installation_id, github_id, slug, name, privacy) VALUES (10, 1, 'dev', 'Dev', 'closed');
		INSERT INTO team_repositories (installation_id, team_id, repository_id) VALUES (10, 1, 10000);
		INSERT INTO organization_members (installation_id, github_user_id, login, role) VALUES (10, 11, 'alice', 'member');
		INSERT INTO team_memberships (installation_id, team_id, github_user_id, login, role) VALUES (10, 1, 11, 'alice', 'member')`)
	// Every 7 hours for two years: users change their logins over time, and kinds and metadata vary.
	h.exec(`INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,metadata,source_scope)
		SELECT 10, 10000, 'e'||i, 11 + (i + 80) % 5, 'user' || ((i + 80) % 5) || '-' || ((i + 400) / 400),
			(ARRAY['commit','pr_open','pr_merge','review','review_comment','issue_open','issue_close','comment'])[1 + (i + 80) % 8],
			$1::timestamptz - make_interval(hours => 7 * i) + make_interval(secs => ((i + 80) % 13) * 0.000001),
			(i + 85) % 17 = 0, jsonb_build_object('additions', (i + 90) % 90, 'deletions', (i + 88) % 11, 'hasLinkedIssue', (i + 81) % 3 = 0), 'commits'
		FROM generate_series(-40, 2500) AS i`, asOf)
	var userID int64
	var total int
	if err := h.pool.QueryRow(t.Context(), `SELECT (SELECT user_id FROM user_installations WHERE installation_id = 10),
		(SELECT count(*) FROM contribution_events WHERE installation_id = 10)`).Scan(&userID, &total); err != nil {
		t.Fatal(err)
	}
	full := scorer.New(bin, 1, 5*time.Second)
	for _, period := range []string{
		`{"kind":"preset","preset":"last7_days"}`,
		`{"kind":"preset","preset":"last30_days","as_of":"2026-04-01T00:00:00.000001Z"}`,
		`{"kind":"preset","preset":"last90_days"}`,
		`{"kind":"preset","preset":"last365_days"}`,
		`{"kind":"preset","preset":"today"}`,
		`{"kind":"preset","preset":"this_week"}`,
		`{"kind":"preset","preset":"this_month"}`,
		`{"kind":"preset","preset":"last30_days","as_of":"2025-12-31T23:59:60Z"}`,
		`{"kind":"custom","start":"2025-02-03T04:05:06.000007Z","end":"2025-05-06T07:08:09.999999Z"}`,
		`{"kind":"custom","start":"2024-12-31T23:59:60Z","end":"2025-01-02T00:00:00+05:30"}`,
		`{"kind":"all"}`,
	} {
		t.Run(period, func(t *testing.T) {
			ctx := t.Context()
			skew += time.Minute
			_ = os.Remove(captured)
			rec := h.do(http.MethodPost, "/v1/organizations/acme/scores/query", session, []byte(`{"period":`+period+`}`), map[string]string{"Origin": appOrigin})
			if rec.Code != http.StatusOK {
				t.Fatalf("query returned %d %s", rec.Code, rec.Body)
			}
			var response struct {
				Period struct{ Start, End *time.Time }
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(captured)
			if err != nil {
				t.Fatal(err)
			}
			var envelope struct {
				Query   json.RawMessage
				Signals []struct{ EventTimestamp time.Time }
			}
			if err := json.Unmarshal(data, &envelope); err != nil {
				t.Fatal(err)
			}
			bounded := response.Period.Start != nil
			for _, sig := range envelope.Signals {
				if bounded && (sig.EventTimestamp.Before(response.Period.Start.AddDate(0, 0, -1)) || !sig.EventTimestamp.Before(response.Period.End.AddDate(0, 0, 1))) {
					t.Fatalf("streamed an event at %s outside the padded period %s to %s", sig.EventTimestamp, response.Period.Start, response.Period.End)
				}
			}
			if bounded == (len(envelope.Signals) == total) {
				t.Fatalf("streamed %d of %d events for a bounded=%t period", len(envelope.Signals), total, bounded)
			}
			res, err := full.Reserve(ctx, 10, userID)
			if err != nil {
				t.Fatal(err)
			}
			var input *scorer.Input
			err = scorer.ReadOnlyUser(ctx, h.api, store.Principal{UserID: userID, SessionHash: secure.Hash(session)}, 10, 5*time.Second, func(tx pgx.Tx) error {
				input, err = full.PrepareUserInput(ctx, tx, res, 10, userID, "acme", envelope.Query, contributions.ScoreInputWindow{})
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			want, err := full.Calculate(ctx, input)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, bin)
			cmd.Stdin = bytes.NewReader(data)
			got, err := cmd.Output()
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("bounded input scored differently: got %s (%v), want %s", got, err, want)
			}
			if !bytes.Contains(want, []byte(`"userLogin"`)) && period != `{"kind":"preset","preset":"today"}` {
				t.Fatalf("period scored no contributors: %s", want)
			}
		})
	}
}
