package groups

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"rmm.local/server/internal/events"
	"rmm.local/server/internal/platform"
	"strings"
)

type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Service struct {
	DB  *pgxpool.Pool
	Bus events.Publisher
}

func (s Service) List(ctx context.Context) ([]Group, error) {
	rows, e := s.DB.Query(ctx, `SELECT id::text,name FROM groups ORDER BY name`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	a := []Group{}
	for rows.Next() {
		var g Group
		if e = rows.Scan(&g.ID, &g.Name); e != nil {
			return nil, e
		}
		a = append(a, g)
	}
	return a, rows.Err()
}
func (s Service) Create(ctx context.Context, actor, name string) (Group, error) {
	g := Group{Name: strings.TrimSpace(name)}
	if g.Name == "" || len(g.Name) > 100 {
		return g, platform.ErrInvalid
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return g, e
	}
	defer tx.Rollback(ctx)
	e = tx.QueryRow(ctx, `INSERT INTO groups(name) VALUES($1) RETURNING id::text`, g.Name).Scan(&g.ID)
	if e != nil {
		return g, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,'group.created',$2)`, actor, g.ID)
	if e != nil {
		return g, e
	}
	if e = tx.Commit(ctx); e == nil {
		s.Bus.Publish(ctx, "group.created", g.ID, nil)
	}
	return g, e
}
func (s Service) Member(ctx context.Context, actor, group, agent string, add bool) error {
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if add {
		_, e = tx.Exec(ctx, `INSERT INTO group_agents(group_id,agent_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, group, agent)
	} else {
		_, e = tx.Exec(ctx, `DELETE FROM group_agents WHERE group_id=$1 AND agent_id=$2`, group, agent)
	}
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,'group.membership_changed',$2)`, actor, group)
	if e != nil {
		return e
	}
	if e = tx.Commit(ctx); e == nil {
		s.Bus.Publish(ctx, "group.changed", group, nil)
	}
	return e
}
