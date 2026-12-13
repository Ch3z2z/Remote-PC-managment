package share

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidation(t *testing.T) {
	for _, path := range []string{"../outside", "a/../b", "C:/Windows", "/root", "a\\b", "a//b", ".env", "NUL.txt", "LPT¹.txt", "CON .txt", "a/.", "a/"} {
		if ValidPath(path) {
			t.Errorf("accepted %q", path)
		}
	}
	for _, path := range []string{"", "Documents", "Документы/Reports 2026"} {
		if !ValidPath(path) {
			t.Errorf("rejected %q", path)
		}
	}
	for _, name := range []string{"report.exe", "report.ps1", "report.txt.exe", "report.txt:alternate", ".hidden.txt"} {
		if (Request{Op: "upload", Name: name, Text: "test"}).Validate() == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, text := range []string{"a\x00b", string([]byte{0xff}), strings.Repeat("a", MaxTextBytes+1)} {
		if (Request{Op: "upload", Name: "report.txt", Text: text}).Validate() == nil {
			t.Error("invalid text accepted")
		}
	}
}
func TestLocalListingAndUpload(t *testing.T) {
	root := filepath.Join(t.TempDir(), "StationShare")
	if e := os.MkdirAll(filepath.Join(root, "Docs"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "Docs", "old.txt"), []byte("old"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, ".hidden"), []byte("private"), 0600); e != nil {
		t.Fatal(e)
	}
	local, e := OpenLocal(root, false)
	if e != nil {
		t.Fatal(e)
	}
	q := Request{ID: "id", Op: "list", Expires: time.Now().Add(time.Minute)}
	r := local.Execute(q)
	if r.Error != "" || len(r.Entries) != 1 || r.Entries[0].Name != "Docs" || !r.Entries[0].Directory {
		t.Fatalf("root: %+v", r)
	}
	q.Path = "Docs"
	r = local.Execute(q)
	if r.Error != "" || len(r.Entries) != 1 || r.Entries[0].Size != 3 {
		t.Fatalf("child: %+v", r)
	}
	q.Op = "upload"
	q.Name = "new.txt"
	q.Text = "hello"
	if r = local.Execute(q); r.Error != "disabled" {
		t.Fatalf("read only: %+v", r)
	}
	local, e = OpenLocal(root, true)
	if e != nil {
		t.Fatal(e)
	}
	r = local.Execute(q)
	if !r.Stored || r.Error != "" {
		t.Fatalf("upload: %+v", r)
	}
	b, e := os.ReadFile(filepath.Join(root, "Docs", "new.txt"))
	if e != nil || string(b) != "hello" {
		t.Fatalf("content: %q, %v", b, e)
	}
	q.Text = "replacement"
	if r = local.Execute(q); r.Error != "exists" || r.Stored {
		t.Fatalf("overwrite: %+v", r)
	}
	b, e = os.ReadFile(filepath.Join(root, "Docs", "new.txt"))
	if e != nil || string(b) != "hello" {
		t.Fatal("overwrote existing file")
	}
	q.Name = "future.txt"
	q.Expires = time.Now().Add(-time.Second)
	if r = local.Execute(q); r.Error != "expired" {
		t.Fatalf("expiry: %+v", r)
	}
	if _, e = os.Stat(filepath.Join(root, "Docs", "future.txt")); !os.IsNotExist(e) {
		t.Fatal("expired request created file")
	}
}
func TestLocalRejectsAliases(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if e := os.Symlink(outside, filepath.Join(root, "alias")); e != nil {
		t.Skipf("symlink unavailable: %v", e)
	}
	local, e := OpenLocal(root, true)
	if e != nil {
		t.Fatal(e)
	}
	q := Request{ID: "id", Op: "list", Expires: time.Now().Add(time.Minute)}
	if r := local.Execute(q); r.Error != "" || len(r.Entries) != 0 {
		t.Fatalf("alias visible: %+v", r)
	}
	q.Path = "alias"
	if r := local.Execute(q); r.Error != "unavailable" {
		t.Fatalf("alias followed: %+v", r)
	}
	q.Op = "upload"
	q.Name = "test.txt"
	q.Text = "test"
	if r := local.Execute(q); r.Stored || r.Error != "unavailable" {
		t.Fatalf("alias upload: %+v", r)
	}
	if _, e = os.Stat(filepath.Join(outside, "test.txt")); !os.IsNotExist(e) {
		t.Fatal("wrote outside root")
	}
}
func waitClaim(t *testing.T, b *Broker, agent string) *Request {
	t.Helper()
	until := time.Now().Add(time.Second)
	for time.Now().Before(until) {
		if q := b.Claim(agent); q != nil {
			return q
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("request not delivered")
	return nil
}
func TestBrokerIsolationAndCancellation(t *testing.T) {
	b := NewBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan Result, 1)
	errs := make(chan error, 1)
	go func() { r, e := b.Submit(ctx, "a", Request{Op: "list"}); done <- r; errs <- e }()
	q := waitClaim(t, b, "a")
	if q.ID == "" || b.Claim("b") != nil || b.Claim("a") != nil {
		t.Fatal("delivery was not isolated")
	}
	if _, e := b.Submit(ctx, "a", Request{Op: "list"}); !errors.Is(e, ErrBusy) {
		t.Fatalf("busy: %v", e)
	}
	r := Result{ID: q.ID, Entries: []Entry{{Name: "test.txt", Size: 3, Modified: time.Now()}}}
	if e := b.Complete("b", r); !errors.Is(e, ErrInvalid) {
		t.Fatal("other station completed request")
	}
	bad := r
	bad.ID = "wrong"
	if b.Complete("a", bad) == nil {
		t.Fatal("wrong request ID accepted")
	}
	if e := b.Complete("a", r); e != nil {
		t.Fatal(e)
	}
	select {
	case out := <-done:
		if len(out.Entries) != 1 || <-errs != nil {
			t.Fatal("no result")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out")
	}
	if b.Complete("a", r) == nil {
		t.Fatal("duplicate accepted")
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	err2 := make(chan error, 1)
	go func() { _, e := b.Submit(ctx2, "a", Request{Op: "list"}); err2 <- e }()
	q = waitClaim(t, b, "a")
	cancel2()
	select {
	case e := <-err2:
		if !errors.Is(e, ErrExpired) {
			t.Fatalf("cancel: %v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel blocked")
	}
	if b.Complete("a", Result{ID: q.ID}) == nil {
		t.Fatal("late response accepted")
	}
}
