package share

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const consentDuration = 5 * time.Minute
const consentWait = 30 * time.Second
const consentCooldown = 30 * time.Second

// Consent is used by one agent worker. A read grant is temporary and bound to
// the server-authenticated requester. Writes always require a separate prompt.
// A prompt must respect cancellation; an expired response must never grant access.
type Consent struct {
	root, server          string
	ask                   func(context.Context, string) bool
	reader                string
	readUntil, nextPrompt time.Time
}

func NewConsent(root, server string, ask func(context.Context, string) bool) *Consent {
	return &Consent{root: root, server: server, ask: ask}
}

func (c *Consent) Execute(ctx context.Context, q Request) Result {
	r := Result{ID: q.ID}
	if q.ID == "" || q.Validate() != nil {
		r.Error = "invalid"
		return r
	}
	if ctx.Err() != nil || !time.Now().Before(q.Expires) {
		r.Error = "expired"
		return r
	}
	if c.root == "" || c.ask == nil {
		r.Error = "disabled"
		return r
	}
	granted := q.Op == "list" && q.Requester != "" && q.Requester == c.reader && time.Now().Before(c.readUntil)
	if !granted {
		if time.Now().Before(c.nextPrompt) {
			r.Error = "denied"
			return r
		}
		deadline := q.Expires.Add(-3 * time.Second)
		if max := time.Now().Add(consentWait); max.Before(deadline) {
			deadline = max
		}
		promptCtx, cancel := context.WithDeadline(ctx, deadline)
		if promptCtx.Err() != nil {
			cancel()
			r.Error = "consent_timeout"
			return r
		}
		var message string
		if q.Op == "list" {
			message = fmt.Sprintf("Администратор Station (%s) запрашивает просмотр папки:\n%s\n\nРазрешить просмотр имён и свойств файлов на 5 минут? Содержимое файлов не передаётся.\n\nОтветьте в течение 30 секунд. Просроченный ответ не действует.", c.server, c.root)
		} else {
			message = fmt.Sprintf("Администратор Station (%s) хочет сохранить текстовый файл:\n%s\nРазмер: %d байт.\n\nРазрешить запись этого файла без перезаписи?\n\nОтветьте в течение 30 секунд. Просроченный ответ не действует.", c.server, filepath.Join(c.root, filepath.FromSlash(q.Path), q.Name), len(q.Text))
		}
		allowed := c.ask(promptCtx, message)
		expired := promptCtx.Err() != nil || !time.Now().Before(deadline)
		cancel()
		if !allowed || expired {
			c.nextPrompt = time.Now().Add(consentCooldown)
			if expired {
				r.Error = "consent_timeout"
			} else {
				r.Error = "denied"
			}
			return r
		}
		if ctx.Err() != nil || !time.Now().Before(q.Expires) {
			r.Error = "expired"
			return r
		}
		if q.Op == "list" && q.Requester != "" {
			c.reader = q.Requester
			c.readUntil = time.Now().Add(consentDuration)
		}
	}
	// The local root is fixed by the agent. Create it only after consent and
	// only beneath an ordinary local home directory.
	if !directory(filepath.Dir(c.root)) {
		r.Error = "unavailable"
		return r
	}
	for p := filepath.Dir(c.root); ; p = filepath.Dir(p) {
		if !directory(p) {
			r.Error = "unavailable"
			return r
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	if ctx.Err() != nil || !time.Now().Before(q.Expires) {
		r.Error = "expired"
		return r
	}
	if e := os.Mkdir(c.root, 0700); e != nil && !os.IsExist(e) {
		r.Error = "unavailable"
		return r
	}
	local, e := OpenLocal(c.root, true)
	if e != nil {
		r.Error = "unavailable"
		return r
	}
	if ctx.Err() != nil || !time.Now().Before(q.Expires) {
		r.Error = "expired"
		return r
	}
	return local.Execute(q)
}
