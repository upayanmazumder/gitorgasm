package main

import (
	"context"
	"log/slog"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/db"
)

func runMigrate(ctx context.Context, log *slog.Logger) error {
	cfg, err := config.Load(config.ModeMigrate)
	if err != nil {
		return err
	}
	// Migrations may run long, but lock waits must fail before blocking live traffic.
	// One connection holds the migration lock; goose holds a second for its own lock.
	pool, err := db.Open(ctx, cfg.DatabaseURL, db.Limits{MaxConns: 3, LockTimeout: cfg.DBLockTimeout})
	if err != nil {
		return err
	}
	defer pool.Close()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	err = db.ProvisionRoles(ctx, conn.Conn(), db.RolePasswords{})
	conn.Release()
	if err != nil {
		return err
	}
	return db.Migrate(ctx, pool, log)
}
