package share

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

type pending struct {
	request Request
	claimed bool
	done    chan Result
}

func transferBytes(q Request) int {
	if q.Op == "disk_download" {
		return MaxUploadBytes
	}
	return len(q.Content) + len(q.Text)
}

// Broker holds only short-lived, per-agent requests. Nothing is persisted or
// broadcast; a request is delivered once, only to the authenticated station.
type Broker struct {
	mu       sync.Mutex
	requests map[string]*pending
}

func NewBroker() *Broker { return &Broker{requests: make(map[string]*pending)} }
func (b *Broker) Submit(ctx context.Context, agent string, q Request) (Result, error) {
	if agent == "" || q.Validate() != nil {
		return Result{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return Result{}, ErrExpired
	}
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return Result{}, err
	}
	q.ID = hex.EncodeToString(token)
	q.Expires, _ = ctx.Deadline()
	p := &pending{request: q, done: make(chan Result, 1)}
	b.mu.Lock()
	if len(b.requests) >= MaxPending || b.requests[agent] != nil {
		b.mu.Unlock()
		return Result{}, ErrBusy
	}
	if total := transferBytes(q); total > 0 {
		for _, existing := range b.requests {
			total += transferBytes(existing.request)
		}
		if total > MaxPendingUploadBytes {
			b.mu.Unlock()
			return Result{}, ErrBusy
		}
	}
	b.requests[agent] = p
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.requests[agent] == p {
			delete(b.requests, agent)
		}
		b.mu.Unlock()
	}()
	select {
	case r := <-p.done:
		return r, nil
	case <-ctx.Done():
		return Result{}, ErrExpired
	}
}
func (b *Broker) Claim(agent string) *Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.requests[agent]
	if p == nil || p.claimed || !time.Now().Before(p.request.Expires) {
		return nil
	}
	p.claimed = true
	q := p.request
	return &q
}
func (b *Broker) Complete(agent string, r Result) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.requests[agent]
	if p == nil || !p.claimed || !time.Now().Before(p.request.Expires) || !r.validFor(p.request) {
		return ErrInvalid
	}
	select {
	case p.done <- r:
		delete(b.requests, agent)
		return nil
	default:
		return ErrInvalid
	}
}
