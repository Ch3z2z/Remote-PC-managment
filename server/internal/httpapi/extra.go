package httpapi

import (
	"context"
	"encoding/json"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"rmm.local/server/internal/auth"
	"rmm.local/server/internal/jobs"
	"rmm.local/server/internal/platform"
	"strings"
)

func (a API) session(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "rmm_session", Value: value, Path: "/", HttpOnly: true, Secure: a.Config.Secure, SameSite: http.SameSiteStrictMode, MaxAge: age})
}
func (a API) security(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if a.Config.Secure {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
func (a API) audited(ctx context.Context, actor, action, target, stmt string, args ...any) error {
	tx, e := a.Auth.DB.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	tag, e := tx.Exec(ctx, stmt, args...)
	if e != nil {
		return e
	}
	if tag.RowsAffected() == 0 {
		return platform.ErrNotFound
	}
	if _, e = tx.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,$2,$3)`, actor, action, target); e != nil {
		return e
	}
	if e = tx.Commit(ctx); e == nil {
		a.Agents.Bus.Publish(ctx, action, target, nil)
	}
	return e
}
func (a API) extraRoutes(m *http.ServeMux) {
	// Read models are JSON projections, not exposed database credentials or token hashes.
	query := func(role, sql string, args func(*http.Request) []any) http.HandlerFunc {
		return a.user(role, func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
			var b json.RawMessage
			var p []any
			if args != nil {
				p = args(r)
			}
			e := a.Auth.DB.QueryRow(r.Context(), sql, p...).Scan(&b)
			result(w, b, e)
		})
	}
	id := func(r *http.Request) []any { return []any{r.PathValue("id")} }
	m.HandleFunc("GET /api/v1/auth/me", a.user("viewer", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var name string
		e := a.Auth.DB.QueryRow(r.Context(), `SELECT username FROM users WHERE id=$1`, c.Subject).Scan(&name)
		result(w, map[string]string{"id": c.Subject, "role": c.Role, "username": name}, e)
	}))
	m.HandleFunc("GET /api/v1/overview", query("viewer", `SELECT jsonb_build_object('agents',(SELECT count(*) FROM agents WHERE active),'groups',(SELECT count(*) FROM groups),'queued',(SELECT count(*) FROM job_targets WHERE state='queued'),'running',(SELECT count(*) FROM job_targets WHERE state IN ('leased','running')),'succeeded',(SELECT count(*) FROM job_targets WHERE state='succeeded'),'failed',(SELECT count(*) FROM job_targets WHERE state IN ('failed','timed_out')),'alerts',(SELECT count(*) FROM alerts WHERE acknowledged_at IS NULL))`, nil))
	m.HandleFunc("GET /api/v1/groups/{id}/members", query("viewer", `SELECT coalesce(jsonb_agg(a.id),'[]'::jsonb) FROM group_agents g JOIN agents a ON a.id=g.agent_id WHERE g.group_id=$1 AND a.active`, id))
	m.HandleFunc("GET /api/v1/alerts", query("viewer", `SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY created_at DESC),'[]'::jsonb) FROM (SELECT l.*,a.hostname FROM alerts l JOIN agents a ON a.id=l.agent_id ORDER BY created_at DESC LIMIT 200)x`, nil))
	m.HandleFunc("GET /api/v1/templates", query("viewer", `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY name),'[]'::jsonb) FROM job_templates t`, nil))
	m.HandleFunc("GET /api/v1/audit", query("admin", `SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY seq DESC),'[]'::jsonb) FROM (SELECT l.*,u.username FROM audit_log l LEFT JOIN users u ON u.id::text=l.actor ORDER BY seq DESC LIMIT 200)x`, nil))
	m.HandleFunc("GET /api/v1/users", query("admin", `SELECT coalesce(jsonb_agg(to_jsonb(u) ORDER BY username),'[]'::jsonb) FROM (SELECT id,username,role,active FROM users)u`, nil))
	m.HandleFunc("GET /api/v1/agents/{id}/inventory", query("viewer", `SELECT coalesce((SELECT jsonb_build_object('result',t.result,'at',t.updated_at) FROM job_targets t JOIN jobs j ON j.id=t.job_id WHERE t.agent_id=$1 AND j.kind='inventory_summary' AND t.state='succeeded' ORDER BY t.updated_at DESC LIMIT 1),'null'::jsonb)`, id))
	m.HandleFunc("POST /api/v1/alerts/{id}/ack", a.user("operator", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		e := a.audited(r.Context(), c.Subject, "alert.acknowledged", r.PathValue("id"), `UPDATE alerts SET acknowledged_at=now(),acknowledged_by=$2 WHERE id=$1 AND acknowledged_at IS NULL`, r.PathValue("id"), c.Subject)
		result(w, map[string]bool{"ok": e == nil}, e)
	}))
	m.HandleFunc("POST /api/v1/templates", a.user("operator", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var x struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		}
		if !decode(w, r, &x) {
			return
		}
		x.Name = strings.TrimSpace(x.Name)
		if len(x.Name) == 0 || len(x.Name) > 100 || !jobs.ValidKind(x.Kind) {
			fail(w, platform.ErrInvalid)
			return
		}
		e := a.audited(r.Context(), c.Subject, "template.created", x.Name, `INSERT INTO job_templates(name,kind,created_by) VALUES($1,$2,$3)`, x.Name, x.Kind, c.Subject)
		result(w, map[string]bool{"ok": e == nil}, e)
	}))
	m.HandleFunc("DELETE /api/v1/templates/{id}", a.user("operator", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		e := a.audited(r.Context(), c.Subject, "template.deleted", r.PathValue("id"), `DELETE FROM job_templates WHERE id=$1`, r.PathValue("id"))
		result(w, map[string]bool{"ok": e == nil}, e)
	}))
	m.HandleFunc("PATCH /api/v1/groups/{id}", a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var x struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &x) {
			return
		}
		x.Name = strings.TrimSpace(x.Name)
		if len(x.Name) == 0 || len(x.Name) > 100 {
			fail(w, platform.ErrInvalid)
			return
		}
		e := a.audited(r.Context(), c.Subject, "group.changed", r.PathValue("id"), `UPDATE groups SET name=$2 WHERE id=$1`, r.PathValue("id"), x.Name)
		result(w, map[string]bool{"ok": e == nil}, e)
	}))
	m.HandleFunc("DELETE /api/v1/groups/{id}", a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		e := a.audited(r.Context(), c.Subject, "group.deleted", r.PathValue("id"), `DELETE FROM groups WHERE id=$1`, r.PathValue("id"))
		result(w, map[string]bool{"ok": e == nil}, e)
	}))
	m.HandleFunc("POST /api/v1/users", a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var x struct {
			Username string `json:"username"`
			Password string `json:"password"`
			Role     string `json:"role"`
		}
		if !decode(w, r, &x) {
			return
		}
		x.Username = strings.TrimSpace(x.Username)
		if len(x.Username) < 1 || len(x.Username) > 80 || len(x.Password) < 14 || len(x.Password) > 72 || !auth.Allowed(x.Role, "viewer") {
			fail(w, platform.ErrInvalid)
			return
		}
		h, e := bcrypt.GenerateFromPassword([]byte(x.Password), 12)
		if e == nil {
			tx, err := a.Auth.DB.Begin(r.Context())
			if err != nil {
				fail(w, err)
				return
			}
			defer tx.Rollback(r.Context())
			var uid string
			e = tx.QueryRow(r.Context(), `INSERT INTO users(username,password_hash,role) VALUES($1,$2,$3) RETURNING id::text`, x.Username, string(h), x.Role).Scan(&uid)
			if e == nil {
				_, e = tx.Exec(r.Context(), `INSERT INTO audit_log(actor,action,target) VALUES($1,'user.created',$2)`, c.Subject, uid)
			}
			if e == nil {
				e = tx.Commit(r.Context())
			}
		}
		result(w, map[string]bool{"ok": e == nil}, e)
	}))
	m.HandleFunc("DELETE /api/v1/users/{id}", a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		tx, e := a.Auth.DB.Begin(r.Context())
		if e != nil {
			fail(w, e)
			return
		}
		defer tx.Rollback(r.Context())
		// Serialize changes so two administrators cannot disable each other simultaneously.
		_, e = tx.Exec(r.Context(), `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`)
		if e != nil {
			fail(w, e)
			return
		}
		var actorActive bool
		e = tx.QueryRow(r.Context(), `SELECT active AND role='admin' FROM users WHERE id=$1`, c.Subject).Scan(&actorActive)
		if e != nil {
			fail(w, e)
			return
		}
		if !actorActive {
			fail(w, platform.ErrUnauthorized)
			return
		}
		tag, e := tx.Exec(r.Context(), `UPDATE users SET active=false WHERE id=$1 AND id<>$2 AND active`, r.PathValue("id"), c.Subject)
		if e == nil && tag.RowsAffected() == 0 {
			e = platform.ErrNotFound
		}
		if e == nil {
			_, e = tx.Exec(r.Context(), `INSERT INTO audit_log(actor,action,target) VALUES($1,'user.disabled',$2)`, c.Subject, r.PathValue("id"))
		}
		if e == nil {
			e = tx.Commit(r.Context())
		}
		result(w, map[string]bool{"ok": e == nil}, e)
	}))
}
