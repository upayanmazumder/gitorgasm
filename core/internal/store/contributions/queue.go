package contributions

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// LockQueuedFullPass holds a queued full pass of the installation until the requesting transaction commits,
// as a request for a pass starting by by. A pass that has run and snoozed between the dispatch rounds of an open
// run absorbs the request whenever it resumes. Any other pass absorbs it only if it starts by then and keeps a
// retry after its next attempt, so neither a pass held to the end of the collection gap nor a resume coordinator
// queued hours ahead delays it. A by earlier than the database clock, including the zero time, means now.
func LockQueuedFullPass(ctx context.Context, tx pgx.Tx, installationID int64, kind, queueName string, by time.Time) (bool, error) {
	var queued bool
	// sqlc cannot express: river_job tables are not in the migrations schema.
	// Skip rows River may already be claiming. A snoozed job keeps its attempted_at; a job that never ran has none.
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM river_job WHERE kind = $2 AND queue = $3
		AND args @> jsonb_build_object('installation_id', $1::bigint)
		AND state IN ('available', 'scheduled', 'retryable')
		AND ((state = 'scheduled' AND attempted_at IS NOT NULL)
			OR (scheduled_at <= greatest($4::timestamptz, statement_timestamp()) AND attempt < max_attempts - 1))
		LIMIT 1 FOR UPDATE SKIP LOCKED
	)`, installationID, kind, queueName, by).Scan(&queued)
	return queued, err
}

// LockPendingResumeJobs locks the resume coordinators of the installation that have not run yet and start
// after by, and returns their IDs. A pass queued or absorbed by LockQueuedFullPass makes them redundant.
func LockPendingResumeJobs(ctx context.Context, tx pgx.Tx, installationID int64, kind, queueName string, by time.Time) ([]int64, error) {
	// sqlc cannot express: river_job tables are not in the migrations schema.
	rows, err := tx.Query(ctx, `SELECT id FROM river_job WHERE kind = $2 AND queue = $3
		AND args @> jsonb_build_object('installation_id', $1::bigint)
		AND state IN ('available', 'scheduled', 'retryable')
		AND args ? 'blocked_since' AND attempted_at IS NULL AND scheduled_at > greatest($4::timestamptz, statement_timestamp())
		ORDER BY id FOR UPDATE SKIP LOCKED`, installationID, kind, queueName, by)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// ForgetBlockedSince drops the block's start from every queued full pass of the installation, so a resume
// coordinator counts its next block from then instead of backing off. Rows River is claiming are skipped.
func ForgetBlockedSince(ctx context.Context, tx pgx.Tx, installationID int64, kind, queueName string) error {
	// sqlc cannot express: river_job tables are not in the migrations schema.
	_, err := tx.Exec(ctx, `UPDATE river_job j SET args = j.args - 'blocked_since'
		FROM (SELECT id FROM river_job WHERE kind = $2 AND queue = $3
			AND args @> jsonb_build_object('installation_id', $1::bigint)
			AND state IN ('available', 'scheduled', 'retryable') AND args ? 'blocked_since'
			ORDER BY id FOR UPDATE SKIP LOCKED) w
		WHERE j.id = w.id`, installationID, kind, queueName)
	return err
}

// LockQueuedIngestionJobBy holds a queued job of kind for the installation until the requesting transaction
// commits. It counts only jobs that become runnable no later than by and keep a retry after their next attempt. A by earlier than the database clock, including the zero time, means now.
// The lock lasts until commit, so call it last in a short transaction.
func LockQueuedIngestionJobBy(ctx context.Context, tx pgx.Tx, installationID int64, kind, queueName string, by time.Time) (bool, error) {
	return LockQueuedIngestionJobBetween(ctx, tx, installationID, kind, queueName, time.Time{}, by)
}

// LockQueuedIngestionJobBetween is LockQueuedIngestionJobBy limited to jobs that become runnable no earlier than from.
func LockQueuedIngestionJobBetween(ctx context.Context, tx pgx.Tx, installationID int64, kind, queueName string, from, by time.Time) (bool, error) {
	var queued bool
	// sqlc cannot express: river_job tables are not in the migrations schema.
	// River stamps an immediate job with its inserting transaction's now(), which precedes this statement.
	// A job whose next attempt is its last is discarded by one more failure, so it is not counted.
	// River's scheduler locks due scheduled and retryable rows without SKIP LOCKED, so prefer a row it does not move.
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM river_job WHERE kind = $2 AND queue = $3
		AND args @> jsonb_build_object('installation_id', $1::bigint)
		AND state IN ('available', 'scheduled', 'retryable')
		AND scheduled_at <= greatest($4::timestamptz, statement_timestamp()) AND scheduled_at >= $5::timestamptz
		AND attempt < max_attempts - 1
		ORDER BY CASE WHEN state = 'available' THEN 0 WHEN scheduled_at > statement_timestamp() THEN 1 ELSE 2 END
		LIMIT 1 FOR UPDATE SKIP LOCKED
	)`, installationID, kind, queueName, by, from).Scan(&queued)
	return queued, err
}

