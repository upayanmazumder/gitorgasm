package obs

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

type poolCollector struct {
	pool                                        *pgxpool.Pool
	acquired, idle, max, emptyAcquire, waitTime *prometheus.Desc
}

// NewPoolCollector exports pgx pool statistics labelled pool=name (api, system or worker).
func NewPoolCollector(name string, p *pgxpool.Pool) prometheus.Collector {
	labels := prometheus.Labels{"pool": name}
	desc := func(metric, help string) *prometheus.Desc {
		return prometheus.NewDesc("gitorgasm_db_pool_"+metric, help, nil, labels)
	}
	return &poolCollector{
		pool:         p,
		acquired:     desc("acquired_conns", "Connections currently checked out of the pool."),
		idle:         desc("idle_conns", "Idle connections in the pool."),
		max:          desc("max_conns", "Maximum size of the pool."),
		emptyAcquire: desc("empty_acquire_total", "Acquires that waited because the pool was empty."),
		waitTime:     desc("acquire_wait_seconds_total", "Total time spent waiting for a connection."),
	}
}

func (c *poolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.acquired
	ch <- c.idle
	ch <- c.max
	ch <- c.emptyAcquire
	ch <- c.waitTime
}

func (c *poolCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.pool.Stat()
	ch <- prometheus.MustNewConstMetric(c.acquired, prometheus.GaugeValue, float64(s.AcquiredConns()))
	ch <- prometheus.MustNewConstMetric(c.idle, prometheus.GaugeValue, float64(s.IdleConns()))
	ch <- prometheus.MustNewConstMetric(c.max, prometheus.GaugeValue, float64(s.MaxConns()))
	ch <- prometheus.MustNewConstMetric(c.emptyAcquire, prometheus.CounterValue, float64(s.EmptyAcquireCount()))
	ch <- prometheus.MustNewConstMetric(c.waitTime, prometheus.CounterValue, s.EmptyAcquireWaitTime().Seconds())
}
