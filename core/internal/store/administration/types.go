// Package administration stores durable, actor-scoped organization administration receipts.
package administration

import (
	"encoding/json"
	"errors"
	"time"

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