// LatestQueuedIngestionJobBetween returns the start of the latest job that LockQueuedIngestionJobBetween would count
// between from and by, without locking it, or nil. Call it under LockIngestionWakes.
func LatestQueuedIngestionJobBetween(ctx context.Context, tx pgx.Tx, installationID int64, kind, queueName string, from, by time.Time) (*time.Time, error) {
	var latest *time.Time
	// sqlc cannot express: river_job tables are not in the migrations schema.
	err := tx.QueryRow(ctx, `SELECT max(scheduled_at) FROM river_job WHERE kind = $2 AND queue = $3
		AND args @> jsonb_build_object('installation_id', $1::bigint)
		AND state IN ('available', 'scheduled', 'retryable')
		AND scheduled_at <= $4::timestamptz AND scheduled_at >= $5::timestamptz
		AND attempt < max_attempts - 1`, installationID, kind, queueName, by, from).Scan(&latest)
	return latest, err
}

// OtherRunningIngestionJob reports a running job of the kind for the installation other than self.
func OtherRunningIngestionJob(ctx context.Context, tx pgx.Tx, installationID int64, kind, queueName string, self int64) (bool, error) {
	var running bool
	// sqlc cannot express: river_job tables are not in the migrations schema.
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM river_job WHERE kind = $2 AND queue = $3 AND state = 'running' AND id <> $4
		AND args @> jsonb_build_object('installation_id', $1::bigint)
	)`, installationID, kind, queueName, self).Scan(&running)
	return running, err
}

// wakeIdleTimeout ends a producer that stalls before commit, so the job row it locked is not held for long.
const wakeIdleTimeout = "2s"

// LockIngestionWakes serializes, until the transaction ends, producers that may queue one kind of ingestion
// job for an installation, so each sees the job another committed. The transaction must commit right after.
func LockIngestionWakes(ctx context.Context, tx pgx.Tx, installationID int64, kind string) error {
	// sqlc cannot express: set_config and pg_advisory_xact_lock are function calls with no table to type.
	if _, err := tx.Exec(ctx, `SELECT set_config('idle_in_transaction_session_timeout', $1, true)`, wakeIdleTimeout); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:wake:' || $2::text || ':' || $1::bigint::text, 0))`,
		installationID, kind)
	return err
}

// HasDirtySources reports durable incremental work that is due or backed off, including rows the drain must prune.
func HasDirtySources(ctx context.Context, q store.DBTX, installationID int64) (bool, error) {
	return queries.HasDirtySources(ctx, q, installationID)
}

// HasClaimableDirtySource reports a source the drain would claim now.
func HasClaimableDirtySource(ctx context.Context, q store.DBTX, installationID int64) (bool, error) {
	return queries.HasClaimableDirtySource(ctx, q, installationID)
}

// LiveIngestionJob reports a job of one kind that is running, runnable, or due within five minutes for the installation.
// A scheduled or retryable job also needs an attempt left, so a snoozed drain is live and a far-off wake is not.
func LiveIngestionJob(ctx context.Context, q store.DBTX, installationID int64, kind, queueName string) (bool, error) {
	var live bool
	// sqlc cannot express: river_job tables are not in the migrations schema.
	err := q.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM river_job WHERE kind = $2 AND queue = $3
		AND args @> jsonb_build_object('installation_id', $1::bigint)
		AND (state IN ('available', 'running')
			OR (state IN ('scheduled', 'retryable') AND scheduled_at <= statement_timestamp() + interval '5 minutes' AND attempt < max_attempts))
	)`, installationID, kind, queueName).Scan(&live)
	return live, err
}
