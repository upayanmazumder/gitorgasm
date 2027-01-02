package scoring_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func TestDefaultScoringWindowKeepsCompleteBoards(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	end := time.Date(2026, time.June, 1, 3, 4, 5, 123456000, time.UTC)
	start := end.AddDate(0, 0, -30)
	lower, upper := start.AddDate(0, 0, -1), end.AddDate(0, 0, 1)
	if _, err := owner.Exec(ctx, `UPDATE repositories SET private = true WHERE github_id = 102;
		INSERT INTO teams (installation_id, github_id, slug, name, privacy) VALUES (11, 1, 'dev', 'Dev', 'closed');
		INSERT INTO team_repositories (installation_id, team_id, repository_id) VALUES (11, 1, 101);
		INSERT INTO organization_members (installation_id, github_user_id, login, role) VALUES (11, 500, 'actor', 'member');
		INSERT INTO team_memberships (installation_id, team_id, github_user_id, login, role) VALUES (11, 1, 500, 'actor', 'member');
		INSERT INTO scoring_state (installation_id, generation) VALUES (11, 1);`); err != nil {
		t.Fatal(err)
	}
	for _, e := range []struct {
		id, login, kind, metadata string
		at                        time.Time
		repo                      int
	}{
		{"old-open", "before", "pr_open", `{}`, lower.Add(-time.Microsecond), 101},
		{"old-issue", "before", "issue_open", `{}`, lower.AddDate(0, 0, -20), 101},
		{"lower", "lower", "commit", `{}`, lower, 101},
		{"pre-start", "pre-start", "commit", `{}`, start.Add(-time.Microsecond), 101},
		{"a-start", "at-start", "pr_merge", `{"hasLinkedIssue":true}`, start, 101},
		{"z-start", "tie-winner", "issue_close", `{"hasLinkedPR":true}`, start, 101},
		{"after-start", "after-start", "review", `{}`, start.Add(time.Microsecond), 101},
		{"private", "private", "commit", `{}`, end.Add(-time.Microsecond), 102},
		{"pre-end", "pre-end", "commit", `{}`, end.Add(-time.Microsecond), 101},
		{"end", "end", "commit", `{}`, end, 101},
		{"after-end", "after-end", "commit", `{}`, end.Add(time.Microsecond), 101},
		{"pre-upper", "pre-upper", "commit", `{}`, upper.Add(-time.Microsecond), 101},
		{"upper", "upper", "commit", `{}`, upper, 101},
		{"post-upper", "post-upper", "commit", `{}`, upper.Add(time.Microsecond), 101},
	} {
		user := 500
		if e.repo == 102 {
			user = 600
		}
		if _, err := owner.Exec(ctx, `INSERT INTO contribution_events
			(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
			VALUES (11, $1, $2, $3, $4, $5, $6, false, $7, 'commits')`, e.repo, e.id, user, e.login, e.kind, e.at, e.metadata); err != nil {
			t.Fatal(err)
		}
	}
	bin := os.Getenv("SCORING_BIN")
	if bin == "" {
		t.Fatal("SCORING_BIN is required")
	}
	t.Run("one-sided sub-microsecond bounds", func(t *testing.T) {
		ctx := t.Context()
		start, end := start.Add(time.Nanosecond), end.Add(time.Nanosecond)
		for _, test := range []struct {
			window      contributions.ScoreInputWindow
			first, last string
		}{
			{contributions.NewScoreInputWindow(&start, nil), "pre-start", "post-upper"},
			{contributions.NewScoreInputWindow(nil, &end), "before", "upper"},
			{contributions.ScoreInputWindow{}, "before", "post-upper"},
		} {
			var first, last string
			err := scorer.ReadOnlyWorker(ctx, worker, installationID, time.Second, func(tx pgx.Tx) error {
				rows, err := contributions.WorkerContributionRows(ctx, tx, installationID, test.window)
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
					if err := rows.Scan(nil, &last, nil, nil, nil, nil); err != nil {
						return err
					}
					if first == "" {
						first = last
					}
				}
				return rows.Err()
			})
			if err != nil || first != test.first || last != test.last {
				t.Errorf("streamed endpoints %q to %q (%v), want %q to %q", first, last, err, test.first, test.last)
			}
		}
	})
	dir := t.TempDir()
	memberPath, publicPath := filepath.Join(dir, "member"), filepath.Join(dir, "public")
	wrapper := filepath.Join(dir, "score")
	script := fmt.Sprintf("#!/bin/sh\nif [ -f %q ]; then out=%q; else out=%q; fi\ncat > \"$out\"\nexec %q \"$@\" < \"$out\"\n", memberPath, publicPath, memberPath, bin)
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	w := scoring.Worker{Pool: worker, Scorer: scorer.New(wrapper, 1, time.Second)}
	full := scorer.New(bin, 1, time.Second)
	for i, asOf := range []time.Time{end, end.AddDate(0, 0, 90)} {
		generation := int64(i + 1)
		if _, err := owner.Exec(ctx, `UPDATE scoring_state SET data_as_of = $1, generation = $2, input_version = $3 WHERE installation_id = 11`,
			asOf, generation, contributions.InputVersion); err != nil {
			t.Fatal(err)
		}
		if err := w.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: installationID, Generation: generation}}); err != nil {
			t.Fatal(err)
		}
		for _, board := range []struct {
			path   string
			public bool
		}{{memberPath, false}, {publicPath, true}} {
			data, err := os.ReadFile(board.path)
			if err != nil {
				t.Fatal(err)
			}
			var envelope struct {
				Query   json.RawMessage
				Signals []struct {
					UserLogin      string
					EventTimestamp time.Time
				}
			}
			if err := json.Unmarshal(data, &envelope); err != nil {
				t.Fatal(err)
			}
			var input *scorer.Input
			err = scorer.ReadOnlyWorker(ctx, worker, installationID, time.Second, func(tx pgx.Tx) error {
				prepare := full.PrepareWorkerInput
				if board.public {
					prepare = full.PrepareWorkerPublicInput
				}
				input, err = prepare(ctx, tx, installationID, "acme", envelope.Query, contributions.ScoreInputWindow{})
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
			got, err := cmd.CombinedOutput()
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("board public=%t generation=%d differs from full history: got %s (%v), want %s", board.public, generation, got, err, want)
			}
			var logins []string
			for _, sig := range envelope.Signals {
				if sig.EventTimestamp.Before(asOf.AddDate(0, 0, -31)) || !sig.EventTimestamp.Before(asOf.AddDate(0, 0, 1)) {
					t.Errorf("board public=%t generation=%d streamed out-of-bounds event %q at %s", board.public, generation, sig.UserLogin, sig.EventTimestamp)
				}
				logins = append(logins, sig.UserLogin)
			}
			var expected []string
			if i == 0 {
				expected = []string{"lower", "pre-start", "at-start", "tie-winner", "after-start", "pre-end"}
				if !board.public {
					expected = append(expected, "private")
				}
				expected = append(expected, "end", "after-end", "pre-upper")
			}
			if !slices.Equal(logins, expected) {
				t.Errorf("board public=%t generation=%d streamed %v, want %v", board.public, generation, logins, expected)
			}
			if i == 1 && !board.public && !bytes.Contains(got, []byte(`"teamSlug":"dev"`)) {
				t.Errorf("empty window dropped the team: %s", got)
			}
			if err := os.Remove(board.path); err != nil {
				t.Fatal(err)
			}
		}
	}
}
