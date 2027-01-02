package main

import (
	"log/slog"
	"math"
	"runtime/debug"

	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
)

// defaultGoMemoryLimit is the Go soft memory target when GOMEMLIMIT is unset.
const defaultGoMemoryLimit = 64 << 20

// applyScorerMemoryPlan sizes the scorer from the container limit and sets the plan's Go soft
// memory target. A requested target that leaves less than the minimum scorer input is lowered
// with one warning; only a container limit that is too small stops the process.
func applyScorerMemoryPlan(log *slog.Logger, plan func(goLimit int64) (scorer.MemoryPlan, error)) (scorer.MemoryPlan, error) {
	requested := debug.SetMemoryLimit(-1)
	if requested == math.MaxInt64 {
		requested = defaultGoMemoryLimit
	}
	p, err := plan(requested)
	if err != nil {
		return p, err
	}
	debug.SetMemoryLimit(p.GoLimit)
	if p.GoLimit < requested {
		log.Warn("lowered the Go memory target to keep the minimum scoring input within the container memory limit",
			"requested_go_memory_limit_bytes", requested, "go_memory_limit_bytes", p.GoLimit)
	}
	return p, nil
}
