package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	PublicURL                          string
	ProxyIP                            net.IP
	Secure                             bool
	JWT, Heartbeat, TelemetryCache     time.Duration
	RetentionDays, UserRate, AgentRate int
	CPU, RAM                           float64
}

func Load() (Config, error) {
	var c Config
	var e error
	c.PublicURL = strings.TrimRight(os.Getenv("PUBLIC_URL"), "/")
	u, e := url.Parse(c.PublicURL)
	if e != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return c, fmt.Errorf("PUBLIC_URL must be an origin")
	}
	c.Secure = u.Scheme == "https"
	if !c.Secure && (u.Scheme != "http" || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1")) {
		return c, fmt.Errorf("public deployment requires HTTPS")
	}
	if p := os.Getenv("TRUSTED_PROXY_IP"); p != "" {
		c.ProxyIP = net.ParseIP(p)
		if c.ProxyIP == nil {
			return c, fmt.Errorf("invalid TRUSTED_PROXY_IP")
		}
	}
	n := func(k string, d, lo, hi int) int {
		v := os.Getenv(k)
		if v == "" {
			return d
		}
		i, err := strconv.Atoi(v)
		if err != nil || i < lo || i > hi {
			e = fmt.Errorf("invalid %s (allowed %d..%d)", k, lo, hi)
			return d
		}
		return i
	}
	c.JWT = time.Duration(n("JWT_MINUTES", 60, 5, 1440)) * time.Minute
	c.Heartbeat = time.Duration(n("HEARTBEAT_SECONDS", 90, 60, 600)) * time.Second
	c.TelemetryCache = time.Duration(n("TELEMETRY_CACHE_SECONDS", 300, 30, 3600)) * time.Second
	c.RetentionDays = n("TELEMETRY_RETENTION_DAYS", 30, 1, 3650)
	c.CPU = float64(n("ALERT_CPU_PERCENT", 90, 1, 100))
	c.RAM = float64(n("ALERT_RAM_PERCENT", 90, 1, 100))
	c.UserRate = n("USER_RATE_PER_MINUTE", 240, 30, 10000)
	c.AgentRate = n("AGENT_RATE_PER_MINUTE", 120, 30, 10000)
	return c, e
}
