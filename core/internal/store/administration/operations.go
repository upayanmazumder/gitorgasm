// Package administration stores durable, actor-scoped organization administration receipts.
package administration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/administration/administrationdb"
)

var queries = administrationdb.New()

var ErrIdempotencyConflict = errors.New("idempotency key already used for another request")

// Outstanding queued, planning, or running operations are capped so one tenant cannot build a backlog
// that delays every other tenant in the shared administration queue.
const (
	MaxOutstandingPerActor        = 3
	MaxOutstandingPerInstallation = 5
)

// ErrOperationLimit reports that the actor or installation already has too many outstanding operations.
var ErrOperationLimit = errors.New("too many outstanding administration operations")

// NewOperation contains intent and a non-secret session binding, never a user token.
type NewOperation struct {
	ID             string
	InstallationID int64
	AccountID      int64
	ActorUserID    int64
	SessionHash    []byte
	IdempotencyKey string
	Fingerprint    []byte
	Kind           string
	Mode           string
	PlanOf         *string
	Payload        json.RawMessage
	TeamSlug       string
	Role           string
	Targets        []TargetInput
}

// TargetInput is canonical intent, independent of predicted or actual outcomes.
type TargetInput struct {
	Kind  string
	Ref   string
	Login *string
}

type OperationSummary struct {
	ID                string     `json:"id"`
	Kind              string     `json:"kind"`
	Mode              string     `json:"mode"`
	PlanOf            *string    `json:"plan_of"`
	PlanExpiresAt     *time.Time `json:"plan_expires_at"`
	CancelRequestedAt *time.Time `json:"cancel_requested_at"`
	Status            string     `json:"status"`
	TeamSlug          *string    `json:"team_slug"`
	Role              *string    `json:"role"`
	TargetCount       int        `json:"target_count"`
	CreatedAt         time.Time  `json:"created_at"`
	CompletedAt       *time.Time `json:"completed_at"`
}

type TargetResult struct {
	TargetKind      string  `json:"target_kind"`
	TargetRef       string  `json:"target_ref"`
	Login           *string `json:"login"`
	Status          string  `json:"status"`
	Code            *string `json:"code"`
	Message         *string `json:"message"`
	PredictedStatus *string `json:"predicted_status"`
	PredictedCode   *string `json:"predicted_code"`
	ResultID        *int64  `json:"result_id"`
	ResultSlug      *string `json:"result_slug"`
}

type Operation struct {
	OperationSummary
	Payload json.RawMessage `json:"payload"`
	Results []TargetResult  `json:"results"`
}

const publicScope = `
	JOIN installations i ON i.github_id = o.installation_id
		AND i.account_id = o.account_id AND i.deleted_at IS NULL
	JOIN user_installations ui ON ui.installation_id = o.installation_id
		AND ui.user_id = o.actor_user_id`

// A missing, terminal, or abandoned job can never leave a publicly active receipt.
// This is a SELECT-only projection: a read must not race the worker by mutating progress.
const interruptedView = `
	LEFT JOIN river_job j ON j.id = o.river_job_id
	CROSS JOIN LATERAL (
		SELECT o.status IN ('queued', 'planning', 'running') AND (
			j.id IS NULL OR j.state IN ('cancelled', 'completed', 'discarded') OR
			(j.state = 'running' AND
				COALESCE(j.attempted_at, o.started_at, o.created_at) < now() - interval '30 minutes')
		) AS interrupted
	) stopped
	CROSS JOIN LATERAL (
		SELECT CASE WHEN stopped.interrupted THEN 'interrupted' ELSE o.status END AS status,
			CASE WHEN stopped.interrupted THEN
				COALESCE(j.finalized_at,
					CASE WHEN j.state = 'running' THEN COALESCE(j.attempted_at, o.started_at, o.created_at) + interval '30 minutes' END,
					o.started_at, o.created_at)
			ELSE o.completed_at END AS completed_at
	) receipt`

const summaryColumns = `o.id, o.kind, receipt.status, o.team_slug, o.role,
	o.target_count, o.created_at, receipt.completed_at, o.mode, o.plan_of,
	o.plan_expires_at, o.cancel_requested_at`

