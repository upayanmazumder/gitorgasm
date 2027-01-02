// Package scorer runs the Rust score binary as a local process.
package scorer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	// ErrBusy means every scorer slot stayed taken for the whole wait.
	ErrBusy = errors.New("scorer is busy")
	// ErrInvalidQuery means the binary rejected the query or input (exit code 2).
	ErrInvalidQuery = errors.New("score query is invalid")
	// ErrInputTooLarge means the scoring snapshot exceeds the runner's input budget.
	ErrInputTooLarge = errors.New("score input too large")
	// ErrOutputTooLarge means the scorer's result exceeds the runner's output budget. Like a too
	// large input, the same calculation fails the same way again.
	ErrOutputTooLarge = errors.New("score output too large")
)

const (
	invalidInputExit  = 2
	inputTooLargeExit = 3
	apiMaxInputBytes  = 512 << 20
	maxOutputBytes    = 32 << 20
	maxDetailBytes    = 300
	// waitDelay bounds Wait after the process exits or is killed, in case a stray child keeps a pipe open.
	waitDelay = 2 * time.Second
	// validateTimeout bounds a query check, which reads no events and should finish at once.
	validateTimeout = 5 * time.Second
)

// Runner bounds concurrent score processes so requests cannot exhaust CPU, memory, or connections.
// One user and one installation can each hold at most max(concurrency-1, 1) slots, so a single
// tenant cannot starve the others of the last free slot.
type Runner struct {
	bin           string
	slots         chan struct{}
	wait          time.Duration
	maxOutput     int64
	maxInputBytes int64
	users         *tenantLimiter
	installations *tenantLimiter
}

// New returns a runner for the binary at bin with the binary's own input limit, for tests and tools.
// Callers wait up to wait for a free slot.
func New(bin string, concurrency int, wait time.Duration) *Runner {
	return newRunner(bin, max(concurrency, 1), wait, apiMaxInputBytes)
}

// NewPlanned returns a runner with plan's slots and input limit: in the worker, the runner shared
// by scoring jobs and public reports; in the API, the runner for score queries.
func NewPlanned(bin string, plan MemoryPlan, wait time.Duration) *Runner {
	r := newRunner(bin, plan.Slots, wait, plan.InputBytes)
	r.maxOutput = plan.OutputBytes
	return r
}

func newRunner(bin string, concurrency int, wait time.Duration, maxInputBytes int64) *Runner {
	perTenant := max(concurrency-1, 1)
	return &Runner{
		bin: bin, slots: make(chan struct{}, concurrency), wait: wait, maxOutput: maxOutputBytes, maxInputBytes: maxInputBytes,
		users: newTenantLimiter(perTenant), installations: newTenantLimiter(perTenant),
	}
}

// acquire takes the caller's tenant slots, then a process slot, all within one wait budget.
// Tenant slots come first so a waiting caller never holds a process slot another tenant needs.
// A zero userID (worker jobs) has no per-user limit.
func (r *Runner) acquire(ctx context.Context, installationID, userID int64) (func(), error) {
	timer := time.NewTimer(r.wait)
	defer timer.Stop()
	var releases []func()
	releaseAll := func() {
		for _, release := range slices.Backward(releases) {
			release()
		}
	}
	if userID != 0 {
		release, err := r.users.acquire(ctx, timer.C, tenantKey{kindUser, userID})
		if err != nil {
			return nil, err
		}
		releases = append(releases, release)
	}
	if installationID != 0 {
		release, err := r.installations.acquire(ctx, timer.C, tenantKey{kindInstallation, installationID})
		if err != nil {
			releaseAll()
			return nil, err
		}
		releases = append(releases, release)
	}
	select {
	case r.slots <- struct{}{}:
		releases = append(releases, func() { <-r.slots })
		return releaseAll, nil
	case <-ctx.Done():
		releaseAll()
		return nil, ctx.Err()
	case <-timer.C:
		releaseAll()
		return nil, ErrBusy
	}
}

// tryAcquire takes the same slots as acquire but never waits.
func (r *Runner) tryAcquire(installationID, userID int64) (func(), bool) {
	var releases []func()
	releaseAll := func() {
		for _, release := range slices.Backward(releases) {
			release()
		}
	}
	for _, step := range []struct {
		limiter *tenantLimiter
		key     tenantKey
		skip    bool
	}{
		{r.users, tenantKey{kindUser, userID}, userID == 0},
		{r.installations, tenantKey{kindInstallation, installationID}, installationID == 0},
	} {
		if step.skip {
			continue
		}
		release, ok := step.limiter.tryAcquire(step.key)
		if !ok {
			releaseAll()
			return nil, false
		}
		releases = append(releases, release)
	}
	select {
	case r.slots <- struct{}{}:
		releases = append(releases, func() { <-r.slots })
		return releaseAll, true
	default:
		releaseAll()
		return nil, false
	}
}

// Reservation holds scorer slots taken before a snapshot transaction opens, so a request never
// waits for a slot while it holds a pooled database connection.
type Reservation struct {
	release func()
}

// Reserve waits up to the runner's wait for the caller's slots.
func (r *Runner) Reserve(ctx context.Context, installationID, userID int64) (*Reservation, error) {
	release, err := r.acquire(ctx, installationID, userID)
	if err != nil {
		return nil, err
	}
	return &Reservation{release: release}, nil
}

