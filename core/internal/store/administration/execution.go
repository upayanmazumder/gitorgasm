package administration

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

var errInvalidTransition = errors.New("invalid administration state transition")

// Execution is worker-only metadata. Authorization bindings must never be serialized
// into public receipts, job arguments, audit metadata, or logs.
type Execution struct {
	Operation
	InstallationID int64  `json:"-"`
	AccountID      int64  `json:"-"`
	ActorUserID    int64  `json:"-"`
	SessionHash    []byte `json:"-"`
	Organization   string `json:"-"`
}

// LoadExecution intentionally does not require a current grant: the worker must be
// able to finalize stopped work after access or a session has been revoked. It does
// not authorize GitHub actions; the same live Authorizer used by HTTP gates those.
func LoadExecution(ctx context.Context, q store.DBTX, id string) (Execution, error) {
	var execution Execution
	err := q.QueryRow(ctx, `SELECT o.installation_id, o.account_id, o.actor_user_id, o.session_hash, a.login
		FROM administration_operations o
		JOIN installations i ON i.github_id = o.installation_id
		JOIN accounts a ON a.github_id = i.account_id
		WHERE o.id = $1`, id).Scan(&execution.InstallationID, &execution.AccountID, &execution.ActorUserID,
		&execution.SessionHash, &execution.Organization)
	if errors.Is(err, pgx.ErrNoRows) {
		return Execution{}, store.ErrNotFound
	}
	if err != nil {
		return Execution{}, err
	}
	execution.Operation, err = readOperation(ctx, q, rawView, `o.id = $1`, []any{id}, false)
	return execution, err
}

// ClaimOperation never reclaims running work. The worker holds its installation advisory
// lock and interrupts an unexpected running receipt rather than replaying writes.
func ClaimOperation(ctx context.Context, q store.DBTX, id string) (bool, error) {
	tag, err := q.Exec(ctx, `UPDATE administration_operations
		SET status = CASE WHEN mode = 'plan' THEN 'planning' ELSE 'running' END, started_at = now()
		WHERE id = $1 AND status = 'queued' AND cancel_requested_at IS NULL`, id)
	return tag.RowsAffected() == 1, err
}

// StartTarget persists the write boundary before the caller sends any GitHub mutation.
func StartTarget(ctx context.Context, q store.DBTX, id string, position int) error {
	tag, err := q.Exec(ctx, `WITH operation AS (
		SELECT id FROM administration_operations
		WHERE id = $1 AND status = 'running' AND mode = 'execute'
			AND cancel_requested_at IS NULL FOR UPDATE
	)
	UPDATE administration_targets t SET status = 'running'
	FROM operation o WHERE t.operation_id = o.id AND t.position = $2 AND t.status = 'queued'`, id, position)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errInvalidTransition
	}
	return nil
}

// FinishTarget also accepts queued targets, because prechecks can determine a safe
// unchanged/failed outcome without attempting a write. A terminal result is immutable.
func FinishTarget(ctx context.Context, q store.DBTX, id string, position int, status, code string, resultID *int64, resultSlug *string) error {
	if !validOutcome(status, code) {
		return errInvalidTransition
	}
	tag, err := q.Exec(ctx, `WITH operation AS (
		SELECT id, actor_user_id, installation_id, kind FROM administration_operations
		WHERE id = $1 AND status = 'running' AND mode = 'execute' FOR UPDATE
	), changed AS (
		UPDATE administration_targets t SET status = $3, code = $4, result_id = $5, result_slug = $6
		FROM operation o WHERE t.operation_id = o.id AND t.position = $2 AND t.status IN ('queued', 'running')
			AND ($3 <> 'unknown' OR t.status = 'running')
		RETURNING t.position, t.status, t.code
	)
	INSERT INTO audit_events (actor_user_id, installation_id, action, target, metadata)
	SELECT o.actor_user_id, o.installation_id, 'organization.administration_item',
		'administration_operation:' || o.id,
		jsonb_build_object('position', t.position, 'kind', o.kind, 'status', t.status, 'code', t.code)
	FROM operation o CROSS JOIN changed t`, id, position, status, code, resultID, resultSlug)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errInvalidTransition
	}
	return nil
}

