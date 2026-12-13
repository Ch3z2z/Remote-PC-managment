package share

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	choose                func(context.Context, string) string
	reader, selected      string
	readUntil, nextPrompt time.Time
}

func NewConsent(root, server string, ask func(context.Context, string) bool) *Consent {
	return &Consent{root: root, server: server, ask: ask}
}

// NewScopedConsent lets the station's interactive user choose a specific
// document folder for metadata browsing. The server cannot select the root.
// Uploads remain confined to the dedicated exchange area.
func NewScopedConsent(root, server string, ask func(context.Context, string) bool, choose func(context.Context, string) string) *Consent {
	return &Consent{root: root, server: server, ask: ask, choose: choose}
}

func relativeWithin(root, child string) (string, bool) {
	rel, err := filepath.Rel(root, child)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// The picker may return any path; independently restrict it to ordinary
// personal-document directories. No user-profile root, volume root, AppData,
// system directory, network share, or hidden component can be granted.
func selectedFolder(defaultRoot, chosen string) (string, bool) {
	if chosen == "" || !filepath.IsAbs(chosen) {
		return "", false
	}
	chosen = filepath.Clean(chosen)
	rel, ok := relativeWithin(filepath.Dir(defaultRoot), chosen)
	if !ok || rel == "." {
		return "", false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	for _, part := range parts {
		if !ValidName(part) {
			return "", false
		}
	}
	switch strings.ToLower(parts[0]) {
	case "stationshare", "documents", "desktop", "downloads", "pictures", "music", "videos":
	default:
		return "", false
	}
	if _, err := OpenLocal(chosen, false); err != nil {
		return "", false
	}
	return chosen, true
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
	if c.root == "" || c.ask == nil {
		r.Error = "disabled"
		return r
	}
	grant := q.Requester != "" && q.Requester == c.reader && time.Now().Before(c.readUntil)
	scoped := c.choose != nil
	root := c.root
	if scoped {
		if grant {
			root = c.selected
		}
		if q.Op == "upload" {
			if !grant {
				r.Error = "scope_expired"
				return r
			}
			if _, ok := relativeWithin(c.root, root); !ok {
				r.Error = "disabled"
				return r
			}
		} else if !grant && q.Path != "" {
			r.Error = "scope_expired"
			return r
		}
	}
	if q.Op != "list" || !grant {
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
			if scoped {
				c.reader, c.selected = "", ""
				c.readUntil = time.Time{}
				message = fmt.Sprintf("Администратор Station (%s) запрашивает просмотр имён и свойств файлов на 5 минут.\n\nВы сами выбираете папку в следующем окне: Документы, Рабочий стол, Загрузки, Изображения, Музыка, Видео или StationShare. Содержимое файлов не передаётся. Запись разрешается только в StationShare, отдельно для каждого файла. Если StationShare отсутствует, она будет создана.\n\nРазрешить выбор папки? На оба окна отведено 30 секунд.", c.server)
			} else {
				message = fmt.Sprintf("Администратор Station (%s) запрашивает просмотр папки:\n%s\n\nРазрешить просмотр имён и свойств файлов на 5 минут? Содержимое файлов не передаётся.\n\nОтветьте в течение 30 секунд. Просроченный ответ не действует.", c.server, root)
			}
		} else {
			content, _ := q.UploadContent()
			message = fmt.Sprintf("Администратор Station (%s) хочет сохранить файл:\n%s\nРазмер: %d байт.\n\nРазрешить запись этого файла без перезаписи?\n\nОтветьте в течение 30 секунд. Просроченный ответ не действует.", c.server, filepath.Join(root, filepath.FromSlash(q.Path), q.Name), len(content))
		}
		allowed := c.ask(promptCtx, message)
		if allowed && promptCtx.Err() == nil && scoped && q.Op == "list" {
			if err := ensureShare(c.root); err != nil {
				cancel()
				r.Error = "unavailable"
				return r
			}
			root, allowed = selectedFolder(c.root, c.choose(promptCtx, filepath.Dir(c.root)))
		}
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
			c.reader, c.selected = q.Requester, root
			c.readUntil = time.Now().Add(consentDuration)
		}
	}
	if !scoped {
		if err := ensureShare(root); err != nil {
			r.Error = "unavailable"
			return r
		}
	}
	// Even a user-selected document folder is read-only except the dedicated
	// exchange directory. Never use a root supplied by a network message.
	_, upload := relativeWithin(c.root, root)
	local, e := OpenLocal(root, upload)
	if e != nil {
		r.Error = "unavailable"
		return r
	}
	if ctx.Err() != nil || !time.Now().Before(q.Expires) {
		r.Error = "expired"
		return r
	}
	if scoped && q.Op == "upload" && (!time.Now().Before(c.readUntil) || c.reader != q.Requester) {
		r.Error = "scope_expired"
		return r
	}
	r = local.Execute(q)
	if q.Op == "list" && r.Error == "" {
		r.RootName = filepath.Base(root)
	}
	return r
}
