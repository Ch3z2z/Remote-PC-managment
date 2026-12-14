package share

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

type App struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Running bool   `json:"running"`
}

type appProcess struct {
	process *os.Process
	done    chan struct{}
}

var appID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

const maxAppEntries = 1000

func validAppID(id string) bool { return appID.MatchString(id) }

func (r Request) IsApp() bool {
	return r.Op == "app_list" || r.Op == "app_start" || r.Op == "app_close"
}

func (r Result) validApps(q Request) bool {
	if r.Apps == nil || *r.Apps == nil || len(*r.Apps) > maxAppEntries || r.RootName != "" || len(r.Entries) != 0 ||
		r.Stored || r.Truncated || r.UploadAllowed || r.DiskAccess || r.Content != nil || r.Deleted {
		return false
	}
	seen := map[string]bool{}
	for _, app := range *r.Apps {
		if !validAppID(app.ID) || !validDiskName(app.Name) || seen[app.ID] {
			return false
		}
		seen[app.ID] = true
	}
	return q.Op == "app_list" || seen[q.Name]
}

func localAppPath(path string) bool {
	volume := filepath.VolumeName(path)
	return validDiskName(filepath.Base(path)) && filepath.IsAbs(path) &&
		len(volume) == 2 && volume[1] == ':' && !strings.Contains(path[2:], ":") &&
		strings.EqualFold(filepath.Ext(path), ".exe") && fixedDiskRoot(strings.ToUpper(volume[:1])) != ""
}

// ConfigureApps is called locally once, before polling starts.
func (c *Consent) ConfigureApps(catalog map[string]string) {
	c.appPaths = make(map[string]string, len(catalog))
	c.runningApps = make(map[string]appProcess)
	for id, path := range catalog {
		path = filepath.Clean(path)
		if validAppID(id) && localAppPath(path) {
			c.appPaths[id] = path
		}
	}
}

func (c *Consent) appList() *[]App {
	apps := make([]App, 0, len(c.appPaths))
	for id, path := range c.appPaths {
		proc, running := c.runningApps[id]
		if running {
			select {
			case <-proc.done:
				delete(c.runningApps, id)
				running = false
			default:
			}
		}
		apps = append(apps, App{ID: id, Name: filepath.Base(path), Running: running})
	}
	sort.Slice(apps, func(i, j int) bool {
		x, y := strings.ToLower(apps[i].Name), strings.ToLower(apps[j].Name)
		if x == y {
			return apps[i].ID < apps[j].ID
		}
		return x < y
	})
	return &apps
}

func (c *Consent) executeApp(ctx context.Context, q Request) Result {
	r := Result{ID: q.ID}
	if c.appPaths == nil {
		r.Error = "disabled"
		return r
	}
	apps := c.appList()
	if q.Op == "app_list" {
		r.Apps = apps
		return r
	}
	path, exists := c.appPaths[q.Name]
	if !exists {
		r.Error = "app_missing"
		return r
	}
	proc, running := c.runningApps[q.Name]
	if q.Op == "app_start" && running {
		r.Error = "app_running"
		return r
	}
	if q.Op == "app_close" && !running {
		r.Error = "app_stopped"
		return r
	}
	action := "Запустить программу в текущем сеансе Windows?"
	if q.Op == "app_close" {
		action = "Принудительно закрыть программу? Несохранённые изменения могут быть потеряны."
	}
	message := fmt.Sprintf("Администратор Station (%s) запрашивает действие с программой:\n%s\n\n%s\n\nОтветьте в течение 30 секунд.", c.server, path, action)
	if r.Error = c.approve(ctx, q, message); r.Error != "" {
		return r
	}
	if ctx.Err() != nil || !time.Now().Before(q.Expires) {
		r.Error = "expired"
		return r
	}
	if q.Op == "app_start" {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || !strings.EqualFold(resolved, path) || !directory(filepath.Dir(path)) || !ordinary(path) {
			r.Error = "unavailable"
			return r
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			r.Error = "unavailable"
			return r
		}
		cmd := exec.Command(path)
		cmd.Dir = filepath.Dir(path)
		cmd.Env = slices.DeleteFunc(os.Environ(), func(variable string) bool {
			return strings.HasPrefix(strings.ToUpper(variable), "RMM_")
		})
		if err := cmd.Start(); err != nil {
			r.Error = "unavailable"
			return r
		}
		done := make(chan struct{})
		c.runningApps[q.Name] = appProcess{process: cmd.Process, done: done}
		go func() { _ = cmd.Wait(); close(done) }()
	} else {
		if err := proc.process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			r.Error = "unavailable"
			return r
		}
		select {
		case <-proc.done:
		case <-ctx.Done():
			r.Error = "expired"
			return r
		case <-time.After(time.Until(q.Expires)):
			r.Error = "expired"
			return r
		}
	}
	r.Apps = c.appList()
	return r
}
