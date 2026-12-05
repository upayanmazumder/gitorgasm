package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/upayanmazumder/gitorgasm/core/internal/obs"
)

// registerPoolMetrics exports pgx pool statistics on the process metrics endpoint.
func registerPoolMetrics(pools map[string]*pgxpool.Pool) error {
	for name, p := range pools {
		if err := prometheus.Register(obs.NewPoolCollector(name, p)); err != nil {
			return err
		}
	}
	return nil
}
