package httpapi

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
	"rmm.local/server/internal/agents"
	"rmm.local/server/internal/jobs"
	"time"
)

type Metrics struct {
	WS, SSE                 prometheus.Gauge
	Connections, Reconnects prometheus.Counter
	Requests                *prometheus.HistogramVec
	Errors                  *prometheus.CounterVec
	Online                  prometheus.Gauge
	Jobs, Up                *prometheus.GaugeVec
}

func NewMetrics() *Metrics {
	m := &Metrics{WS: prometheus.NewGauge(prometheus.GaugeOpts{Name: "rmm_websocket_connections"}), SSE: prometheus.NewGauge(prometheus.GaugeOpts{Name: "rmm_sse_connections"}), Connections: prometheus.NewCounter(prometheus.CounterOpts{Name: "rmm_agent_connections_total"}), Reconnects: prometheus.NewCounter(prometheus.CounterOpts{Name: "rmm_agent_reconnections_total"}), Requests: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "rmm_http_request_duration_seconds", Buckets: prometheus.DefBuckets}, []string{"method", "route"}), Errors: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "rmm_http_requests_total"}, []string{"status", "route"}), Online: prometheus.NewGauge(prometheus.GaugeOpts{Name: "rmm_agents_online"}), Jobs: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "rmm_job_targets"}, []string{"state"}), Up: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "rmm_dependency_up"}, []string{"dependency"})}
	prometheus.MustRegister(m.WS, m.SSE, m.Connections, m.Reconnects, m.Requests, m.Errors, m.Online, m.Jobs, m.Up)
	return m
}
func (m *Metrics) Collect(ctx context.Context, db *pgxpool.Pool, r *redis.Client, a agents.Service, j jobs.Service) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		c, cancel := context.WithTimeout(ctx, 4*time.Second)
		if db.Ping(c) == nil {
			m.Up.WithLabelValues("postgres").Set(1)
		} else {
			m.Up.WithLabelValues("postgres").Set(0)
		}
		if r.Ping(c).Err() == nil {
			m.Up.WithLabelValues("redis").Set(1)
		} else {
			m.Up.WithLabelValues("redis").Set(0)
		}
		if n, e := a.CountOnline(c); e == nil {
			m.Online.Set(float64(n))
		}
		if counts, e := j.Counts(c); e == nil {
			for _, k := range []string{"queued", "leased", "running", "succeeded", "failed", "timed_out", "cancelled"} {
				m.Jobs.WithLabelValues(k).Set(float64(counts[k]))
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