// FinalizeOperation updates the receipt and unfinished targets in one statement,
// serialized with target transitions by the operation row lock. Completed target
// outcomes are retained even when the worker loses permission or is interrupted.
func FinalizeOperation(ctx context.Context, q store.DBTX, id, status, remainingCode string) error {
	if status != "completed" && status != "interrupted" {
		return errInvalidTransition
	}
	if remainingCode == "" {
		remainingCode = "interrupted"
	}
	if OutcomeMessage(remainingCode) == "" {
		return errInvalidTransition
	}
	tag, err := q.Exec(ctx, `WITH locked AS (
		SELECT id, status, kind, actor_user_id, installation_id FROM administration_operations WHERE id = $1 FOR UPDATE
	), eligible AS (
		SELECT * FROM locked WHERE status IN ('queued', 'planning', 'running', 'ready')
		AND ($2 = 'interrupted' OR (status = 'running' AND NOT EXISTS (
			SELECT 1 FROM administration_targets WHERE operation_id = $1 AND status IN ('queued', 'running')
		)))
	), remaining AS (
		UPDATE administration_targets t SET
			status = CASE WHEN t.status = 'running' THEN 'unknown' ELSE 'not_attempted' END,
			code = CASE WHEN t.status = 'running' THEN 'outcome_unknown' ELSE $3 END
		FROM eligible e WHERE t.operation_id = e.id AND $2 = 'interrupted' AND t.status IN ('queued', 'running')
		RETURNING t.position, t.status, t.code
	), item_audits AS (
		INSERT INTO audit_events (actor_user_id, installation_id, action, target, metadata)
		SELECT e.actor_user_id, e.installation_id, 'organization.administration_item',
			'administration_operation:' || e.id,
			jsonb_build_object('position', t.position, 'kind', e.kind, 'status', t.status, 'code', t.code)
		FROM eligible e CROSS JOIN remaining t
	), finished AS (
		UPDATE administration_operations o SET status = $2, completed_at = now()
		FROM eligible e WHERE o.id = e.id
		RETURNING o.id, o.kind, o.actor_user_id, o.installation_id
	)
	INSERT INTO audit_events (actor_user_id, installation_id, action, target, metadata)
	SELECT actor_user_id, installation_id, 'organization.administration_completed',
		'administration_operation:' || id, jsonb_build_object('kind', kind, 'status', $2::text)
	FROM finished`, id, status, remainingCode)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	var existing string
	err = q.QueryRow(ctx, `SELECT status FROM administration_operations WHERE id = $1`, id).Scan(&existing)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	if err != nil {
		return err
	}
	if existing == status {
		return nil
	}
	return errInvalidTransition
}

// CancellationRequested is checked before each target and after a lost StartTarget race.
func CancellationRequested(ctx context.Context, q store.DBTX, id string) (bool, error) {
	var requested bool
	err := q.QueryRow(ctx, `SELECT cancel_requested_at IS NOT NULL FROM administration_operations WHERE id = $1`, id).Scan(&requested)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, store.ErrNotFound
	}
	return requested, err
}

// SetPrediction records only advisory prechecks, never an actual write or target audit.
func SetPrediction(ctx context.Context, q store.DBTX, id string, position int, status, code string) error {
	if !validOutcome(status, code) {
		return errInvalidTransition
	}
	tag, err := q.Exec(ctx, `WITH operation AS (
		SELECT id FROM administration_operations WHERE id = $1 AND status = 'planning'
			AND mode = 'plan' AND cancel_requested_at IS NULL FOR UPDATE
	)
	UPDATE administration_targets t SET predicted_status = $3, predicted_code = $4
	FROM operation o WHERE t.operation_id = o.id AND t.position = $2
		AND t.status = 'queued' AND t.predicted_status IS NULL`, id, position, status, code)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errInvalidTransition
	}
	return nil
}

// MarkPlanReady freezes the plan after every target has a prediction. Ready plans
// are terminal for their River job and do not reserve an outstanding operation slot.
func MarkPlanReady(ctx context.Context, q store.DBTX, id string) error {
	tag, err := q.Exec(ctx, `WITH locked AS (
		SELECT id FROM administration_operations WHERE id = $1 FOR UPDATE
	), prepared AS (
		UPDATE administration_operations o SET status = 'ready', completed_at = now(),
			plan_expires_at = now() + interval '1 hour'
		FROM locked l WHERE o.id = l.id AND o.mode = 'plan' AND o.status = 'planning'
			AND o.cancel_requested_at IS NULL AND NOT EXISTS (
				SELECT 1 FROM administration_targets t WHERE t.operation_id = o.id
					AND (t.predicted_status IS NULL OR t.predicted_code IS NULL)
			)
		RETURNING o.id, o.actor_user_id, o.installation_id, o.kind
	)
	INSERT INTO audit_events (actor_user_id, installation_id, action, target, metadata)
	SELECT actor_user_id, installation_id, 'organization.administration_planned',
		'administration_operation:' || id, jsonb_build_object('kind', kind, 'status', 'ready')
	FROM prepared`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errInvalidTransition
	}
	return nil
}

func validOutcome(status, code string) bool {
	return terminalTargetStatus(status) && OutcomeMessage(code) != "" &&
		(status != "unknown" || code == "outcome_unknown" || code == "membership_changed")
}

func terminalTargetStatus(status string) bool {
	switch status {
	case "succeeded", "invited", "unchanged", "failed", "unknown", "not_attempted":
		return true
	default:
		return false
	}
}
