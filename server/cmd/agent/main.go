// Station agent: explicit enrollment, fixed diagnostics, opt-in shared directory; no remote shell.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"rmm.local/server/internal/diagnostics"
	"rmm.local/server/internal/share"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type identity struct {
	ID          string `json:"agent_id"`
	Token       string `json:"token"`
	URL         string `json:"url"`
	Certificate string `json:"client_certificate,omitempty"`
	PrivateKey  string `json:"client_private_key,omitempty"`
}
type lease struct {
	ID    string    `json:"target_id"`
	Lease string    `json:"lease_id"`
	Kind  string    `json:"kind"`
	Until time.Time `json:"lease_until"`
}
type client struct {
	base        string
	http        *http.Client
	id          identity
	certificate atomic.Pointer[tls.Certificate]
	socket      socketTransport
}

func (c *client) call(ctx context.Context, path string, body any, extra map[string]string, out any) error {
	b, e := json.Marshal(body)
	if e != nil {
		return e
	}
	r, e := http.NewRequestWithContext(ctx, "POST", c.base+path, bytes.NewReader(b))
	if e != nil {
		return e
	}
	r.Header.Set("Content-Type", "application/json")
	if c.id.ID != "" {
		r.Header.Set("X-Agent-ID", c.id.ID)
		r.Header.Set("X-Agent-Token", c.id.Token)
	}
	for k, v := range extra {
		r.Header.Set(k, v)
	}
	resp, e := c.http.Do(r)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	if out == nil {
		_, e = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
		return e
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
func (c *client) heartbeat(ctx context.Context) error {
	s, e := diagnostics.Collect(ctx)
	if e != nil {
		return e
	}
	return c.wsCall(ctx, "telemetry", s, nil)
}
func (c *client) job(ctx context.Context) error {
	var l *lease
	if e := c.wsCall(ctx, "job_claim", struct{}{}, &l); e != nil || l == nil {
		return e
	}
	update := func(state string, result any) error {
		return c.wsCall(ctx, "job_state", map[string]any{"target_id": l.ID, "lease_id": l.Lease, "state": state, "result": result}, nil)
	}
	if e := update("running", nil); e != nil {
		return e
	}
	work, cancel := context.WithDeadline(ctx, l.Until.Add(-10*time.Second))
	defer cancel()
	var result any
	var e error
	switch l.Kind {
	case "health_check":
		result, e = diagnostics.Health(work)
	case "inventory_summary":
		result, e = diagnostics.Inventory(work)
	case "collect_telemetry":
		result, e = diagnostics.Collect(work)
		if e == nil {
			e = c.wsCall(work, "telemetry", result, nil)
		}
	default:
		e = errors.New("unsupported fixed operation")
	}
	state := "succeeded"
	if e != nil {
		state = "failed"
		result = map[string]string{"error": e.Error()}
	}
	if b, _ := json.Marshal(result); len(b) > 60000 {
		state = "failed"
		result = map[string]string{"error": "result exceeded size limit"}
	}
	if err := update(state, result); err != nil {
		return err
	}
	log.Printf("job %s: %s", l.Kind, state)
	return nil
}
func run(ctx context.Context) error {
	config, e := loadAgentConfig()
	if e != nil {
		return e
	}
	base := config.ServerURL
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("set the server origin in station-agent.json or RMM_URL")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1")) {
		return errors.New("HTTPS required except loopback")
	}
	if config.RequireMTLS && u.Scheme != "https" {
		return errors.New("an mTLS enrollment requires HTTPS")
	}
	c := client{base: base}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetClientCertificate: c.getCertificate}
	c.http = &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer c.http.CloseIdleConnections()
	defer c.closeSocket()
	path := os.Getenv("RMM_STATE")
	defaultState := path == ""
	if defaultState {
		dir, e := os.UserConfigDir()
		if e != nil {
			return e
		}
		path = filepath.Join(dir, "station-agent", "identity.json")
	}
	c.id, e = readAgentIdentity(path, base)
	if e == nil && defaultState && config.RequireMTLS && c.id.Certificate == "" {
		// Keep the pre-mTLS identity available for rollback and reuse the new one on restart.
		path = filepath.Join(filepath.Dir(path), "identity-mtls.json")
		c.id, e = readAgentIdentity(path, base)
	}
	if os.IsNotExist(e) {
		enroll := config.EnrollmentToken
		if len(enroll) != 64 {
			return errors.New("first run requires an enrollment token; download a new archive or set RMM_ENROLLMENT")
		}
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return e
		}
		privateKey, csr, e := newCertificateRequest()
		if e != nil {
			return e
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		host, _ := os.Hostname()
		e = c.call(ctx, "/api/v1/agents/register", map[string]any{
			"hostname": host, "protocol_version": 2, "certificate_request": csr,
			"os_info": map[string]any{"os": runtime.GOOS, "arch": runtime.GOARCH, "logical_cpus": runtime.NumCPU()},
		}, map[string]string{"X-Enrollment-Token": enroll}, &c.id)
		if e == nil {
			c.id.URL = base
			if c.id.Certificate != "" {
				c.id.PrivateKey = privateKey
			}
			e = validateIdentity(c.id)
		}
		if e == nil && config.RequireMTLS && c.id.Certificate == "" {
			e = errors.New("server did not issue the required client certificate; check the Station mTLS setup")
		}
		if e == nil {
			e = json.NewEncoder(f).Encode(c.id)
		}
		if e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			os.Remove(path)
			return e
		}
		os.Unsetenv("RMM_ENROLLMENT")
		log.Print("agent enrolled")
	} else if e != nil {
		return e
	}
	if e := validateIdentity(c.id); e != nil {
		return e
	}
	if config.RequireMTLS && c.id.Certificate == "" {
		return errors.New("existing agent identity was enrolled without mTLS; use a new RMM_STATE and a fresh archive")
	}
	if c.id.Certificate != "" {
		certificate, e := c.id.keyPair()
		if e != nil {
			return e
		}
		if !time.Now().Before(certificate.Leaf.NotAfter) {
			return errors.New("agent certificate expired; request a new enrollment and use a new state file")
		}
		c.certificate.Store(certificate)
		c.http.CloseIdleConnections()
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		heart := time.NewTicker(30 * time.Second)
		defer heart.Stop()
		connected := false
		for {
			if err := c.renewCertificate(ctx, path); err != nil && ctx.Err() == nil {
				log.Print("certificate renewal: ", err)
			}
			if err := c.heartbeat(ctx); err != nil {
				connected = false
				if ctx.Err() == nil {
					log.Print(err)
				}
			} else if !connected {
				connected = true
				log.Print("connected to ", c.base)
			}
			select {
			case <-ctx.Done():
				return
			case <-heart.C:
			}
		}
	}()
	var shareTick <-chan time.Time
	var localShare *share.Local
	if os.Getenv("RMM_SHARE_FILES") == "1" {
		home, err := os.UserHomeDir()
		if err == nil {
			localShare, err = share.OpenLocal(filepath.Join(home, "StationShare"), os.Getenv("RMM_SHARE_UPLOAD") == "1")
		}
		if err != nil {
			log.Print("StationShare недоступна; проверьте локальную папку и разрешения")
		} else {
			ticker := time.NewTicker(3 * time.Second)
			defer ticker.Stop()
			shareTick = ticker.C
			log.Print("StationShare разрешена локально; загрузка .txt: ", os.Getenv("RMM_SHARE_UPLOAD") == "1")
		}
	}
	jobs := time.NewTicker(10 * time.Second)
	defer jobs.Stop()
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-shareTick:
			if err := c.sharePoll(ctx, localShare); err != nil && ctx.Err() == nil {
				log.Print("StationShare: ", err)
			}
		case <-jobs.C:
			if err := c.job(ctx); err != nil && ctx.Err() == nil {
				log.Print(err)
			}
		}
	}
}
func main() {
	ctx, c := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer c()
	if e := launchAgent(ctx); e != nil {
		log.Fatal(e)
	}
}
