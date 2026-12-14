package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"
	"io"
	"log/slog"
	"net"
	"net/http"
	"rmm.local/server/internal/agentpki"
	"rmm.local/server/internal/agents"
	"rmm.local/server/internal/auth"
	"rmm.local/server/internal/config"
	"rmm.local/server/internal/events"
	"rmm.local/server/internal/groups"
	"rmm.local/server/internal/jobs"
	"rmm.local/server/internal/platform"
	"rmm.local/server/internal/share"
	"rmm.local/server/internal/telemetry"
	"rmm.local/server/internal/webui"
	"strconv"
	"strings"
	"time"
)

type API struct {
	Auth          auth.Service
	Agents        agents.Service
	Telemetry     telemetry.Service
	Groups        groups.Service
	Jobs          jobs.Service
	Redis         *redis.Client
	Metrics       *Metrics
	Root          context.Context
	Config        config.Config
	AgentCA       *agentpki.Authority
	AgentBinaries string
	Share         *share.Broker
}
type handler func(http.ResponseWriter, *http.Request, *auth.Claims)

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, e error) {
	status := 500
	msg := "internal error"
	var pe *pgconn.PgError
	switch {
	case errors.Is(e, platform.ErrInvalid):
		status = 400
		msg = e.Error()
	case errors.Is(e, platform.ErrUnauthorized):
		status = 401
		msg = e.Error()
	case errors.Is(e, platform.ErrNotFound):
		status = 404
		msg = e.Error()
	case errors.Is(e, platform.ErrConflict):
		status = 409
		msg = e.Error()
	case errors.As(e, &pe):
		switch pe.Code {
		case "22P02", "23503", "23514":
			status = 400
			msg = "invalid input"
		case "23505":
			status = 409
			msg = "conflict"
		}
	}
	if status == 500 {
		slog.Error("request failed", "error", e)
	}
	write(w, status, map[string]string{"error": msg})
}
func result(w http.ResponseWriter, v any, e error) {
	if e != nil {
		fail(w, e)
		return
	}
	write(w, 200, v)
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	d := json.NewDecoder(r.Body)
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, platform.ErrInvalid)
		return false
	}
	return true
}
func (a API) ip(r *http.Request) string {
	h, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		return r.RemoteAddr
	}
	if a.Config.ProxyIP != nil && a.Config.ProxyIP.Equal(net.ParseIP(h)) {
		if a.trustedAgentProxy(r) {
			if p := net.ParseIP(r.Header.Get("X-RMM-Client-IP")); p != nil {
				return p.String()
			}
		}
		if p := net.ParseIP(r.Header.Get("X-Real-IP")); p != nil {
			return p.String()
		}
	}
	return h
}
func bearer(r *http.Request) string {
	v := r.Header.Get("Authorization")
	if v != "" && !strings.HasPrefix(v, "Bearer ") {
		return ""
	}
	if v == "" {
		if c, e := r.Cookie("rmm_session"); e == nil {
			return c.Value
		}
		return ""
	}
	return strings.TrimPrefix(v, "Bearer ")
}
func (a API) limit(w http.ResponseWriter, r *http.Request, key string, max int64, window time.Duration) bool {
	ok, e := a.Auth.Limit(r.Context(), key, max, window)
	if e != nil {
		http.Error(w, "rate limiter unavailable", 503)
		return false
	}
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(window.Seconds())))
		http.Error(w, "rate limit exceeded", 429)
		return false
	}
	return true
}
func (a API) user(role string, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" && r.Method != "GET" && r.Method != "HEAD" && (r.Header.Get("Origin") != a.Config.PublicURL || r.Header.Get("X-RMM-Browser") != "1") {
			http.Error(w, "invalid origin", 403)
			return
		}
		c, e := a.Auth.Verify(r.Context(), bearer(r))
		if e != nil {
			fail(w, e)
			return
		}
		if !auth.Allowed(c.Role, role) {
			http.Error(w, "forbidden", 403)
			return
		}
		if !a.limit(w, r, "user:"+c.Subject, int64(a.Config.UserRate), time.Minute) {
			return
		}
		h(w, r, c)
	}
}
func (a API) agent(h func(http.ResponseWriter, *http.Request, string, int)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.limit(w, r, "agent-ip:"+a.ip(r), 600, time.Minute) {
			return
		}
		id := r.Header.Get("X-Agent-ID")
		if path := r.PathValue("id"); path != "" && path != id {
			fail(w, platform.ErrUnauthorized)
			return
		}
		if a.AgentCA != nil && a.agentCertificate(r, id) != nil {
			fail(w, platform.ErrUnauthorized)
			return
		}
		v, e := a.Agents.Verify(r.Context(), id, r.Header.Get("X-Agent-Token"))
		if e != nil {
			fail(w, e)
			return
		}
		if !a.limit(w, r, "agent:"+id, int64(a.Config.AgentRate), time.Minute) {
			return
		}
		h(w, r, id, v)
	}
}
func (a API) Routes() http.Handler {
	if a.Share == nil {
		a.Share = share.NewBroker()
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	m.HandleFunc("GET /readyz", platform.Ready(a.Auth.DB, a.Redis))
	m.HandleFunc("POST /api/v1/auth/login", a.login)
	m.HandleFunc("POST /api/v1/auth/logout", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		e := a.Auth.Logout(r.Context(), c)
		if e == nil {
			a.session(w, "", -1)
		}
		result(w, map[string]string{"status": "ok"}, e)
	}))
	m.HandleFunc("POST /api/v1/enrollments", a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		t, e := a.Agents.Enrollment(r.Context(), c.Subject)
		result(w, map[string]any{"token": t, "expires_in": 600}, e)
	}))
	m.HandleFunc("POST /api/v1/agents/register", a.register)
	a.agentSetupRoutes(m)
	m.HandleFunc("GET /api/v1/agents/{$}", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		v, e := a.Agents.List(r.Context())
		result(w, v, e)
	}))
	m.HandleFunc("GET /api/v1/agents/{id}", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		v, e := a.Agents.Get(r.Context(), r.PathValue("id"))
		result(w, v, e)
	}))
	m.HandleFunc("DELETE /api/v1/agents/{id}", a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		result(w, map[string]string{"status": "disabled"}, a.Agents.Disable(r.Context(), r.PathValue("id"), c.Subject))
	}))
	m.HandleFunc("POST /api/v1/agents/{id}/heartbeat", a.agent(a.heartbeat))
	m.HandleFunc("GET /api/v1/agents/{id}/telemetry/latest", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		v, e := a.Telemetry.Latest(r.Context(), r.PathValue("id"))
		result(w, v, e)
	}))
	m.HandleFunc("GET /api/v1/agents/{id}/telemetry/history", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		hours := 24
		if h := r.URL.Query().Get("hours"); h != "" {
			var e error
			hours, e = strconv.Atoi(h)
			if e != nil || hours < 1 || hours > 168 {
				fail(w, platform.ErrInvalid)
				return
			}
		}
		v, e := a.Telemetry.History(r.Context(), r.PathValue("id"), time.Now().Add(-time.Duration(hours)*time.Hour))
		result(w, v, e)
	}))
	m.HandleFunc("GET /api/v1/groups", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		v, e := a.Groups.List(r.Context())
		result(w, v, e)
	}))
	m.HandleFunc("POST /api/v1/groups", a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var x struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &x) {
			return
		}
		v, e := a.Groups.Create(r.Context(), c.Subject, x.Name)
		result(w, v, e)
	}))
	for _, method := range []string{"PUT", "DELETE"} {
		m.HandleFunc(method+" /api/v1/groups/{group}/agents/{id}", a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
			result(w, map[string]string{"status": "ok"}, a.Groups.Member(r.Context(), c.Subject, r.PathValue("group"), r.PathValue("id"), r.Method == "PUT"))
		}))
	}
	m.HandleFunc("POST /api/v1/jobs", a.user("operator", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var x jobs.Create
		if !decode(w, r, &x) {
			return
		}
		id, e := a.Jobs.Create(r.Context(), c.Subject, r.Header.Get("Idempotency-Key"), x)
		result(w, map[string]string{"id": id}, e)
	}))
	m.HandleFunc("GET /api/v1/jobs", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		v, e := a.Jobs.List(r.Context())
		result(w, v, e)
	}))
	m.HandleFunc("GET /api/v1/jobs/{id}", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		v, e := a.Jobs.Get(r.Context(), r.PathValue("id"))
		result(w, v, e)
	}))
	m.HandleFunc("GET /api/v1/jobs/{id}/history", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		v, e := a.Jobs.History(r.Context(), r.PathValue("id"))
		result(w, v, e)
	}))
	m.HandleFunc("POST /api/v1/jobs/{id}/cancel", a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		result(w, map[string]string{"status": "ok"}, a.Jobs.Cancel(r.Context(), c.Subject, r.PathValue("id")))
	}))
	m.HandleFunc("POST /api/v2/agent/jobs/claim", a.agent(func(w http.ResponseWriter, r *http.Request, id string, v int) {
		if v < 2 {
			http.Error(w, "protocol v2 required", 403)
			return
		}
		x, e := a.Jobs.Claim(r.Context(), id)
		result(w, x, e)
	}))
	m.HandleFunc("POST /api/v2/agent/jobs/{target}/state", a.agent(func(w http.ResponseWriter, r *http.Request, id string, v int) {
		if v < 2 {
			http.Error(w, "protocol v2 required", 403)
			return
		}
		var x struct {
			Lease  string          `json:"lease_id"`
			State  jobs.State      `json:"state"`
			Result json.RawMessage `json:"result"`
		}
		if !decode(w, r, &x) {
			return
		}
		result(w, map[string]string{"status": "ok"}, a.Jobs.Update(r.Context(), id, r.PathValue("target"), x.Lease, x.State, x.Result))
	}))
	m.HandleFunc("GET /api/v1/events", a.user("viewer", a.sse))
	m.HandleFunc("GET /ws/agent", a.ws)
	a.extraRoutes(m)
	a.shareRoutes(m)
	a.appRoutes(m)
	m.Handle("GET /", webui.Handler())
	return a.security(a.instrument(m))
}
func (a API) login(w http.ResponseWriter, r *http.Request) {
	if !a.limit(w, r, "login:"+a.ip(r), 10, time.Minute) {
		return
	}
	var x struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &x) {
		return
	}
	browser := r.Header.Get("X-RMM-Browser") == "1"
	if browser && r.Header.Get("Origin") != a.Config.PublicURL {
		http.Error(w, "invalid origin", 403)
		return
	}
	t, e := a.Auth.Login(r.Context(), x.Username, x.Password)
	if e == nil && browser {
		a.session(w, t, int(a.Config.JWT.Seconds()))
		result(w, map[string]any{"expires_in": int(a.Config.JWT.Seconds())}, nil)
		return
	}
	result(w, map[string]any{"access_token": t, "expires_in": int(a.Config.JWT.Seconds())}, e)
}
func (a API) register(w http.ResponseWriter, r *http.Request) {
	if a.AgentCA != nil && !a.trustedAgentProxy(r) {
		fail(w, platform.ErrUnauthorized)
		return
	}
	if !a.limit(w, r, "register:"+a.ip(r), 10, time.Hour) {
		return
	}
	var x struct {
		Hostname string          `json:"hostname"`
		OS       json.RawMessage `json:"os_info"`
		Version  int             `json:"protocol_version"`
		CSR      string          `json:"certificate_request"`
	}
	if !decode(w, r, &x) {
		return
	}
	if x.Version == 0 {
		x.Version = 1
	}
	var issue func(string) (string, error)
	if a.AgentCA != nil {
		issue = func(id string) (string, error) { return a.issueCertificate(id, x.CSR) }
	}
	registration, e := a.Agents.Register(r.Context(), r.Header.Get("X-Enrollment-Token"), x.Hostname, x.OS, x.Version, issue)
	if e != nil {
		fail(w, e)
		return
	}
	write(w, 201, registration)
}
func (a API) heartbeat(w http.ResponseWriter, r *http.Request, id string, v int) {
	var x struct {
		Info json.RawMessage `json:"sysinfo"`
	}
	if !decode(w, r, &x) {
		return
	}
	e := a.Agents.Touch(r.Context(), id)
	if e == nil && len(x.Info) > 0 {
		e = a.Telemetry.Ingest(r.Context(), id, x.Info)
	}
	result(w, map[string]string{"status": "ok"}, e)
}
func (a API) sse(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	ctx := r.Context()
	sub := a.Redis.Subscribe(ctx, events.Channel)
	defer sub.Close()
	if _, e := sub.Receive(ctx); e != nil {
		fail(w, e)
		return
	}
	ch := sub.Channel(redis.WithChannelSize(128))
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	send := func(s string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, e := fmt.Fprint(w, s); e != nil {
			return false
		}
		return rc.Flush() == nil
	}
	a.Metrics.SSE.Inc()
	defer a.Metrics.SSE.Dec()
	if !send("event: resync\ndata: {}\n\n") {
		return
	}
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.Root.Done():
			return
		case <-ctx.Done():
			return
		case <-t.C:
			if _, e := a.Auth.Verify(ctx, bearer(r)); e != nil {
				return
			}
			if !send(": heartbeat\n\n") {
				return
			}
		case msg, ok := <-ch:
			if !ok {
				return
			}
			if time.Now().After(c.ExpiresAt.Time) {
				return
			}
			if !send("data: " + msg.Payload + "\n\n") {
				return
			}
		}
	}
}

