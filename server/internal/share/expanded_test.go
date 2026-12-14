package share

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestRequestedFolderConsent(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "StationShare")
	docs := filepath.Join(home, "Documents")
	if e := os.Mkdir(docs, 0700); e != nil {
		t.Fatal(e)
	}
	prompts := 0
	c := NewConsent(root, "https://example.test", func(_ context.Context, msg string) bool {
		prompts++
		if prompts == 1 && !strings.Contains(msg, docs) {
			t.Fatal("wrong scope in prompt")
		}
		return true
	})
	q := Request{ID: "id", Requester: "a", Op: "list", Folder: "Documents", Expires: time.Now().Add(time.Minute)}
	if r := c.Execute(context.Background(), q); r.Error != "" || r.RootName != "Documents" || r.UploadAllowed {
		t.Fatalf("%+v", r)
	}
	if r := c.Execute(context.Background(), q); r.Error != "" || prompts != 1 {
		t.Fatalf("grant not reused: %+v", r)
	}
	q.Folder = "Downloads"
	if r := c.Execute(context.Background(), q); r.Error != "folder_unavailable" || prompts != 1 {
		t.Fatalf("missing folder: %+v", r)
	}
	q.Folder = "StationShare"
	q.Path = "sub"
	if r := c.Execute(context.Background(), q); r.Error != "scope_expired" {
		t.Fatalf("stale path: %+v", r)
	}
	q.Path = ""
	if r := c.Execute(context.Background(), q); r.Error != "" || !r.UploadAllowed || prompts != 2 {
		t.Fatalf("new scope: %+v", r)
	}
	q.Folder = "Documents"
	q.Op = "upload"
	q.Name = "x.txt"
	q.Text = "example"
	if q.Validate() == nil {
		t.Fatal("write outside exchange permitted")
	}
	for _, bad := range []string{"User", "AppData", "..", "C:/", "/", "Documents/Project"} {
		if ValidFolder(bad) {
			t.Errorf("invalid folder accepted: %s", bad)
		}
	}
}

func TestPendingUploadBudget(t *testing.T) {
	b := NewBroker()
	for i := 0; i < MaxPendingUploadBytes/MaxUploadBytes; i++ {
		b.requests[string(rune('a'+i))] = &pending{request: Request{Op: "upload", Content: make([]byte, MaxUploadBytes)}}
	}
	_, err := b.Submit(context.Background(), "other", Request{Op: "upload", Name: "small.txt", Content: []byte("x")})
	if err != ErrBusy {
		t.Fatalf("over-budget upload: %v", err)
	}
}
