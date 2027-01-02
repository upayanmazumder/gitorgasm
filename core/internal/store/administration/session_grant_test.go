package administration

import (
	"crypto/sha256"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/administration/administrationdb"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// Each statement that only the API runs checks the session's grant itself, not only through row
// security: run without row security and without the grant, each one reads or writes no row.
func TestAPIStatementsNeedTheSessionGrant(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	var actor int64
	if err := owner.QueryRow(ctx, `INSERT INTO users (github_id, login) VALUES (1, 'owner') RETURNING id`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("session"))
	for _, statement := range []string{
		`INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization')`,
		`INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all')`,
		`INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at, session_grants_verified_at)
			VALUES ($1, $2, 1, '\x00'::bytea, now() + interval '1 hour', now())`,
		`INSERT INTO session_installations (session_id_hash, user_id, installation_id) VALUES ($1, $2, 10)`,
		`INSERT INTO administration_operations (id, installation_id, account_id, actor_user_id, session_hash, idempotency_key,
			fingerprint, kind, target_count, mode, payload)
			VALUES ('receipt-1', 10, 100, $2, $1, '00000000-0000-4000-8000-000000000001', $1, 'invite', 1, 'execute', '{}')`,
		`INSERT INTO administration_targets (operation_id, position, target_kind, target_ref, login)
			VALUES ('receipt-1', 0, 'login', 'first', 'First')`,
	} {
		var args []any
		if strings.Contains(statement, "$2") {
			args = []any{hash[:], actor}
		}
		if _, err := owner.Exec(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	read := func(tx pgx.Tx) int {
		rows, err := queries.ReadSessionOperation(ctx, tx, administrationdb.ReadSessionOperationParams{ID: "receipt-1", ActorUserID: actor, InstallationID: 10})
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if err := store.BindInstallation(ctx, tx, store.Principal{UserID: actor, SessionHash: hash[:]}, 10); err != nil {
			return err
		}
		if got := read(tx); got != 1 {
			t.Fatalf("read with the grant = %d rows, want 1", got)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM session_installations WHERE user_id = $1`, actor); err != nil {
			return err
		}
		if got := read(tx); got != 0 {
			t.Errorf("read without the grant = %d rows", got)
		}
		if n, err := queries.InsertTarget(ctx, tx, administrationdb.InsertTargetParams{
			OperationID: "receipt-1", ActorUserID: actor, Position: 1, TargetKind: "login", TargetRef: new("second"), Login: new("Second"),
		}); err != nil || n != 0 {
			t.Errorf("target insert without the grant = %d %v", n, err)
		}
		if n, err := queries.SetJobID(ctx, tx, administrationdb.SetJobIDParams{ID: "receipt-1", ActorUserID: actor, JobID: 1}); err != nil || n != 0 {
			t.Errorf("job ID without the grant = %d %v", n, err)
		}
		if err := queries.RequestCancellation(ctx, tx, administrationdb.RequestCancellationParams{ID: "receipt-1", ActorUserID: actor}); err != nil {
			return err
		}
		var cancelled bool
		if err := tx.QueryRow(ctx, `SELECT cancel_requested_at IS NOT NULL FROM administration_operations WHERE id = 'receipt-1'`).Scan(&cancelled); err != nil {
			return err
		}
		if cancelled {
			t.Error("cancellation without the grant was recorded")
		}
		// The worker's read needs no grant, so stopped work can still be finalized.
		if _, err := readOperation(ctx, tx, "receipt-1", actor, 10); err != nil {
			t.Errorf("worker read without the grant = %v", err)
		}
		return errRollback
	})
	if !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
}

var errRollback = errors.New("rollback")
