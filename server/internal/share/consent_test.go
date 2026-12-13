package share

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConsentDenialDoesNotCreateRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "StationShare")
	n := 0
	c := NewConsent(root, "https://example.test", func(context.Context, string) bool { n++; return false })
	q := Request{ID: "id", Requester: "a", Op: "list", Expires: time.Now().Add(time.Minute)}
	if r := c.Execute(context.Background(), q); r.Error != "denied" {
		t.Fatalf("%+v", r)
	}
	if _, e := os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("root created without permission")
	}
	if r := c.Execute(context.Background(), q); r.Error != "cooldown" || n != 1 {
		t.Fatal("cooldown not respected")
	}
}

func TestConsentReadGrantAndUpload(t *testing.T) {
	root := filepath.Join(t.TempDir(), "StationShare")
	n := 0
	c := NewConsent(root, "https://example.test", func(_ context.Context, msg string) bool {
		n++
		if !strings.Contains(msg, root) {
			t.Fatal("scope missing from prompt")
		}
		return true
	})
	q := Request{ID: "id", Requester: "a", Op: "list", Expires: time.Now().Add(time.Minute)}
	if r := c.Execute(context.Background(), q); r.Error != "" || !r.UploadAllowed {
		t.Fatalf("%+v", r)
	}
	if r := c.Execute(context.Background(), q); r.Error != "" || n != 1 {
		t.Fatal("read grant not reused")
	}
	q.Requester = "b"
	if r := c.Execute(context.Background(), q); r.Error != "" || n != 2 {
		t.Fatal("grant reused across administrators")
	}
	c.readUntil = time.Now().Add(-time.Second)
	if r := c.Execute(context.Background(), q); r.Error != "" || n != 3 {
		t.Fatal("expired grant reused")
	}
	q.Op, q.Name, q.Text = "upload", "test.txt", "example"
	if r := c.Execute(context.Background(), q); !r.Stored || n != 4 {
		t.Fatalf("%+v prompts=%d", r, n)
	}
	q.Name = "next.txt"
	c.ask = func(context.Context, string) bool { n++; return false }
	if r := c.Execute(context.Background(), q); r.Error != "denied" || n != 5 {
		t.Fatal("write did not require a separate confirmation")
	}
	if _, e := os.Stat(filepath.Join(root, q.Name)); !os.IsNotExist(e) {
		t.Fatal("unapproved file created")
	}
}

func TestConsentLateApproval(t *testing.T) {
	root := filepath.Join(t.TempDir(), "StationShare")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := NewConsent(root, "https://example.test", func(context.Context, string) bool { cancel(); return true })
	q := Request{ID: "id", Requester: "a", Op: "list", Expires: time.Now().Add(time.Minute)}
	if r := c.Execute(ctx, q); r.Error != "consent_timeout" {
		t.Fatalf("%+v", r)
	}
	if _, e := os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("late approval created directory")
	}
	if c.reader != "" {
		t.Fatal("late approval granted access")
	}
}
