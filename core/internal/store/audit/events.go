package audit

import (
	"context"
	"encoding/json"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit/auditdb"
)

var queries = auditdb.New()

// AuditEvent is one security-relevant action.
type AuditEvent struct {
	ActorUserID    *int64
	InstallationID *int64
	Action         string
	Target         string
	RequestID      string
	Metadata       map[string]any
}

// Audit appends an audit event.
func Audit(ctx context.Context, q store.DBTX, e AuditEvent) error {
	meta, err := json.Marshal(e.Metadata)
	if err != nil {
		return err
	}
	if e.Metadata == nil {
		meta = []byte("{}")
	}
	return queries.InsertAuditEvent(ctx, q, auditdb.InsertAuditEventParams{
		ActorUserID: e.ActorUserID, InstallationID: e.InstallationID, Action: e.Action,
		Target: e.Target, RequestID: e.RequestID, Metadata: meta,
	})
}