// TryReserve takes the caller's slots only if they are free now; it returns nil otherwise.
func (r *Runner) TryReserve(installationID, userID int64) *Reservation {
	release, ok := r.tryAcquire(installationID, userID)
	if !ok {
		return nil
	}
	return &Reservation{release: release}
}

// Release frees slots that no input took over; calls after the first, or on nil, do nothing.
func (res *Reservation) Release() {
	if res == nil || res.release == nil {
		return
	}
	release := res.release
	res.release = nil
	release()
}

func (res *Reservation) take() func() {
	release := res.release
	res.release = nil
	return release
}

// Validate checks a query without reading events. The caller's installation and user share the tenant limits.
func (r *Runner) Validate(ctx context.Context, installationID, userID int64, query json.RawMessage) error {
	release, err := r.acquire(ctx, installationID, userID)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, validateTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.bin, "--validate-query") //nolint:gosec // binary path comes from validated config
	cmd.Env = childEnv()
	cmd.WaitDelay = waitDelay
	cmd.Stdin = bytes.NewReader(query)
	stderr := &truncWriter{max: maxStderrBytes}
	cmd.Stderr = stderr
	waitErr := cmd.Run()
	if err := ctx.Err(); err != nil {
		return err
	}
	return exitError("score query validation", waitErr, stderr)
}

// Calculate consumes input after its snapshot transaction closes, releasing it on every outcome.
func (r *Runner) Calculate(ctx context.Context, input *Input) (result json.RawMessage, resultErr error) {
	defer func() { resultErr = errors.Join(resultErr, input.Close()) }()
	childCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(childCtx, r.bin, "--max-input-bytes="+strconv.FormatInt(r.maxInputBytes, 10)) //nolint:gosec // binary path comes from validated config
	cmd.Env = childEnv()
	cmd.WaitDelay = waitDelay
	cmd.Stdin = input.file
	stdout := &outputBuffer{limit: r.maxOutput, onExceed: cancel}
	stderr := &truncWriter{max: maxStderrBytes}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	waitErr := cmd.Run()
	if stdout.exceeded {
		return nil, fmt.Errorf("score calculation: %w: output exceeds %d bytes", ErrOutputTooLarge, r.maxOutput)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := exitError("score calculation", waitErr, stderr); err != nil {
		return nil, err
	}
	output := stdout.bytes()
	if !json.Valid(output) {
		return nil, errors.New("score calculation: invalid JSON output")
	}
	return json.RawMessage(output), nil
}

// childEnv is the score process environment: empty, because the binary reads only its arguments and stdin.
func childEnv() []string { return []string{} }

// exitError keeps only the first line of stderr, bounded, so logs never carry input payloads.
func exitError(op string, err error, stderr *truncWriter) error {
	if err == nil {
		return nil
	}
	detail, _, _ := strings.Cut(stderr.buf.String(), "\n")
	if len(detail) > maxDetailBytes {
		cut := maxDetailBytes
		for cut > 0 && !utf8.RuneStart(detail[cut]) {
			cut--
		}
		detail = detail[:cut]
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		switch exit.ExitCode() {
		case invalidInputExit:
			return fmt.Errorf("%s: %w: %s", op, ErrInvalidQuery, detail)
		case inputTooLargeExit:
			return fmt.Errorf("%s: %w: %s", op, ErrInputTooLarge, detail)
		}
	}
	return fmt.Errorf("%s: %w: %s", op, err, detail)
}

// outputChunk is the unit in which outputBuffer stores the child's output.
const outputChunk = 1 << 20

// outputBuffer keeps at most limit bytes in fixed chunks, so a growing output is never copied
// while the child runs. bytes copies the chunks once, after the child exits and frees its memory.
type outputBuffer struct {
	chunks   [][]byte
	size     int64
	limit    int64
	exceeded bool
	onExceed func()
}

func (b *outputBuffer) Write(p []byte) (int, error) {
	if b.exceeded {
		return len(p), nil
	}
	if b.size+int64(len(p)) > b.limit {
		b.exceeded = true
		b.chunks = nil
		if b.onExceed != nil {
			b.onExceed()
		}
		// Discard excess bytes so the child cannot block on a full pipe before termination.
		return len(p), nil
	}
	b.size += int64(len(p))
	for rest := p; len(rest) > 0; {
		if len(b.chunks) == 0 || len(b.chunks[len(b.chunks)-1]) == outputChunk {
			b.chunks = append(b.chunks, make([]byte, 0, min(outputChunk, b.limit)))
		}
		last := &b.chunks[len(b.chunks)-1]
		n := min(len(rest), cap(*last)-len(*last))
		*last = append(*last, rest[:n]...)
		rest = rest[n:]
	}
	return len(p), nil
}

// bytes returns the whole output in one slice and releases the chunks.
func (b *outputBuffer) bytes() []byte {
	out := make([]byte, 0, b.size)
	for _, chunk := range b.chunks {
		out = append(out, chunk...)
	}
	b.chunks = nil
	return out
}

// maxStderrBytes keeps the start of stderr, where the scorer writes its one-line diagnostic.
const maxStderrBytes = 64 << 10

// truncWriter keeps the first max bytes and discards the rest without failing, so a noisy
// child never blocks on or dies from a full stderr pipe.
type truncWriter struct {
	buf bytes.Buffer
	max int
}

func (w *truncWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); room > 0 {
		w.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}
