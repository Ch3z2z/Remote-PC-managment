package agents

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
	"regexp"
	"rmm.local/server/internal/events"
	"rmm.local/server/internal/platform"
	"strconv"
	"strings"
	"time"
)

type Agent struct {
	ID       string          `json:"id"`
	Hostname string          `json:"hostname"`
	OS       json.RawMessage `json:"os_info"`
	LastSeen *time.Time      `json:"last_seen"`
	Status   string          `json:"status"`
	Version  int             `json:"protocol_version"`
}
type Service struct {
	DB    *pgxpool.Pool
	Redis *redis.Client
	Bus   events.Publisher
	TTL   time.Duration
}

const cacheKey = "rmm:cache:agents"

var hostname = regexp.MustCompile(`^[A-Za-z0-9._-]{1,253}$`)

func (s Service) Enrollment(ctx context.Context, actor string) (string, error) {
	t, e := platform.Secret()
	if e != nil {
		return "", e
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return "", e
	}
	defer tx.Rollback(ctx)
	_, e = tx.Exec(ctx, `INSERT INTO enrollments(token_hash,expires_at,created_by) VALUES($1,now()+interval '10 minutes',$2)`, platform.Digest(t), actor)
	if e != nil {
		return "", e
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,'enrollment.created','agent')`, actor)
	if e != nil {
		return "", e
	}
	return t, tx.Commit(ctx)
}

type Registration struct {
	ID          string `json:"agent_id"`
	Token       string `json:"token"`
	Certificate string `json:"client_certificate,omitempty"`
}

func (s Service) Register(ctx context.Context, enroll, host string, os json.RawMessage, version int, issue func(string) (string, error)) (Registration, error) {
	var registration Registration
	if !hostname.MatchString(host) || !json.Valid(os) || len(enroll) != 64 || version < 1 || version > 2 {
		return registration, platform.ErrInvalid
	}
	token, e := platform.Secret()
	if e != nil {
		return registration, e
	}
	h := "sha256:" + platform.Digest(token)
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return registration, e
	}
	defer tx.Rollback(ctx)
	tag, e := tx.Exec(ctx, `UPDATE enrollments SET used_at=now() WHERE token_hash=$1 AND used_at IS NULL AND expires_at>now()`, platform.Digest(enroll))
	if e != nil {
		return registration, e
	}
	if tag.RowsAffected() != 1 {
		return registration, platform.ErrUnauthorized
	}
	var id string
	e = tx.QueryRow(ctx, `INSERT INTO agents(hostname,token_hash,os_info,protocol_version) VALUES($1,$2,$3,$4) RETURNING id::text`, host, h, os, version).Scan(&id)
	if e != nil {
		return registration, e
	}
	if issue != nil {
		registration.Certificate, e = issue(id)
		if e != nil {
			return Registration{}, e
		}
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,'agent.registered',$1)`, id)
	if e != nil {
		return Registration{}, e
	}
	if e = tx.Commit(ctx); e != nil {
		return Registration{}, e
	}
	s.Redis.Del(ctx, cacheKey)
	s.Bus.Publish(ctx, "agent.registered", id, nil)
	registration.ID = id
	registration.Token = token
	return registration, nil
}
func (s Service) Verify(ctx context.Context, id, token string) (int, error) {
	if len(id) != 36 || len(token) == 0 || len(token) > 72 {
		return 0, platform.ErrUnauthorized
	}
	var h string
	var v int
	e := s.DB.QueryRow(ctx, `SELECT token_hash,protocol_version FROM agents WHERE id=$1 AND active`, id).Scan(&h, &v)
	if errors.Is(e, pgx.ErrNoRows) {
		return 0, platform.ErrUnauthorized
	}
	if e != nil {
		return 0, e
	}
	if strings.HasPrefix(h, "sha256:") {
		if subtle.ConstantTimeCompare([]byte(h), []byte("sha256:"+platform.Digest(token))) != 1 {
			return 0, platform.ErrUnauthorized
		}
	} else if bcrypt.CompareHashAndPassword([]byte(h), []byte(token)) != nil {
		return 0, platform.ErrUnauthorized
	}
	return v, nil
}

var touch = redis.NewScript(`local existed=redis.call('EXISTS',KEYS[1]); local t=redis.call('TIME'); local now=t[1]*1000+math.floor(t[2]/1000); redis.call('PSETEX',KEYS[1],ARGV[2],'1'); redis.call('ZADD',KEYS[2],now+ARGV[2],ARGV[1]); if existed==0 then redis.call('PUBLISH',ARGV[3],cjson.encode({type='agent.online',id=ARGV[1]})) end; return existed`)

