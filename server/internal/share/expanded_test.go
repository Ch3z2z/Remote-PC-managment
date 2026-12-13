package share

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExpandedUploadFormats(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content []byte
		valid   bool
	}{
		{"large.txt", bytes.Repeat([]byte("x"), MaxUploadBytes), true},
		{"table.csv", []byte("a,b\n1,2\n"), true},
		{"document.pdf", []byte("%PDF-1.7\n"), true},
		{"image.png", []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, true},
		{"image.jpeg", []byte{0xff, 0xd8, 0xff, 0xe0}, true},
		{"too-large.txt", bytes.Repeat([]byte("x"), MaxUploadBytes+1), false},
		{"not-a-pdf.pdf", []byte("MZ example"), false},
		{"bad.png", []byte("not PNG"), false},
		{"run.exe", []byte("MZ"), false},
		{"link.lnk", []byte("x"), false},
		{"image.png.exe", []byte{0x89, 'P', 'N', 'G'}, false},
		{"invalid.txt", []byte{0}, false},
	} {
		q := Request{Op: "upload", Name: tc.name, Content: tc.content}
		if got := q.Validate() == nil; got != tc.valid {
			t.Errorf("%s valid=%v want %v", tc.name, got, tc.valid)
		}
	}
	q := Request{ID: "id", Op: "upload", Name: "large.txt", Content: bytes.Repeat([]byte("x"), MaxUploadBytes)}
	frame, err := json.Marshal(map[string]any{"type": "v2_response", "ok": true, "data": q})
	if err != nil || len(frame) > MaxUploadEnvelope {
		t.Fatalf("frame length %d error %v", len(frame), err)
	}
	q.Text = "legacy text"
	if q.Validate() == nil {
		t.Fatal("ambiguous data accepted")
	}
}

func TestExpandedUploadBytes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "StationShare")
	if e := os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	local, e := OpenLocal(root, true)
	if e != nil {
		t.Fatal(e)
	}
	content := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte{0x2a, 0xff}, 32768)...)
	q := Request{ID: "id", Op: "upload", Name: "report.pdf", Content: content, Expires: time.Now().Add(time.Minute)}
	if r := local.Execute(q); !r.Stored || r.Error != "" {
		t.Fatalf("%+v", r)
	}
	got, e := os.ReadFile(filepath.Join(root, q.Name))
	if e != nil || !bytes.Equal(got, content) {
		t.Fatal("binary data changed")
	}
	if r := local.Execute(q); r.Error != "exists" || r.Stored {
		t.Fatalf("overwrite: %+v", r)
	}
}

func TestScopedConsent(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "StationShare")
	docs := filepath.Join(home, "Documents", "Project")
	if e := os.MkdirAll(docs, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(filepath.Join(home, "AppData"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(filepath.Join(docs, ".hidden"), 0700); e != nil {
		t.Fatal(e)
	}
	chosen := docs
	prompts := 0
	picks := 0
	c := NewScopedConsent(root, "https://example.test", func(context.Context, string) bool { prompts++; return true }, func(context.Context, string) string { picks++; return chosen })
	q := Request{ID: "id", Requester: "admin-a", Op: "list", Expires: time.Now().Add(time.Minute)}
	if r := c.Execute(context.Background(), q); r.Error != "" || r.RootName != "Project" || r.UploadAllowed {
		t.Fatalf("%+v", r)
	}
	if r := c.Execute(context.Background(), q); r.Error != "" || prompts != 1 || picks != 1 {
		t.Fatalf("grant not reused: %+v", r)
	}
	q.Op = "upload"
	q.Name = "x.txt"
	q.Content = []byte("hello")
	if r := c.Execute(context.Background(), q); r.Error != "disabled" || r.Stored || prompts != 1 {
		t.Fatalf("unexpected write: %+v", r)
	}
	q.Op = "list"
	q.Name = ""
	q.Content = nil
	q.Requester = "admin-b"
	q.Path = "sub"
	if r := c.Execute(context.Background(), q); r.Error != "scope_expired" || picks != 1 {
		t.Fatalf("stale path accepted: %+v", r)
	}
	q.Path = ""
	chosen = root
	if r := c.Execute(context.Background(), q); r.Error != "" || !r.UploadAllowed || r.RootName != "StationShare" || picks != 2 {
		t.Fatalf("%+v", r)
	}
	q.Op = "upload"
	q.Name = "x.csv"
	q.Content = []byte("a,b\n")
	if r := c.Execute(context.Background(), q); r.Error != "" || !r.Stored || prompts != 3 {
		t.Fatalf("%+v", r)
	}
	c.readUntil = time.Now().Add(-time.Second)
	q.Name = "y.txt"
	if r := c.Execute(context.Background(), q); r.Error != "scope_expired" || r.Stored {
		t.Fatalf("expired write: %+v", r)
	}
	for _, bad := range []string{home, filepath.Dir(home), filepath.Join(home, "AppData"), filepath.Join(docs, ".hidden"), t.TempDir(), "relative"} {
		if _, ok := selectedFolder(root, bad); ok {
			t.Errorf("bad scope accepted: %s", bad)
		}
	}
}

func TestScopedConsentLateFolderChoice(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "StationShare")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := NewScopedConsent(root, "https://example.test", func(context.Context, string) bool { return true }, func(context.Context, string) string { cancel(); return root })
	q := Request{ID: "id", Requester: "a", Op: "list", Expires: time.Now().Add(time.Minute)}
	if r := c.Execute(ctx, q); r.Error != "consent_timeout" || c.reader != "" || c.selected != "" {
		t.Fatalf("late selection: %+v", r)
	}
}
