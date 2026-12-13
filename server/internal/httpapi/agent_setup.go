package httpapi

import (
	"archive/zip"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"rmm.local/server/internal/agentpki"
	"rmm.local/server/internal/agentsetup"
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
	m.HandleFunc("POST /api/v1/agent-bundles/{target}", a.user("admin", a.downloadAgentBundle))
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

func (a API) openAgentBinary(target string) (*os.File, os.FileInfo, error) {
	var name string
	switch target {
	case "windows-amd64":
		name = "station-agent.exe"
	case "linux-amd64":
		name = "station-agent"
	}
	if a.AgentBinaries == "" || name == "" {
		return nil, nil, platform.ErrNotFound
	}
	file, err := os.Open(filepath.Join(a.AgentBinaries, name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = platform.ErrNotFound
		}
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, nil, platform.ErrNotFound
	}
	return file, info, nil
}

func (a API) downloadAgent(w http.ResponseWriter, r *http.Request, _ *auth.Claims) {
	file, info, err := a.openAgentBinary(r.PathValue("target"))
	if err != nil {
		fail(w, err)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+info.Name()+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

func (a API) downloadAgentBundle(w http.ResponseWriter, r *http.Request, claims *auth.Claims) {
	target := r.PathValue("target")
	file, info, err := a.openAgentBinary(target)
	if err != nil {
		fail(w, err)
		return
	}
	defer file.Close()
	token, err := a.Agents.Enrollment(r.Context(), claims.Subject)
	if err != nil {
		fail(w, err)
		return
	}
	config := agentsetup.Config{
		ServerURL:       a.Config.PublicURL,
		EnrollmentToken: token,
		RequireMTLS:     a.AgentCA != nil,
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="station-agent-`+target+`.zip"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	if err := writeAgentBundle(w, file, info.Name(), config); err != nil {
		slog.Warn("agent bundle transfer interrupted", "target", target, "error", err)
	}
}

func writeAgentBundle(output io.Writer, binary io.Reader, binaryName string, config agentsetup.Config) error {
	bundle := zip.NewWriter(output)
	binaryHeader := &zip.FileHeader{Name: binaryName, Method: zip.Deflate}
	binaryHeader.SetMode(0755)
	entry, err := bundle.CreateHeader(binaryHeader)
	if err != nil {
		return err
	}
	if _, err := io.Copy(entry, binary); err != nil {
		return err
	}
	configHeader := &zip.FileHeader{Name: agentsetup.ConfigName, Method: zip.Deflate}
	configHeader.SetMode(0600)
	entry, err = bundle.CreateHeader(configHeader)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(entry)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(config); err != nil {
		return err
	}
	entry, err = bundle.Create("START.txt")
	if err != nil {
		return err
	}
	start := "Запустите station-agent.exe. Нажмите значок Station Agent в области уведомлений Windows, чтобы открыть журнал. Для остановки агента выберите «Выход» в меню значка."
	if binaryName == "station-agent" {
		start = "Откройте терминал в этой папке и выполните ./station-agent. Если файл не запускается, выполните chmod +x station-agent."
	}
	_, err = io.WriteString(entry, "Распакуйте архив целиком. "+start+"\r\n\r\nТокен в station-agent.json рассчитан на одну станцию и действует 10 минут. Если срок истёк, скачайте новый архив из панели Station.\r\n")
	if err != nil {
		return err
	}
	return bundle.Close()
}
