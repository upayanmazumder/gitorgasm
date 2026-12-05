package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/db"
)

// serve starts servers, then runs start (when non-nil) so health endpoints answer while
// start runs. It waits until ctx is cancelled or a server fails, then drains within timeout.
func serve(ctx context.Context, log *slog.Logger, timeout time.Duration, servers []*http.Server, start, onStop func(context.Context) error) error {
	errCh := make(chan error, len(servers))
	for _, s := range servers {
		log.Info("listening", "addr", s.Addr)
		go func() {
			if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}()
	}
	var runErr error
	if start != nil {
		runErr = start(ctx)
	}
	if runErr == nil {
		select {
		case <-ctx.Done():
		case runErr = <-errCh:
		}
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	errs := []error{runErr}
	for _, s := range servers {
		errs = append(errs, s.Shutdown(shutdownCtx))
	}
	errs = append(errs, onStop(shutdownCtx))
	return errors.Join(errs...)
}

func dbLimits(cfg *config.Config, maxConns int32) db.Limits {
	return db.Limits{
		MaxConns:         maxConns,
		StatementTimeout: cfg.DBStatementTimeout,
		LockTimeout:      cfg.DBLockTimeout,
		IdleInTxTimeout:  cfg.DBIdleInTxTimeout,
	}
}