var upgrader = websocket.Upgrader{HandshakeTimeout: 5 * time.Second, CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == "" }}

func (a API) ws(w http.ResponseWriter, r *http.Request) {
	if a.AgentCA != nil && (!a.trustedAgentProxy(r) || r.Header.Get("X-RMM-Client-Verify") != "SUCCESS") {
		fail(w, platform.ErrUnauthorized)
		return
	}
	if !a.limit(w, r, "ws:"+a.ip(r), 30, time.Minute) {
		return
	}
	conn, e := upgrader.Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(256 << 10)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var x struct {
		ID    string `json:"agent_id"`
		Token string `json:"token"`
	}
	if conn.ReadJSON(&x) != nil {
		slog.Warn("agent websocket closed", "stage", "auth_message")
		return
	}
	if a.AgentCA != nil && a.agentCertificate(r, x.ID) != nil {
		slog.Warn("agent websocket closed", "stage", "certificate")
		return
	}
	ctx, cancel := context.WithCancel(a.Root)
	defer cancel()
	_, e = a.Agents.Verify(ctx, x.ID, x.Token)
	if e != nil {
		slog.Warn("agent websocket closed", "stage", "identity", "unauthorized", errors.Is(e, platform.ErrUnauthorized))
		return
	}
	if e = a.Agents.Touch(ctx, x.ID); e != nil {
		slog.Warn("agent websocket closed", "stage", "presence", "unauthorized", errors.Is(e, platform.ErrUnauthorized))
		return
	}
	if n, e := a.Redis.SetNX(ctx, "rmm:connected-before:"+x.ID, "1", 24*time.Hour).Result(); e == nil && !n {
		a.Metrics.Reconnects.Inc()
	}
	a.Metrics.Connections.Inc()
	a.Metrics.WS.Inc()
	defer a.Metrics.WS.Dec()
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if conn.WriteJSON(map[string]string{"type": "auth_ok"}) != nil {
		slog.Warn("agent websocket closed", "stage", "auth_reply")
		return
	}
	conn.SetReadLimit(share.MaxUploadEnvelope)
	_ = conn.SetReadDeadline(time.Now().Add(a.Config.Heartbeat + 5*time.Second))
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	for {
		var msg struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if conn.ReadJSON(&msg) != nil {
			slog.Debug("agent websocket closed", "stage", "read_message")
			return
		}
		if msg.Type != "v2_request" && len(msg.Payload) > 256<<10 {
			return
		}
		ok, e := a.Auth.Limit(ctx, "ws-msg:"+x.ID, int64(a.Config.AgentRate), time.Minute)
		if e != nil || !ok {
			slog.Warn("agent websocket closed", "stage", "message_rate", "dependency_error", e != nil)
			return
		}
		if msg.Type != "sysinfo" && msg.Type != "pong" && msg.Type != "heartbeat" && msg.Type != "v2_request" {
			continue
		}
		if a.AgentCA != nil && a.agentCertificate(r, x.ID) != nil {
			slog.Warn("agent websocket closed", "stage", "certificate_recheck")
			return
		}
		if msg.Type == "v2_request" {
			// Recheck the identity and protocol version on each request. The
			// station may have been disabled after the connection was opened.
			requestCtx, stop := context.WithTimeout(ctx, 10*time.Second)
			v, e := a.Agents.Verify(requestCtx, x.ID, x.Token)
			if e != nil || v < 2 {
				slog.Warn("agent websocket closed", "stage", "v2_identity", "unauthorized", errors.Is(e, platform.ErrUnauthorized), "protocol_version", v)
				stop()
				return
			}
			// Share the REST per-agent quota; switching transports must not
			// grant another independent quota.
			ok, e = a.Auth.Limit(requestCtx, "agent:"+x.ID, int64(a.Config.AgentRate), time.Minute)
			if e != nil || !ok {
				slog.Warn("agent websocket closed", "stage", "agent_rate", "dependency_error", e != nil)
				stop()
				return
			}
			reply := a.wsV2(requestCtx, x.ID, msg.Payload)
			stop()
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if conn.WriteJSON(reply) != nil {
				slog.Warn("agent websocket closed", "stage", "write_reply")
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(a.Config.Heartbeat + 5*time.Second))
			continue
		}
		if e = a.Agents.Touch(ctx, x.ID); e != nil {
			return
		}
		if msg.Type == "sysinfo" {
			if e = a.Telemetry.Ingest(ctx, x.ID, msg.Payload); e != nil {
				slog.Warn("telemetry rejected", "error", e)
			}
		}
		_ = conn.SetReadDeadline(time.Now().Add(a.Config.Heartbeat + 5*time.Second))
	}
}

type tracked struct {
	http.ResponseWriter
	code int
}

func (t *tracked) Unwrap() http.ResponseWriter { return t.ResponseWriter }
func (t *tracked) WriteHeader(n int) {
	if t.code == 0 {
		t.code = n
		t.ResponseWriter.WriteHeader(n)
	}
}
func (t *tracked) Write(b []byte) (int, error) {
	if t.code == 0 {
		t.WriteHeader(200)
	}
	return t.ResponseWriter.Write(b)
}
func (a API) instrument(m *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		_, route := m.Handler(r)
		if route == "" {
			route = "unmatched"
		}
		if r.URL.Path == "/ws/agent" {
			m.ServeHTTP(w, r)
			return
		}
		t := &tracked{ResponseWriter: w}
		m.ServeHTTP(t, r)
		if t.code == 0 {
			t.code = 200
		}
		a.Metrics.Errors.WithLabelValues(strconv.Itoa(t.code), route).Inc()
		if route != "GET /api/v1/events" {
			a.Metrics.Requests.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
		}
	})
}
