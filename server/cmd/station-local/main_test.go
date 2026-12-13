package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppsRequiresLocalAbsolutePath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "apps.json")
	if err := os.WriteFile(p, []byte(`{"editor":"relative.exe"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := apps(p, strings.NewReader("quit\n"), &bytes.Buffer{}); err == nil {
		t.Fatal("accepted relative executable")
	}
}
func TestAppsRejectsUnknownAndUntracked(t *testing.T) {
	p := filepath.Join(t.TempDir(), "apps.json")
	// The test does not start anything; use a fictitious absolute local path.
	exe := filepath.Join(t.TempDir(), "editor.exe")
	data, _ := json.Marshal(map[string]string{"editor": exe})
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := apps(p, strings.NewReader("open missing\nclose editor\nquit\n"), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Not in local allowlist") || !strings.Contains(out.String(), "Not started in this session") {
		t.Fatal(out.String())
	}
}
