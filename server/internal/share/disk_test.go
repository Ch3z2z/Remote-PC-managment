package share

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiskConsentAndFileOperations(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	prompts, allow := 0, true
	c := NewConsent("", "https://example.test", func(_ context.Context, message string) bool {
		prompts++
		if !strings.Contains(message, "https://example.test") {
			t.Fatal("prompt missing server identity")
		}
		return allow
	})
	c.diskRoot = func(string) string { return root }
	q := Request{ID: "req", Requester: "admin/session", Drive: "C", Op: "disk_list", Expires: time.Now().Add(time.Minute)}
	if r := c.Execute(ctx, q); r.Error != "scope_expired" || prompts != 0 {
		t.Fatalf("implicit request prompted or got access: %+v", r)
	}
	q.Authorize = true
	if r := c.Execute(ctx, q); !r.validFor(q) || !r.DiskAccess || prompts != 1 {
		t.Fatalf("disk access approval: %+v", r)
	}
	q.Authorize = false
	other := q
	other.Requester = "admin/other-session"
	if r := c.Execute(ctx, other); r.Error != "scope_expired" {
		t.Fatalf("grant shared across sessions: %+v", r)
	}
	other = q
	other.Drive = "D"
	// In production the two drive letters resolve to distinct volume roots.
	c.diskRoot = func(drive string) string {
		if drive == "C" {
			return root
		}
		return filepath.Join(root, "other")
	}
	if r := c.Execute(ctx, other); r.Error != "scope_expired" {
		t.Fatalf("grant shared across disks: %+v", r)
	}

	q.Op, q.Name, q.Content = "disk_upload", ".example.bin", []byte{0, 255, 7}
	if r := c.Execute(ctx, q); !r.validFor(q) || !r.Stored || prompts != 2 {
		t.Fatalf("upload: %+v", r)
	}
	if r := c.Execute(ctx, q); r.Error != "exists" || prompts != 3 {
		t.Fatalf("duplicate upload: %+v", r)
	}
	expected := q.Content
	q.Op, q.Content = "disk_download", nil
	if r := c.Execute(ctx, q); !r.validFor(q) || r.Content == nil || !bytes.Equal(*r.Content, expected) || prompts != 4 {
		t.Fatalf("download: %+v", r)
	}
	q.Op, allow = "disk_delete", false
	if r := c.Execute(ctx, q); r.Error != "denied" || prompts != 5 {
		t.Fatalf("denied delete: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(root, q.Name)); err != nil {
		t.Fatal(err)
	}
	allow, c.nextPrompt = true, time.Time{}
	if r := c.Execute(ctx, q); !r.validFor(q) || !r.Deleted || prompts != 6 {
		t.Fatalf("confirmed delete: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(root, q.Name)); !os.IsNotExist(err) {
		t.Fatalf("file still exists: %v", err)
	}
	c.readUntil = time.Now().Add(-time.Second)
	if r := c.Execute(ctx, q); r.Error != "scope_expired" || prompts != 6 {
		t.Fatalf("expired approval: %+v", r)
	}
}

func TestDiskDirectoryPagesAndValidation(t *testing.T) {
	root := t.TempDir()
	for i := 0; i <= MaxEntries; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("report-%d", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := openDiskDirectory(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	until := time.Now().Add(time.Minute)
	q := Request{ID: "req", Drive: "C", Op: "disk_list", Expires: until}
	first := listDiskDirectory(context.Background(), dir, q, until)
	q.Offset = MaxEntries
	second := listDiskDirectory(context.Background(), dir, q, until)
	if !first.Truncated || len(first.Entries) != MaxEntries || second.Truncated || len(second.Entries) != 1 {
		t.Fatalf("page sizes = %d, %d", len(first.Entries), len(second.Entries))
	}
	for _, entry := range first.Entries {
		if entry.Name == second.Entries[0].Name {
			t.Fatal("pages overlap")
		}
	}
	q.Op, q.Offset = "disk_delete", 0
	for _, name := range []string{"..", "x:secret", "a/b", "a\\b", "C:", "COM1.txt"} {
		q.Name = name
		if q.Validate() == nil {
			t.Errorf("accepted invalid filename %q", name)
		}
	}
	q.Name, q.Path = "file", "../outside"
	if q.Validate() == nil {
		t.Fatal("accepted parent path")
	}
	q.Path, q.Drive = "", "C:/"
	if q.Validate() == nil {
		t.Fatal("accepted absolute volume path")
	}
	q.Drive, q.Op, q.Content = "C", "disk_upload", []byte("data")
	l, err := OpenLocal(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if r := l.Execute(q); r.Error != "invalid" {
		t.Fatalf("directory-only handler accepted disk request: %+v", r)
	}
}
