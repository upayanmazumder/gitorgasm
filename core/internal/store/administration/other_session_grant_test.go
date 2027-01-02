package administration

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/administration/administrationdb"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A second session of the same user that holds no grant reads and writes nothing, also without
// row security: each API statement checks the bound session's own grant, not any session's.
func TestAPIStatementsIgnoreAnotherSessionsGrant(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	var actor int64
	if err := owner.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (1, 'owner') RETURNING id`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization')`,
		`INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all')`,
	} {
		if _, err := owner.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	granted := testdb.Session(t, owner, actor, 10)
	other := testdb.Session(t, owner, actor)
	if _, err := owner.Exec(ctx, `INSERT INTO administration_operations (id, installation_id, account_id, actor_user_id, session_hash,
		idempotency_key, fingerprint, kind, target_count, mode, payload)
		VALUES ('receipt-1', 10, 100, $2, $1, '00000000-0000-4000-8000-000000000001', $1, 'invite', 1, 'execute', '{}')`,
		granted.SessionHash, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO administration_targets (operation_id, position, target_kind, target_ref, login)
		VALUES ('receipt-1', 0, 'login', 'first', 'First')`); err != nil {
		t.Fatal(err)
	}
	// The owner connection has no row security, so only the statements themselves can refuse.
	err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if err := store.BindInstallation(ctx, tx, other, 10); err != nil {
			return err
		}
		if rows, err := queries.ReadSessionOperation(ctx, tx, administrationdb.ReadSessionOperationParams{ID: "receipt-1", ActorUserID: actor, InstallationID: 10}); err != nil || len(rows) != 0 {
			t.Errorf("read by a session without the grant = %d rows %v", len(rows), err)
		}
		if found, err := queries.HasIdempotencyKey(ctx, tx, administrationdb.HasIdempotencyKeyParams{ActorUserID: actor, InstallationID: 10,
			IdempotencyKey: "00000000-0000-4000-8000-000000000001"}); err != nil || found {
			t.Errorf("idempotency key seen by a session without the grant = %v %v", found, err)
		}
		if _, err := queries.LockOperationForCancel(ctx, tx, administrationdb.LockOperationForCancelParams{ID: "receipt-1", ActorUserID: actor, InstallationID: 10}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("cancel lock by a session without the grant = %v, want no row", err)
		}
		if n, err := queries.InsertTarget(ctx, tx, administrationdb.InsertTargetParams{
			OperationID: "receipt-1", ActorUserID: actor, Position: 1, TargetKind: "login", TargetRef: new("second"), Login: new("Second"),
		}); err != nil || n != 0 {
			t.Errorf("target insert by a session without the grant = %d %v", n, err)
		}
		if n, err := queries.SetJobID(ctx, tx, administrationdb.SetJobIDParams{ID: "receipt-1", ActorUserID: actor, JobID: 1}); err != nil || n != 0 {
			t.Errorf("job ID by a session without the grant = %d %v", n, err)
		}
		if err := queries.RequestCancellation(ctx, tx, administrationdb.RequestCancellationParams{ID: "receipt-1", ActorUserID: actor}); err != nil {
			return err
		}
		var cancelled bool
		if err := tx.QueryRow(ctx, `SELECT cancel_requested_at IS NOT NULL FROM administration_operations WHERE id = 'receipt-1'`).Scan(&cancelled); err != nil {
			return err
		}
		if cancelled {
			t.Error("cancellation by a session without the grant was recorded")
		}
		return errRollback
	})
	if !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
}
