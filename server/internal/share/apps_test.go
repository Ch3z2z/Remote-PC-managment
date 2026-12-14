package share

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppRequestsRequireLocalApproval(t *testing.T) {
	ctx := context.Background()
	prompts := 0
	path := filepath.Join(t.TempDir(), "editor.exe")
	c := NewConsent("", "https://example.test", func(_ context.Context, message string) bool {
		prompts++
		if !strings.Contains(message, path) {
			t.Fatal("dialog does not identify the executable")
		}
		return false
	})
	c.appPaths = map[string]string{"editor": path}
	q := Request{ID: "req", Op: "app_list", Expires: time.Now().Add(time.Minute)}
	if r := c.Execute(ctx, q); !r.validFor(q) || r.Apps == nil || len(*r.Apps) != 1 || prompts != 0 {
		t.Fatalf("list = %+v, prompts = %d", r, prompts)
	}
	q.Op, q.Name = "app_start", "editor.exe /arg"
	if r := c.Execute(ctx, q); r.Error != "invalid" || prompts != 0 {
		t.Fatalf("argument accepted: %+v", r)
	}
	q.Name = "unknown"
	if r := c.Execute(ctx, q); r.Error != "app_missing" || prompts != 0 {
		t.Fatalf("unknown application accepted: %+v", r)
	}
	q.Op, q.Name = "app_close", "editor"
	if r := c.Execute(ctx, q); r.Error != "app_stopped" || prompts != 0 {
		t.Fatalf("untracked process accepted: %+v", r)
	}
	q.Op = "app_start"
	if r := c.Execute(ctx, q); r.Error != "denied" || !r.validFor(q) || prompts != 1 {
		t.Fatalf("denied launch: %+v", r)
	}
	if r := c.Execute(ctx, q); r.Error != "cooldown" || prompts != 1 {
		t.Fatalf("prompt cooldown bypassed: %+v", r)
	}
}
