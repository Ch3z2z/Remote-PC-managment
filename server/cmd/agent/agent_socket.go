package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"rmm.local/server/internal/share"
)

// One request/reply at a time; diagnostic execution happens outside this lock.
type socketTransport struct {
	mu   sync.Mutex
	conn *websocket.Conn
	cert *tls.Certificate
}

func (s *socketTransport) reset() {
	if s.conn != nil {
		_ = s.conn.Close()
		s.conn = nil
	}
	s.cert = nil
}

func (c *client) closeSocket() {
	c.socket.mu.Lock()
	defer c.socket.mu.Unlock()
	c.socket.reset()
}

func (c *client) openSocket(ctx context.Context) error {
	u, err := url.Parse(c.base)
	if err != nil {
		return err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		if host := u.Hostname(); host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return errors.New("WSS required except loopback")
		}
		u.Scheme = "ws"
	default:
		return errors.New("unsupported server scheme")
	}
	u.Path = "/ws/agent"
	d := websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: 5 * time.Second,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, GetClientCertificate: c.getCertificate}}
	cert := c.certificate.Load()
	conn, resp, err := d.DialContext(ctx, u.String(), nil)
	if err != nil {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return err
	}
	// Bounded share uploads arrive as base64 in a server reply.
	conn.SetReadLimit(share.MaxUploadEnvelope)
	deadline, _ := ctx.Deadline()
	_ = conn.SetWriteDeadline(deadline)
	_ = conn.SetReadDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err = conn.WriteJSON(map[string]string{"agent_id": c.id.ID, "token": c.id.Token}); err == nil {
		var ack struct {
			Type string `json:"type"`
		}
		err = conn.ReadJSON(&ack)
		if err == nil && ack.Type != "auth_ok" {
			err = errors.New("WebSocket authentication rejected")
		}
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		return err
	}
	c.socket.conn, c.socket.cert = conn, cert
	return nil
}

func (c *client) wsCall(parent context.Context, op string, payload any, out any) error {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	c.socket.mu.Lock()
	defer c.socket.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.socket.conn != nil && c.socket.cert != c.certificate.Load() {
		c.socket.reset()
	}
	if c.socket.conn == nil {
		if err := c.openSocket(ctx); err != nil {
			return err
		}
	}
	conn := c.socket.conn
	deadline, _ := ctx.Deadline()
	_ = conn.SetWriteDeadline(deadline)
	_ = conn.SetReadDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	request := map[string]any{"type": "v2_request", "payload": map[string]any{"op": op, "data": payload}}
	var reply struct {
		Type  string          `json:"type"`
		OK    bool            `json:"ok"`
		Error string          `json:"error"`
		Data  json.RawMessage `json:"data"`
	}
	if err := conn.WriteJSON(request); err != nil {
		c.socket.reset()
		return err
	}
	if err := conn.ReadJSON(&reply); err != nil {
		c.socket.reset()
		return err
	}
	if err := ctx.Err(); err != nil {
		c.socket.reset()
		return err
	}
	if reply.Type != "v2_response" {
		c.socket.reset()
		return errors.New("unexpected WebSocket response")
	}
	if !reply.OK {
		return fmt.Errorf("%s: %s", op, reply.Error)
	}
	if out != nil {
		if err := json.Unmarshal(reply.Data, out); err != nil {
			c.socket.reset()
			return err
		}
	}
	return nil
}
