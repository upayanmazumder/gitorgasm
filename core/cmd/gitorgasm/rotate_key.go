package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/db"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/rotationstore"
)

func runRotateKey(ctx context.Context, log *slog.Logger, args []string) error {
	flags := flag.NewFlagSet("rotate-key", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	batchSize := flags.Int("batch-size", 500, "maximum sessions rotated per transaction")
	dryRun := flags.Bool("dry-run", false, "report remaining sessions without writes")
	if err := flags.Parse(args); err != nil {
		return errors.New("usage: gitorgasm rotate-key [--batch-size 500] [--dry-run]")
	}
	if flags.NArg() != 0 || *batchSize <= 0 {
		return errors.New("rotate-key requires a positive batch size and no positional arguments")
	}
	cfg, err := config.Load(config.ModeRotateKey)
	if err != nil {
		return err
	}
	keyring, err := cfg.NewKeyring()
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, dbLimits(cfg, cfg.DBMaxConns))
	if err != nil {
		return errors.New("cannot connect to key rotation database")
	}
	defer pool.Close()
	if err := db.ValidateRotationRole(ctx, pool); err != nil {
		return err
	}
	if *dryRun {
		remaining, err := rotationstore.Count(ctx, pool, keyring.Version())
		if err != nil {
			return errors.New("cannot count sessions for key rotation")
		}
		log.Info("key rotation dry run", "remaining", remaining)
		return nil
	}
	var total int64
	for {
		rotated, err := rotationstore.RotateBatch(ctx, pool, keyring, *batchSize)
		if err != nil {
			return errors.New("session key rotation batch failed; no changes in the failed batch")
		}
		total += int64(rotated)
		remaining, err := rotationstore.Count(ctx, pool, keyring.Version())
		if err != nil {
			return errors.New("cannot count remaining sessions for key rotation")
		}
		if remaining == 0 {
			log.Info("key rotation complete", "rotated", total, "remaining", remaining)
			return nil
		}
		if rotated > 0 {
			log.Info("key rotation batch complete", "rotated", rotated, "remaining", remaining)
			continue
		}
		// SKIP LOCKED can yield no rows while refresh requests or another rotator hold them.
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
