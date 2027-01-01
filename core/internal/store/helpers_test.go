package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestScoringInputLockTimeoutIsBusyAndPerInstallation(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	holder, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if err := store.LockScoringInput(ctx, holder, 10); err != nil {
		t.Fatal(err)
	}
	lock := func(installationID int64) error {
		return pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '50ms'`); err != nil {
				return err
			}
			return store.LockScoringInput(ctx, tx, installationID)
		})
	}
	err = lock(10)
	var postgres *pgconn.PgError
	if !errors.Is(err, store.ErrScoringInputBusy) || !errors.As(err, &postgres) || postgres.Code != "55P03" {
		t.Fatalf("held lock = %v, want busy wrapping 55P03", err)
	}
	if err := lock(20); err != nil {
		t.Fatalf("other installation = %v", err)
	}
}
