package main

import (
	"bytes"
	"log/slog"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
)

func TestScorerMemoryPlanLowersTheGoTargetAndContinues(t *testing.T) {
	previous := debug.SetMemoryLimit(224 << 20)
	t.Cleanup(func() { debug.SetMemoryLimit(previous) })
	var logs bytes.Buffer
	plan, err := applyScorerMemoryPlan(slog.New(slog.NewTextHandler(&logs, nil)), func(goLimit int64) (scorer.MemoryPlan, error) {
		return scorer.WorkerPlan(320<<20, goLimit)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := debug.SetMemoryLimit(-1); got != plan.GoLimit || got >= 224<<20 {
		t.Fatalf("Go memory limit = %d, plan %+v", got, plan)
	}
	line := strings.TrimSpace(logs.String())
	if strings.Count(line, "\n") != 0 || !strings.Contains(line, "level=WARN") ||
		!strings.Contains(line, "requested_go_memory_limit_bytes=234881024") || !strings.Contains(line, " go_memory_limit_bytes="+strconv.FormatInt(plan.GoLimit, 10)) {
		t.Fatalf("log = %q, want one warning with both values", line)
	}
}

func TestScorerMemoryPlanKeepsAFittingTargetQuietly(t *testing.T) {
	previous := debug.SetMemoryLimit(64 << 20)
	t.Cleanup(func() { debug.SetMemoryLimit(previous) })
	var logs bytes.Buffer
	if _, err := applyScorerMemoryPlan(slog.New(slog.NewTextHandler(&logs, nil)), func(goLimit int64) (scorer.MemoryPlan, error) {
		return scorer.WorkerPlan(320<<20, goLimit)
	}); err != nil {
		t.Fatal(err)
	}
	if got := debug.SetMemoryLimit(-1); got != 64<<20 || logs.Len() != 0 {
		t.Fatalf("Go memory limit = %d, log %q", got, logs.String())
	}
}
