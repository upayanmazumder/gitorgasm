package scorer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeScript installs an executable shell script that stands in for the score binary.
func writeScript(t *testing.T, body string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "score")
	if err := os.WriteFile(bin, []byte(body), 0o700); err != nil { //nolint:gosec // test executable
		t.Fatal(err)
	}
	return bin
}

// newTestInput captures an input with the same process and tenant reservations as a prepared input.
func newTestInput(t *testing.T, runner *Runner) *Input {
	t.Helper()
	release, err := runner.acquire(t.Context(), 10, 1)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.CreateTemp(t.TempDir(), "gitorgasm-score-*")
	if err != nil {
		release()
		t.Fatal(err)
	}
	input := &Input{file: file, release: release}
	t.Cleanup(func() {
		if err := input.Close(); err != nil {
			t.Error(err)
		}
	})
	return input
}

func assertReservationReleased(t *testing.T, runner *Runner) {
	t.Helper()
	release, err := runner.acquire(t.Context(), 10, 1)
	if err != nil {
		t.Fatalf("scorer reservation was not released: %v", err)
	}
	release()
}

func assertInputReleased(t *testing.T, runner *Runner, input *Input) {
	t.Helper()
	if _, err := os.Stat(input.file.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("input remains after calculation: %v", err)
	}
	assertReservationReleased(t, runner)
}

func blockingScorer(t *testing.T) (*Runner, string) {
	t.Helper()
	bin := writeScript(t, "#!/bin/sh\n: > \"$0.started\"\nexec sleep 30\n")
	return New(bin, 1, time.Second), bin + ".started"
}

func runUntilCanceled(t *testing.T, started string, run func(context.Context) error) error {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			cancel()
			return <-done
		}
		select {
		case err := <-done:
			t.Fatalf("score process exited before starting: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			err := <-done
			t.Fatalf("score process never started: %v", err)
		}
	}
}

func TestCalculateDeadlineKeepsIdentityAndReleasesInput(t *testing.T) {
	runner, started := blockingScorer(t)
	input := newTestInput(t, runner)
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if _, err := runner.Calculate(ctx, input); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("calculate error = %v, want deadline exceeded", err)
	}
	if _, err := os.Stat(started); err != nil {
		t.Fatalf("score process did not start before its deadline: %v", err)
	}
	assertInputReleased(t, runner, input)
}

func TestCalculateCancellationKeepsIdentityAndReleasesInput(t *testing.T) {
	runner, started := blockingScorer(t)
	input := newTestInput(t, runner)
	err := runUntilCanceled(t, started, func(ctx context.Context) error {
		_, err := runner.Calculate(ctx, input)
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("calculate error = %v, want canceled", err)
	}
	assertInputReleased(t, runner, input)
}

func TestValidateCancellationKeepsIdentityAndReleasesSlots(t *testing.T) {
	runner, started := blockingScorer(t)
	err := runUntilCanceled(t, started, func(ctx context.Context) error {
		return runner.Validate(ctx, 10, 1, []byte(`{}`))
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("validate error = %v, want canceled", err)
	}
	assertReservationReleased(t, runner)
}

func TestCalculateOutputLimitBeatsProcessFailure(t *testing.T) {
	bin := writeScript(t, "#!/bin/sh\nprintf '0123456789abcdef0123456789abcdef'\nexit 2\n")
	runner := New(bin, 1, time.Second)
	runner.maxOutput = 16
	input := newTestInput(t, runner)
	_, err := runner.Calculate(t.Context(), input)
	if err == nil || !strings.Contains(err.Error(), "output exceeds 16 bytes") {
		t.Fatalf("calculate error = %v, want output limit failure", err)
	}
	if errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("output limit was classified as an invalid query: %v", err)
	}
	assertInputReleased(t, runner, input)
}

func TestCalculateInvalidQueryClassificationIsPreserved(t *testing.T) {
	bin := writeScript(t, "#!/bin/sh\ncat >/dev/null\nexit 2\n")
	runner := New(bin, 1, time.Second)
	input := newTestInput(t, runner)
	if _, err := runner.Calculate(t.Context(), input); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("calculate error = %v, want invalid query", err)
	}
	assertInputReleased(t, runner, input)
}
