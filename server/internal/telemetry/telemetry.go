package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"math"
	"rmm.local/server/internal/events"
	"rmm.local/server/internal/platform"
	"time"
)

type Sample struct {
	CPU       float64   `json:"cpu_usage"`
	RAM       float64   `json:"mem_usage"`
	DiskTotal float64   `json:"disk_total_gb"`
	DiskFree  float64   `json:"disk_free_gb"`
	At        time.Time `json:"received_at"`
}
type Service struct {
	DB                         *pgxpool.Pool
	Redis                      *redis.Client
	Bus                        events.Publisher
	CacheTTL                   time.Duration
	CPUThreshold, RAMThreshold float64
}

func (s Sample) Valid() bool {
	for _, v := range []float64{s.CPU, s.RAM, s.DiskTotal, s.DiskFree} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return false
		}
	}
	return s.CPU <= 100 && s.RAM <= 100 && s.DiskFree <= s.DiskTotal
}
func (s Service) Ingest(ctx context.Context, id string, raw json.RawMessage) error {
	var x Sample
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(raw, &x) != nil || !x.Valid() {
		return platform.ErrInvalid
	}
	for _, k := range []string{"cpu_usage", "mem_usage", "disk_total_gb", "disk_free_gb"} {
		if v, ok := fields[k]; !ok || string(v) == "null" {
			return platform.ErrInvalid
		}
	}
	x.At = time.Now().UTC()
	tag, e := s.DB.Exec(ctx, `INSERT INTO telemetry(agent_id,bucket,received_at,cpu,ram,disk_total,disk_free) SELECT id,$2,$3,$4,$5,$6,$7 FROM agents WHERE id=$1 AND active ON CONFLICT(agent_id,bucket) DO UPDATE SET received_at=EXCLUDED.received_at,cpu=EXCLUDED.cpu,ram=EXCLUDED.ram,disk_total=EXCLUDED.disk_total,disk_free=EXCLUDED.disk_free WHERE telemetry.received_at<EXCLUDED.received_at`, id, x.At.Truncate(30*time.Second), x.At, x.CPU, x.RAM, x.DiskTotal, x.DiskFree)
	if e != nil {
		return e
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	b, _ := json.Marshal(x)
	if e = s.Redis.Set(ctx, "rmm:telemetry:"+id, b, s.CacheTTL).Err(); e != nil {
		return e
	}
	s.Bus.Publish(ctx, "telemetry.updated", id, x)
	for _, metric := range []struct {
		name      string
		value     float64
		threshold float64
	}{{"cpu", x.CPU, s.CPUThreshold}, {"ram", x.RAM, s.RAMThreshold}} {
		k := "rmm:alert:" + id + ":" + metric.name
		if metric.value >= metric.threshold {
			if first, err := s.Redis.SetNX(ctx, k, "1", 5*time.Minute).Result(); err == nil && first {
				if _, err := s.DB.Exec(ctx, `INSERT INTO alerts(agent_id,metric,value,threshold) VALUES($1,$2,$3,$4)`, id, metric.name, metric.value, metric.threshold); err != nil {
					s.Redis.Del(ctx, k)
					return err
				}
				s.Bus.Publish(ctx, "alert.threshold", id, map[string]any{"metric": metric.name, "value": metric.value, "threshold": metric.threshold})
			}
		} else if metric.value < metric.threshold-5 {
			s.Redis.Del(ctx, k)
		}
	}
	return nil
}
func (s Service) Latest(ctx context.Context, id string) (Sample, error) {
	var x Sample
	b, e := s.Redis.Get(ctx, "rmm:telemetry:"+id).Bytes()
	if e == nil && json.Unmarshal(b, &x) == nil {
		return x, nil
	}
	e = s.DB.QueryRow(ctx, `SELECT received_at,cpu,ram,disk_total,disk_free FROM telemetry WHERE agent_id=$1 ORDER BY bucket DESC LIMIT 1`, id).Scan(&x.At, &x.CPU, &x.RAM, &x.DiskTotal, &x.DiskFree)
	if errors.Is(e, pgx.ErrNoRows) {
		return x, platform.ErrNotFound
	}
	return x, e
}
func (s Service) History(ctx context.Context, id string, from time.Time) ([]Sample, error) {
	rows, e := s.DB.Query(ctx, `SELECT received_at,cpu,ram,disk_total,disk_free FROM telemetry WHERE agent_id=$1 AND bucket >= $2 ORDER BY bucket DESC LIMIT 3000`, id, from)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	a := []Sample{}
	for rows.Next() {
		var x Sample
		if e = rows.Scan(&x.At, &x.CPU, &x.RAM, &x.DiskTotal, &x.DiskFree); e != nil {
			return nil, e
		}
		a = append(a, x)
	}
	return a, rows.Err()
}
