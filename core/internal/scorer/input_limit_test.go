package scorer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestInputCapAppliesToBothWritersAndChild(t *testing.T) {
	owner := testdb.New(t)
	worker := testdb.Worker(t, owner)
	if _, err := owner.Exec(t.Context(), `INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 1, 'all')`); err != nil {
		t.Fatal(err)
	}
	bin := os.Getenv("SCORING_BIN")
	if bin == "" {
		t.Fatal("SCORING_BIN is required")
	}
	const capBytes = int64(len(`{"organization":"acme","query":{},"signals":[],"teams":[],"memberships":[]}`))
	for _, tc := range []struct {
		name    string
		prepare func(context.Context, *Runner, json.RawMessage) (*Input, error)
	}{
		{"database", func(ctx context.Context, r *Runner, query json.RawMessage) (*Input, error) {
			var input *Input
			err := ReadOnlyWorker(ctx, worker, 10, time.Second, func(tx pgx.Tx) error {
				var err error
				input, err = r.PrepareWorkerInput(ctx, tx, 10, "acme", query, contributions.ScoreInputWindow{})
				return err
			})
			return input, err
		}},
		{"public report", func(ctx context.Context, r *Runner, query json.RawMessage) (*Input, error) {
			return r.PrepareSignalsInput(ctx, "acme", query, nil, nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			runner := newRunner(bin, 1, time.Second, capBytes)
			tooLarge := func(err error) bool {
				return errors.Is(err, ErrInputTooLarge) && strings.Contains(err.Error(), fmt.Sprintf("input exceeds %d bytes", capBytes))
			}
			if input, err := tc.prepare(ctx, runner, json.RawMessage(`{ }`)); !tooLarge(err) {
				if input != nil {
					_ = input.Close()
				}
				t.Fatalf("writer accepted one byte over the cap: %v", err)
			}
			prepareExact := func() *Input {
				t.Helper()
				input, err := tc.prepare(ctx, runner, json.RawMessage(`{}`))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = input.Close() })
				return input
			}
			if got, err := runner.Calculate(ctx, prepareExact()); err != nil || strings.TrimSpace(string(got)) != `{"contributors":[],"repositories":[],"teams":[]}` {
				t.Fatalf("at the cap: %s, %v", got, err)
			}
			input := prepareExact()
			if _, err := input.file.WriteAt([]byte(" "), capBytes); err != nil {
				t.Fatal(err)
			}
			if _, err := runner.Calculate(ctx, input); !tooLarge(err) {
				t.Fatalf("child accepted one byte over the cap: %v", err)
			}
		})
	}
}
