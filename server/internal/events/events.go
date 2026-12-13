package events

import (
	"context"
	"encoding/json"
	"github.com/redis/go-redis/v9"
	"time"
)

const Channel = "rmm:events"

type Event struct {
	Type string    `json:"type"`
	ID   string    `json:"id,omitempty"`
	Data any       `json:"data,omitempty"`
	At   time.Time `json:"at"`
}
type Publisher interface {
	Publish(context.Context, string, string, any)
}
type Bus struct{ Redis *redis.Client }

func (b Bus) Publish(ctx context.Context, t, id string, data any) {
	raw, e := json.Marshal(Event{t, id, data, time.Now().UTC()})
	if e == nil {
		_ = b.Redis.Publish(ctx, Channel, raw).Err()
	}
}