// InsertOperation participates in the caller's enqueue transaction. The unique index
// serializes concurrent same-key submissions; the second statement sees the committed
// winner at PostgreSQL's normal READ COMMITTED isolation level.
// The returned receipt is durable state, without the interrupted projection: a newly
// created operation does not have its transactional River job attached yet.
func InsertOperation(ctx context.Context, tx pgx.Tx, in NewOperation) (Operation, bool, error) {
	key := strings.ToLower(in.IdempotencyKey)
	if in.Mode != "plan" && in.Mode != "execute" {
		return Operation{}, false, errInvalidTransition
	}
	if len(in.Payload) == 0 {
		in.Payload = json.RawMessage(`{}`)
	}
	for _, target := range in.Targets {
		if target.Ref == "" {
			return Operation{}, false, errInvalidTransition
		}
	}
	// Serialize submissions per actor and per installation so the cap check below cannot race.
	// Fixed order (actor, then installation) rules out lock cycles between submitters.
	// sqlc cannot express: pg_advisory_xact_lock calls.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:administration:submit:actor:' || $1::bigint::text, 0)),
		pg_advisory_xact_lock(hashtextextended('gitorgasm:administration:submit:installation:' || $2::bigint::text, 0))`,
		in.ActorUserID, in.InstallationID); err != nil {
		return Operation{}, false, err
	}
	id, err := queries.InsertOperation(ctx, tx, administrationdb.InsertOperationParams{
		ID: in.ID, SessionHash: in.SessionHash, IdempotencyKey: key, Fingerprint: in.Fingerprint,
		Kind: in.Kind, TeamSlug: in.TeamSlug, Role: in.Role, TargetCount: position32(len(in.Targets)),
		Mode: in.Mode, PlanOf: in.PlanOf, Payload: in.Payload,
		ActorUserID: in.ActorUserID, InstallationID: in.InstallationID, AccountID: in.AccountID,
	})
	created := err == nil
	if errors.Is(err, pgx.ErrNoRows) {
		existing, err := queries.LockOperationByIdempotencyKey(ctx, tx, administrationdb.LockOperationByIdempotencyKeyParams{
			ActorUserID: in.ActorUserID, InstallationID: in.InstallationID, IdempotencyKey: key, AccountID: in.AccountID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return Operation{}, false, store.ErrNotFound
		}
		if err != nil {
			return Operation{}, false, err
		}
		if !bytes.Equal(existing.Fingerprint, in.Fingerprint) {
			return Operation{}, false, ErrIdempotencyConflict
		}
		id = existing.ID
	} else if err != nil {
		return Operation{}, false, err
	}
	if created {
		if err := checkOutstanding(ctx, tx, in.ActorUserID, in.InstallationID, id); err != nil {
			return Operation{}, false, err
		}
		for position, target := range in.Targets {
			if err := queries.InsertTarget(ctx, tx, administrationdb.InsertTargetParams{
				OperationID: id, Position: int32(position), TargetKind: target.Kind, TargetRef: &target.Ref, Login: target.Login,
			}); err != nil {
				return Operation{}, false, err
			}
		}
	}
	op, err := readOperation(ctx, tx, id)
	return op, created, err
}

// checkOutstanding uses a boolean-only definer guard: receipt RLS deliberately
// hides other actors, but their live jobs must still consume installation slots.
// InsertOperation already holds the actor/installation submission locks.
func checkOutstanding(ctx context.Context, q store.DBTX, actorUserID, installationID int64, self string) error {
	allowed, err := queries.HasCapacity(ctx, q, administrationdb.HasCapacityParams{
		ActorUserID: actorUserID, InstallationID: installationID, Self: self,
	})
	if err != nil {
		return err
	}
	if !allowed {
		return ErrOperationLimit
	}
	return nil
}

// SetJobID is called after InsertTx and before the submission transaction commits.
func SetJobID(ctx context.Context, q store.DBTX, id string, jobID int64) error {
	n, err := queries.SetJobID(ctx, q, administrationdb.SetJobIDParams{ID: id, JobID: jobID})
	if err != nil {
		return err
	}
	if n != 1 {
		return errInvalidTransition
	}
	return nil
}

// HasIdempotencyKey avoids upstream resource revalidation for an existing receipt.
// InsertOperation still owns atomic fingerprint comparison and enqueue uniqueness.
func HasIdempotencyKey(ctx context.Context, q store.DBTX, actorUserID, installationID int64, key string) (bool, error) {
	return queries.HasIdempotencyKey(ctx, q, administrationdb.HasIdempotencyKeyParams{
		ActorUserID: actorUserID, InstallationID: installationID, IdempotencyKey: strings.ToLower(key),
	})
}

// GetOperation reads one actor-scoped receipt with the interrupted projection.
// One statement covers the summary and targets, so progress cannot produce a completed
// summary paired with an older, unfinished result snapshot.
func GetOperation(ctx context.Context, q store.DBTX, actorUserID, installationID int64, id string) (Operation, error) {
	// sqlc cannot express: river_job is not in the migrations schema.
	rows, err := q.Query(ctx, `SELECT `+summaryColumns+`, o.payload,
		t.target_kind, COALESCE(t.target_ref, lower(t.login)), t.login,
		CASE WHEN stopped.interrupted AND t.status = 'running' THEN 'unknown'
			WHEN stopped.interrupted AND t.status = 'queued' THEN 'not_attempted' ELSE t.status END,
		CASE WHEN stopped.interrupted AND t.status = 'running' THEN 'outcome_unknown'
			WHEN stopped.interrupted AND t.status = 'queued' THEN 'interrupted' ELSE t.code END,
		t.predicted_status, t.predicted_code, t.result_id, t.result_slug
		FROM administration_operations o`+publicScope+interruptedView+`
		JOIN administration_targets t ON t.operation_id = o.id
		WHERE o.actor_user_id = $1 AND o.installation_id = $2 AND o.id = $3 ORDER BY t.position`,
		actorUserID, installationID, id)
	if err != nil {
		return Operation{}, err
	}
	defer rows.Close()
	op := Operation{Results: make([]TargetResult, 0, 50)}
	for rows.Next() {
		var target TargetResult
		if err := rows.Scan(&op.ID, &op.Kind, &op.Status, &op.TeamSlug, &op.Role,
			&op.TargetCount, &op.CreatedAt, &op.CompletedAt, &op.Mode, &op.PlanOf,
			&op.PlanExpiresAt, &op.CancelRequestedAt, &op.Payload,
			&target.TargetKind, &target.TargetRef, &target.Login, &target.Status, &target.Code,
			&target.PredictedStatus, &target.PredictedCode, &target.ResultID, &target.ResultSlug); err != nil {
			return Operation{}, err
		}
		op.Results = append(op.Results, withMessage(target))
	}
	if err := rows.Err(); err != nil {
		return Operation{}, err
	}
	if len(op.Results) == 0 {
		return Operation{}, store.ErrNotFound
	}
	return op, nil
}

// readOperation reads the durable receipt without the interrupted projection, in one
// statement for the same snapshot reason as GetOperation.
func readOperation(ctx context.Context, q store.DBTX, id string) (Operation, error) {
	rows, err := queries.ReadRawOperation(ctx, q, id)
	if err != nil {
		return Operation{}, err
	}
	if len(rows) == 0 {
		return Operation{}, store.ErrNotFound
	}
	first := rows[0]
	op := Operation{
		ID: first.ID, Kind: first.Kind, Mode: first.Mode, PlanOf: first.PlanOf,
		PlanExpiresAt: first.PlanExpiresAt, CancelRequestedAt: first.CancelRequestedAt,
		Status: first.Status, TeamSlug: first.TeamSlug, Role: first.Role,
		TargetCount: int(first.TargetCount), CreatedAt: first.CreatedAt, CompletedAt: first.CompletedAt,
		Payload: first.Payload,
		Results: make([]TargetResult, 0, len(rows)),
	}
	for _, row := range rows {
		op.Results = append(op.Results, withMessage(TargetResult{
			TargetKind: row.TargetKind, TargetRef: row.TargetRef, Login: row.Login,
			Status: row.TargetStatus, Code: row.TargetCode,
			PredictedStatus: row.PredictedStatus, PredictedCode: row.PredictedCode,
			ResultID: row.ResultID, ResultSlug: row.ResultSlug,
		}))
	}
	return op, nil
}

func withMessage(target TargetResult) TargetResult {
	if target.Code != nil {
		message := TargetMessage(target.Status, *target.Code)
		target.Message = &message
	}
	return target
}

// ListOperations returns one page of the actor's summaries, newest first, with the total count.
func ListOperations(ctx context.Context, q store.DBTX, actorUserID, installationID int64, offset, limit int) ([]OperationSummary, int64, error) {
	// sqlc cannot express: river_job is not in the migrations schema.
	operations, total, err := store.QueryPage(ctx, q, `SELECT `+summaryColumns+`, count(*) OVER ()
		FROM administration_operations o`+publicScope+interruptedView+`
		WHERE o.actor_user_id = $1 AND o.installation_id = $2
		ORDER BY o.created_at DESC, o.id DESC OFFSET $3 LIMIT $4`, offset, limit,
		func(row pgx.CollectableRow) (OperationSummary, int64, error) {
			var op OperationSummary
			var total int64
			err := row.Scan(&op.ID, &op.Kind, &op.Status, &op.TeamSlug, &op.Role,
				&op.TargetCount, &op.CreatedAt, &op.CompletedAt, &op.Mode, &op.PlanOf,
				&op.PlanExpiresAt, &op.CancelRequestedAt, &total)
			return op, total, err
		}, actorUserID, installationID)
	if err != nil {
		return nil, 0, err
	}
	if operations == nil {
		operations = []OperationSummary{}
	}
	return operations, total, nil
}
