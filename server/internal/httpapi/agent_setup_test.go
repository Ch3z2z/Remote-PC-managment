package httpapi

import (
	"net"
	"net/http/httptest"
	"rmm.local/server/internal/config"
	"strings"
	"testing"
)

func TestTrustedAgentProxyRequiresAddressAndSecret(t *testing.T) {
	secret := strings.Repeat("a", 64)
	a := API{Config: config.Config{AgentMTLS: true, AgentProxySecret: secret, ProxyIP: net.ParseIP("10.197.29.2")}}
	r := httptest.NewRequest("GET", "https://station.example", nil)
	r.RemoteAddr = "10.197.29.2:40000"
	r.Header.Set("X-RMM-Client-IP", "192.0.2.31")
	r.Header.Set("X-RMM-Client-Verify", "SUCCESS")
	if a.trustedAgentProxy(r) || a.ip(r) != "10.197.29.2" {
		t.Fatal("accepted spoofed headers without the proxy secret")
	}
	r.Header.Set("X-RMM-Proxy-Secret", secret)
	if !a.trustedAgentProxy(r) || a.ip(r) != "192.0.2.31" {
		t.Fatal("trusted proxy was not recognized")
	}
	r.RemoteAddr = "10.197.29.3:40000"
	if a.trustedAgentProxy(r) || a.ip(r) != "10.197.29.3" {
		t.Fatal("accepted proxy credentials from an untrusted source address")
	}
}