func (s Service) Touch(ctx context.Context, id string) error {
	tag, e := s.DB.Exec(ctx, `UPDATE agents SET last_seen=now() WHERE id=$1 AND active`, id)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return platform.ErrUnauthorized
	}
	return touch.Run(ctx, s.Redis, []string{"rmm:presence:" + id, "rmm:presence:due"}, id, s.TTL.Milliseconds(), events.Channel).Err()
}

var sweep = redis.NewScript(`local t=redis.call('TIME');local now=t[1]*1000+math.floor(t[2]/1000);local ids=redis.call('ZRANGEBYSCORE',KEYS[1],'-inf',now,'LIMIT',0,500); for _,id in ipairs(ids) do if redis.call('EXISTS','rmm:presence:'..id)==0 then redis.call('ZREM',KEYS[1],id);redis.call('PUBLISH',ARGV[1],cjson.encode({type='agent.offline',id=id})) end end;return #ids`)

func (s Service) Sweep(ctx context.Context) error {
	return sweep.Run(ctx, s.Redis, []string{"rmm:presence:due"}, events.Channel).Err()
}
func (s Service) CountOnline(ctx context.Context) (int64, error) {
	t, e := s.Redis.Time(ctx).Result()
	if e != nil {
		return 0, e
	}
	return s.Redis.ZCount(ctx, "rmm:presence:due", "("+fmtInt(t.UnixMilli()), "+inf").Result()
}
func fmtInt(n int64) string { return strconv.FormatInt(n, 10) }
func (s Service) List(ctx context.Context) ([]Agent, error) {
	var a []Agent
	raw, e := s.Redis.Get(ctx, cacheKey).Bytes()
	if e != nil || json.Unmarshal(raw, &a) != nil {
		rows, e := s.DB.Query(ctx, `SELECT id::text,hostname,os_info,last_seen,protocol_version FROM agents WHERE active ORDER BY hostname,id LIMIT 1000`)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		a = []Agent{}
		for rows.Next() {
			var x Agent
			if e = rows.Scan(&x.ID, &x.Hostname, &x.OS, &x.LastSeen, &x.Version); e != nil {
				return nil, e
			}
			a = append(a, x)
		}
		if e = rows.Err(); e != nil {
			return nil, e
		}
		if b, e := json.Marshal(a); e == nil {
			s.Redis.Set(ctx, cacheKey, b, 10*time.Second)
		}
	}
	p := s.Redis.Pipeline()
	cmds := make([]*redis.IntCmd, len(a))
	for i := range a {
		cmds[i] = p.Exists(ctx, "rmm:presence:"+a[i].ID)
	}
	if len(a) > 0 {
		if _, e = p.Exec(ctx); e != nil {
			return nil, e
		}
	}
	for i := range a {
		a[i].Status = "offline"
		if cmds[i].Val() > 0 {
			a[i].Status = "online"
		}
	}
	return a, nil
}
func (s Service) Disable(ctx context.Context, id, actor string) error {
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	tag, e := tx.Exec(ctx, `UPDATE agents SET active=false WHERE id=$1 AND active`, id)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return platform.ErrNotFound
	}
	_, e = tx.Exec(ctx, `WITH cancelled AS (
		UPDATE job_targets SET state='cancelled',updated_at=now()
		WHERE agent_id=$1 AND state='queued' RETURNING id
	) INSERT INTO job_history(target_id,state) SELECT id,'cancelled' FROM cancelled`, id)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,'agent.disabled',$2)`, actor, id)
	if e != nil {
		return e
	}
	if e = tx.Commit(ctx); e != nil {
		return e
	}
	p := s.Redis.TxPipeline()
	p.Del(ctx, cacheKey, "rmm:presence:"+id, "rmm:telemetry:"+id)
	p.ZRem(ctx, "rmm:presence:due", id)
	if _, e = p.Exec(ctx); e != nil {
		return e
	}
	s.Bus.Publish(ctx, "agent.disabled", id, nil)
	return nil
}

func (s Service) Get(ctx context.Context, id string) (Agent, error) {
	var a Agent
	e := s.DB.QueryRow(ctx, `SELECT id::text,hostname,os_info,last_seen,protocol_version FROM agents WHERE id=$1 AND active`, id).Scan(&a.ID, &a.Hostname, &a.OS, &a.LastSeen, &a.Version)
	if errors.Is(e, pgx.ErrNoRows) {
		return a, platform.ErrNotFound
	}
	if e != nil {
		return a, e
	}
	n, e := s.Redis.Exists(ctx, "rmm:presence:"+id).Result()
	a.Status = "offline"
	if n > 0 {
		a.Status = "online"
	}
	return a, e
}
