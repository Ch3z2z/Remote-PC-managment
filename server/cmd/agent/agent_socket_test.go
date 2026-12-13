package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestSocketTransportReuse(t *testing.T) {
	var connections atomic.Int32
	up := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		connections.Add(1)
		var auth map[string]string
		if conn.ReadJSON(&auth) != nil || auth["agent_id"] != "station" || auth["token"] != "test-token" {
			return
		}
		if conn.WriteJSON(map[string]string{"type": "auth_ok"}) != nil {
			return
		}
		for {
			var req struct {
				Type    string `json:"type"`
				Payload struct {
					Op string `json:"op"`
				} `json:"payload"`
			}
			if conn.ReadJSON(&req) != nil {
				return
			}
			if req.Type != "v2_request" || (req.Payload.Op != "telemetry" && req.Payload.Op != "job_claim") {
				return
			}
			if conn.WriteJSON(map[string]any{"type": "v2_response", "ok": true, "data": nil}) != nil {
				return
			}
		}
	}))
	defer server.Close()
	c := &client{base: server.URL, id: identity{ID: "station", Token: "test-token"}}
	defer c.closeSocket()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.wsCall(ctx, "telemetry", map[string]int{"cpu_usage": 1}, nil); err != nil {
		t.Fatal(err)
	}
	var l *lease
	if err := c.wsCall(ctx, "job_claim", struct{}{}, &l); err != nil {
		t.Fatal(err)
	}
	if l != nil {
		t.Fatal("expected empty queue")
	}
	if got := connections.Load(); got != 1 {
		t.Fatalf("connections = %d, want 1", got)
	}
}

func TestSocketAuthenticationRejected(t *testing.T) {
	up := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var auth map[string]string
		if conn.ReadJSON(&auth) == nil {
			_ = conn.WriteJSON(map[string]string{"type": "denied"})
		}
	}))
	defer server.Close()
	c := &client{base: server.URL, id: identity{ID: "station", Token: "test-token"}}
	defer c.closeSocket()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.wsCall(ctx, "job_claim", struct{}{}, nil); err == nil {
		t.Fatal("expected authentication failure")
	}
	if c.socket.conn != nil {
		t.Fatal("unauthenticated connection retained")
	}
}

func TestSocketReconnectAfterLostReply(t *testing.T) {
	var connections atomic.Int32
	var requests atomic.Int32
	up := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		attempt := connections.Add(1)
		var auth map[string]string
		if conn.ReadJSON(&auth) != nil || conn.WriteJSON(map[string]string{"type": "auth_ok"}) != nil {
			return
		}
		var req map[string]any
		if conn.ReadJSON(&req) != nil {
			return
		}
		requests.Add(1)
		if attempt == 1 {
			return
		} // The request may have committed; do not replay automatically.
		_ = conn.WriteJSON(map[string]any{"type": "v2_response", "ok": true, "data": nil})
	}))
	defer server.Close()
	c := &client{base: server.URL, id: identity{ID: "station", Token: "test-token"}}
	defer c.closeSocket()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.wsCall(ctx, "job_claim", struct{}{}, nil); err == nil {
		t.Fatal("expected lost reply")
	}
	if connections.Load() != 1 || requests.Load() != 1 {
		t.Fatal("unexpected replay")
	}
	if err := c.wsCall(ctx, "job_claim", struct{}{}, nil); err != nil {
		t.Fatal(err)
	}
	if connections.Load() != 2 || requests.Load() != 2 {
		t.Fatal("expected next operation to reconnect")
	}
}

func TestSocketRejectsPublicPlainHTTP(t *testing.T) {
	c := &client{base: "http://example.test", id: identity{ID: "station", Token: "test-token"}}
	defer c.closeSocket()
	if err := c.wsCall(context.Background(), "job_claim", struct{}{}, nil); err == nil || err.Error() != "WSS required except loopback" {
		t.Fatalf("unexpected result: %v", err)
	}
}
