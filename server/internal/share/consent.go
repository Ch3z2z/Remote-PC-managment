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

// A grant belongs to one requester and one explicitly approved folder.
// A different folder always requires new consent. Writes require a separate prompt.
type Consent struct {
	appPaths              map[string]string
	runningApps           map[string]appProcess
	root, server          string
	ask                   func(context.Context, string) bool
	diskRoot              func(string) string
	reader, selected      string
	readUntil, nextPrompt time.Time
}

func NewConsent(root, server string, ask func(context.Context, string) bool) *Consent {
	return &Consent{root: root, server: server, ask: ask, diskRoot: fixedDiskRoot}
}

func ensureShare(root string) error {
	for p := filepath.Dir(root); ; p = filepath.Dir(p) {
		if !directory(p) {
			return ErrUnavailable
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	if e := os.Mkdir(root, 0700); e != nil && !os.IsExist(e) {
		return e
	}
	return nil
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
	if c.ask == nil {
		r.Error = "disabled"
		return r
	}
	if q.IsApp() {
		return c.executeApp(ctx, q)
	}
	if q.Drive != "" {
		return c.executeDisk(ctx, q)
	}
	if c.root == "" {
		r.Error = "disabled"
		return r
	}
	folder := q.Folder
	if folder == "" {
		folder = "StationShare"
	}
	root := c.root
	if folder != "StationShare" {
		root = filepath.Join(filepath.Dir(c.root), folder)
		// The alias is constrained by Validate. No path, profile root, or volume root.
		if _, e := OpenLocal(root, false); e != nil {
			r.Error = "folder_unavailable"
			return r
		}
	}
	grant := q.Requester != "" && q.Requester == c.reader && root == c.selected && time.Now().Before(c.readUntil)
	if q.Op == "upload" && !grant || q.Op == "list" && !grant && q.Path != "" {
		r.Error = "scope_expired"
		return r
	}
	if q.Op != "list" || !grant {
		var message string
		if q.Op == "list" {
			c.reader, c.selected = "", ""
			c.readUntil = time.Time{}
			message = fmt.Sprintf("Администратор Station (%s) запрашивает просмотр папки:\n%s\n\nРазрешить просмотр имён и свойств файлов на 5 минут? Содержимое файлов не передаётся. Запись возможна только в StationShare, с отдельным подтверждением.\n\nОтветьте в течение 30 секунд.", c.server, root)
		} else {
			content, _ := q.UploadContent()
			message = fmt.Sprintf("Администратор Station (%s) хочет сохранить файл:\n%s\nРазмер: %d байт.\n\nРазрешить запись этого файла без перезаписи?\n\nОтветьте в течение 30 секунд.", c.server, filepath.Join(root, filepath.FromSlash(q.Path), q.Name), len(content))
		}
		if r.Error = c.approve(ctx, q, message); r.Error != "" {
			return r
		}
		if folder == "StationShare" {
			if err := ensureShare(root); err != nil {
				r.Error = "unavailable"
				return r
			}
		}
		if q.Op == "list" && q.Requester != "" {
			c.reader, c.selected = q.Requester, root
			c.readUntil = time.Now().Add(consentDuration)
		}
	}
	local, e := OpenLocal(root, folder == "StationShare")
	if e != nil {
		r.Error = "folder_unavailable"
		return r
	}
	if ctx.Err() != nil || !time.Now().Before(q.Expires) {
		r.Error = "expired"
		return r
	}
	if q.Op == "upload" && (!time.Now().Before(c.readUntil) || c.reader != q.Requester || c.selected != root) {
		r.Error = "scope_expired"
		return r
	}
	r = local.Execute(q)
	if q.Op == "list" && r.Error == "" {
		r.RootName = folder
	}
	return r
}

func (c *Consent) approve(ctx context.Context, q Request, message string) string {
	if time.Now().Before(c.nextPrompt) {
		return "cooldown"
	}
	deadline := q.Expires.Add(-3 * time.Second)
	if max := time.Now().Add(consentWait); max.Before(deadline) {
		deadline = max
	}
	promptCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if promptCtx.Err() != nil {
		return "consent_timeout"
	}
	allowed := c.ask(promptCtx, message)
	if promptCtx.Err() != nil || !time.Now().Before(deadline) {
		c.nextPrompt = time.Now().Add(consentCooldown)
		return "consent_timeout"
	}
	if !allowed {
		c.nextPrompt = time.Now().Add(consentCooldown)
		return "denied"
	}
	return ""
}
