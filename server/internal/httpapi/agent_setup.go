package httpapi

import (
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"rmm.local/server/internal/agentpki"
	"rmm.local/server/internal/auth"
	"rmm.local/server/internal/platform"
)

func (a API) trustedAgentProxy(r *http.Request) bool {
	secret := a.Config.AgentProxySecret
	if !a.Config.AgentMTLS || len(secret) < 32 {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && a.Config.ProxyIP.Equal(net.ParseIP(host)) &&
		subtle.ConstantTimeCompare([]byte(secret), []byte(r.Header.Get("X-RMM-Proxy-Secret"))) == 1
}

func (a API) agentCertificate(r *http.Request, id string) error {
	if !a.trustedAgentProxy(r) || r.Header.Get("X-RMM-Client-Verify") != "SUCCESS" {
		return platform.ErrUnauthorized
	}
	certificate, err := url.PathUnescape(r.Header.Get("X-RMM-Client-Cert"))
	if err != nil {
		return err
	}
	return a.AgentCA.Verify(id, certificate)
}

func (a API) issueCertificate(id, csr string) (string, error) {
	certificate, err := a.AgentCA.Issue(id, csr)
	if errors.Is(err, agentpki.ErrCSR) {
		return "", platform.ErrInvalid
	}
	return certificate, err
}

func (a API) agentSetupRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/agent-downloads/{target}", a.user("admin", a.downloadAgent))
	if a.AgentCA == nil {
		return
	}
	m.HandleFunc("GET /agent-ca.crt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-pem-file")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(a.AgentCA.PublicPEM())
	})
	m.HandleFunc("POST /api/v2/agent/certificate", a.agent(func(w http.ResponseWriter, r *http.Request, id string, _ int) {
		var body struct {
			CSR string `json:"certificate_request"`
		}
		if !decode(w, r, &body) {
			return
		}
		cert, err := a.issueCertificate(id, body.CSR)
		result(w, map[string]string{"client_certificate": cert}, err)
	}))
}

func (a API) downloadAgent(w http.ResponseWriter, r *http.Request, _ *auth.Claims) {
	var name string
	switch r.PathValue("target") {
	case "windows-amd64":
		name = "station-agent.exe"
	case "linux-amd64":
		name = "station-agent"
	}
	if a.AgentBinaries == "" || name == "" {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(filepath.Join(a.AgentBinaries, name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
		} else {
			fail(w, err)
		}
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		fail(w, err)
		return
	}
	if !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, info.ModTime(), file)
}
