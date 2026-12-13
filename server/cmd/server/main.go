package main

import (
	"context"
	"crypto/tls"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"rmm.local/server/internal/agentpki"
	"rmm.local/server/internal/agents"
	"rmm.local/server/internal/auth"
	"rmm.local/server/internal/config"
	"rmm.local/server/internal/events"
	"rmm.local/server/internal/groups"
	"rmm.local/server/internal/httpapi"
	"rmm.local/server/internal/jobs"
	"rmm.local/server/internal/platform"
	"rmm.local/server/internal/telemetry"
	"rmm.local/server/migrations"
	"syscall"
	"time"
)

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, e := config.Load()
	if e != nil {
		return e
	}
	key := os.Getenv("JWT_SECRET")
	if len(key) < 32 {
		return errors.New("JWT_SECRET must be at least 32 bytes")
	}
	var authority *agentpki.Authority
	if cfg.AgentMTLS {
		authority, e = agentpki.Open(platform.Env("AGENT_CA_DIR", "/var/lib/station/agent-pki"))
		if e != nil {
			return e
		}
	}
	db, e := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if e != nil {
		return e
	}
	defer db.Close()
	opt, e := redis.ParseURL(os.Getenv("REDIS_URL"))
	if e != nil {
		return e
	}
	r := redis.NewClient(opt)
	defer r.Close()
	start, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if e = db.Ping(start); e != nil {
		return e
	}
	if e = r.Ping(start).Err(); e != nil {
		return e
	}
	if e = migrations.Apply(start, db); e != nil {
		return e
	}
	au := auth.Service{DB: db, Redis: r, Key: []byte(key), TTL: cfg.JWT}
	if pass := os.Getenv("ADMIN_PASSWORD"); pass != "" {
		if e = au.Bootstrap(start, platform.Env("ADMIN_USER", "admin"), pass); e != nil {
			return e
		}
	}
	bus := events.Bus{Redis: r}
	ag := agents.Service{DB: db, Redis: r, Bus: bus, TTL: cfg.Heartbeat}
	jo := jobs.Service{DB: db, Bus: bus}
	met := httpapi.NewMetrics()
	api := httpapi.API{Auth: au, Agents: ag, Telemetry: telemetry.Service{DB: db, Redis: r, Bus: bus, CacheTTL: cfg.TelemetryCache, CPUThreshold: cfg.CPU, RAMThreshold: cfg.RAM}, Groups: groups.Service{DB: db, Bus: bus}, Jobs: jo, Redis: r, Metrics: met, Root: ctx, Config: cfg, AgentCA: authority, AgentBinaries: os.Getenv("AGENT_BINARIES_DIR")}
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			c, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, err := db.Exec(c, `DELETE FROM telemetry WHERE received_at < now() - make_interval(days => $1)`, cfg.RetentionDays)
			cancel()
			if err != nil {
				slog.Warn("telemetry retention", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	go met.Collect(ctx, db, r, ag, jo)
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				c, cancel := context.WithTimeout(ctx, 4*time.Second)
				if e := ag.Sweep(c); e != nil {
					slog.Warn("presence sweep", "error", e)
				}
				if e := jo.Expire(c); e != nil {
					slog.Warn("job expiry", "error", e)
				}
				cancel()
			}
		}
	}()
	srv := &http.Server{Addr: platform.Env("HTTP_ADDR", ":8080"), Handler: api.Routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	metrics := &http.Server{Addr: platform.Env("METRICS_ADDR", ":9091"), Handler: promhttp.Handler(), ReadHeaderTimeout: 5 * time.Second}
	errs := make(chan error, 2)
	go func() { errs <- metrics.ListenAndServe() }()
	go func() {
		cert, key := os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY")
		if cert != "" && key != "" {
			errs <- srv.ListenAndServeTLS(cert, key)
		} else if cfg.ProxyIP != nil || !cfg.Secure {
			errs <- srv.ListenAndServe()
		} else {
			errs <- errors.New("TLS required; configure TLS_CERT/TLS_KEY or trusted reverse proxy")
		}
	}()
	select {
	case <-ctx.Done():
	case e = <-errs:
		stop()
	}
	shutdown, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	_ = srv.Shutdown(shutdown)
	_ = metrics.Shutdown(shutdown)
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
func main() {
	if e := run(); e != nil {
		slog.Error("server stopped", "error", e)
		os.Exit(1)
	}
}
