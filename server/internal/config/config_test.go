package config

import (
	"testing"
	"time"
)

func TestConfig(t *testing.T) {
	t.Setenv("PUBLIC_URL", "https://rmm.example.com")
	t.Setenv("HEARTBEAT_SECONDS", "120")
	c, e := Load()
	if e != nil || !c.Secure || c.Heartbeat != 120*time.Second {
		t.Fatalf("%+v %v", c, e)
	}
	t.Setenv("PUBLIC_URL", "http://example.com")
	if _, e = Load(); e == nil {
		t.Fatal("insecure public URL accepted")
	}
}
