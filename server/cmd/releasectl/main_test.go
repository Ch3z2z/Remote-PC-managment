package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSignedRelease(t *testing.T) {
	dir := t.TempDir()
	p := func(s string) string { return filepath.Join(dir, s) }
	if e := os.WriteFile(p("agent"), []byte("test artifact"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, a := range [][]string{{"keygen", p("private"), p("public")}, {"sign", p("private"), "2.0.0", p("agent"), p("manifest")}, {"verify", p("public"), p("manifest"), p("agent")}} {
		if e := run(a); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.WriteFile(p("agent"), []byte("tampered"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := run([]string{"verify", p("public"), p("manifest"), p("agent")}); e == nil {
		t.Fatal("tampering accepted")
	}
}
