package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"rmm.local/server/internal/events"
	"rmm.local/server/internal/platform"
	"time"
)

type Service struct {
	DB  *pgxpool.Pool
	Bus events.Publisher
}

func (s Service) Create(ctx context.Context, actor, key string, in Create) (string, error) {
	if !ValidKind(in.Kind) || len(key) < 8 || len(key) > 128 || len(in.AgentIDs)+len(in.GroupIDs) == 0 || len(in.AgentIDs)+len(in.GroupIDs) > 500 {
		return "", platform.ErrInvalid
	}
	raw, _ := json.Marshal(in)
	hash := platform.Digest(string(raw))
	run := time.Now()
	if in.RunAt != nil {
		run = *in.RunAt
	}
	if run.After(time.Now().Add(365 * 24 * time.Hour)) {
		return "", platform.ErrInvalid
	}
	if in.AgentIDs == nil {
		in.AgentIDs = []string{}
	}
	if in.GroupIDs == nil {
		in.GroupIDs = []string{}
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return "", e
	}
	defer tx.Rollback(ctx)
	var id string
	e = tx.QueryRow(ctx, `INSERT INTO jobs(created_by,kind,run_at,idempotency_key,request_hash) VALUES($1,$2,$3,$4,$5) ON CONFLICT(created_by,idempotency_key) DO NOTHING RETURNING id::text`, actor, in.Kind, run, key, hash).Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		var old string
		e = tx.QueryRow(ctx, `SELECT id::text,request_hash FROM jobs WHERE created_by=$1 AND idempotency_key=$2`, actor, key).Scan(&id, &old)
		if e != nil {
			return "", e
		}
		if old != hash {
			return "", platform.ErrConflict
		}
		return id, tx.Commit(ctx)
	}
	if e != nil {
		return "", e
	}
	tag, e := tx.Exec(ctx, `WITH selected AS (
		SELECT id FROM agents WHERE id::text=ANY($2::text[])
		UNION SELECT agent_id FROM group_agents WHERE group_id::text=ANY($3::text[])
	), targets AS (
		INSERT INTO job_targets(job_id,agent_id)
		SELECT $1,a.id FROM selected s JOIN agents a ON a.id=s.id
		WHERE a.active AND a.protocol_version>=2 ORDER BY a.id FOR SHARE OF a
		RETURNING id
	) INSERT INTO job_history(target_id,state) SELECT id,'queued' FROM targets`, id, in.AgentIDs, in.GroupIDs)
	if e != nil {
		return "", e
	}
	if tag.RowsAffected() == 0 || tag.RowsAffected() > 1000 {
		return "", platform.ErrInvalid
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,'job.created',$2)`, actor, id)
	if e != nil {
		return "", e
	}
	if e = tx.Commit(ctx); e == nil {
		s.Bus.Publish(ctx, "job.created", id, nil)
	}
	return id, e
}
func (s Service) Claim(ctx context.Context, agent string) (*Lease, error) {
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	var l Lease
	e = tx.QueryRow(ctx, `WITH candidate AS (SELECT t.id,j.kind FROM job_targets t JOIN jobs j ON j.id=t.job_id JOIN agents a ON a.id=t.agent_id WHERE t.agent_id=$1 AND a.active AND a.protocol_version>=2 AND t.state='queued' AND j.run_at<=now() ORDER BY j.run_at,t.id LIMIT 1 FOR UPDATE OF t SKIP LOCKED), changed AS (UPDATE job_targets t SET state='leased',lease_id=gen_random_uuid(),lease_until=now()+interval '2 minutes',attempt=attempt+1,updated_at=now() FROM candidate c WHERE t.id=c.id RETURNING t.id,t.job_id,c.kind,t.lease_id,t.lease_until) SELECT id::text,job_id::text,kind,lease_id::text,lease_until FROM changed`, agent).Scan(&l.ID, &l.JobID, &l.Kind, &l.LeaseID, &l.Until)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO job_history(target_id,state) VALUES($1,'leased')`, l.ID)
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	s.Bus.Publish(ctx, "job.leased", l.JobID, l.ID)
	return &l, nil
}
func (s Service) Update(ctx context.Context, agent, id, lease string, to State, result json.RawMessage) error {
	if to != Running && to != Succeeded && to != Failed {
		return platform.ErrInvalid
	}
	if len(result) > 65536 {
		return platform.ErrInvalid
	}
	if len(result) == 0 {
		result = json.RawMessage("null")
	}
	if !json.Valid(result) {
		return platform.ErrInvalid
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	var from State
	var job string
	var valid bool
	e = tx.QueryRow(ctx, `SELECT state,job_id::text,lease_until>now() FROM job_targets WHERE id=$1 AND agent_id=$2 AND lease_id=$3 FOR UPDATE`, id, agent, lease).Scan(&from, &job, &valid)
	if errors.Is(e, pgx.ErrNoRows) {
		return platform.ErrNotFound
	}
	if e != nil {
		return e
	}
	if from == to {
		return nil
	}
	if !valid || !CanTransition(from, to) {
		return platform.ErrConflict
	}
	_, e = tx.Exec(ctx, `UPDATE job_targets SET state=$2,result=$3,updated_at=now() WHERE id=$1`, id, to, result)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO job_history(target_id,state) VALUES($1,$2)`, id, to)
	if e != nil {
		return e
	}
	if e = tx.Commit(ctx); e == nil {
		s.Bus.Publish(ctx, "job."+string(to), job, id)
	}
	return e
}
func (s Service) Expire(ctx context.Context) error {
	rows, e := s.DB.Query(ctx, `WITH changed AS (UPDATE job_targets SET state='timed_out',updated_at=now() WHERE state IN ('leased','running') AND lease_until<=now() RETURNING id,job_id), hist AS (INSERT INTO job_history(target_id,state) SELECT id,'timed_out' FROM changed) SELECT id::text,job_id::text FROM changed`)
	if e != nil {
		return e
	}
	defer rows.Close()
	var changes [][2]string
	for rows.Next() {
		var p [2]string
		if e = rows.Scan(&p[0], &p[1]); e != nil {
			return e
		}
		changes = append(changes, p)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for _, p := range changes {
		s.Bus.Publish(ctx, "job.timed_out", p[1], p[0])
	}
	return nil
}
func (s Service) Cancel(ctx context.Context, actor, id string) error {
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	tag, e := tx.Exec(ctx, `WITH changed AS (UPDATE job_targets SET state='cancelled',updated_at=now() WHERE job_id=$1 AND state='queued' RETURNING id) INSERT INTO job_history(target_id,state) SELECT id,'cancelled' FROM changed`, id)
	if e != nil {
		return e
	}
	if tag.RowsAffected() == 0 {
		return platform.ErrConflict
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,'job.cancelled_queued',$2)`, actor, id)
	if e != nil {
		return e
	}
	if e = tx.Commit(ctx); e == nil {
		s.Bus.Publish(ctx, "job.cancelled_queued", id, nil)
	}
	return e
}
func (s Service) Get(ctx context.Context, id string) (json.RawMessage, error) {
	var b json.RawMessage
	e := s.DB.QueryRow(ctx, `SELECT jsonb_build_object('id',j.id,'kind',j.kind,'run_at',j.run_at,'created_at',j.created_at,'targets',COALESCE((SELECT jsonb_agg(to_jsonb(t)-'lease_id' ORDER BY t.id) FROM job_targets t WHERE t.job_id=j.id),'[]'::jsonb)) FROM jobs j WHERE j.id=$1`, id).Scan(&b)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, platform.ErrNotFound
	}
	return b, e
}
func (s Service) List(ctx context.Context) (json.RawMessage, error) {
	var b json.RawMessage
	e := s.DB.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(j) ORDER BY j.created_at DESC),'[]'::jsonb) FROM (SELECT id,kind,run_at,created_at FROM jobs ORDER BY created_at DESC LIMIT 100) j`).Scan(&b)
	return b, e
}
func (s Service) History(ctx context.Context, id string) (json.RawMessage, error) {
	var b json.RawMessage
	e := s.DB.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(h) ORDER BY h.seq),'[]'::jsonb) FROM job_history h JOIN job_targets t ON t.id=h.target_id WHERE t.job_id=$1`, id).Scan(&b)
	return b, e
}
func (s Service) Counts(ctx context.Context) (map[string]int64, error) {
	rows, e := s.DB.Query(ctx, `SELECT state,count(*) FROM job_targets GROUP BY state`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	m := map[string]int64{}
	for rows.Next() {
		var k string
		var n int64
		if e = rows.Scan(&k, &n); e != nil {
			return nil, e
		}
		m[k] = n
	}
	return m, rows.Err()
}
