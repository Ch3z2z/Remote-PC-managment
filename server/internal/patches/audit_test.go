package patches

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAudit(t *testing.T) {
	root := t.TempDir()
	// Some systems put temporary files beneath a symlink.
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "Packages")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte("test fixture, not an executable")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	catalog, err := json.Marshal(map[string]Package{"p1": {File: "patch.exe", SHA256: digest}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "patches.json"), catalog, 0600); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "patch.exe")
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := Audit(root, "p1"); err != nil || got != digest {
		t.Fatalf("got %s, %v", got, err)
	}
	if _, err := Audit(root, "unknown"); err == nil {
		t.Fatal("accepted unknown ID")
	}
	if err := os.WriteFile(name, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Audit(root, "p1"); err == nil {
		t.Fatal("accepted tampered file")
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "outside.exe")
	if err := os.WriteFile(other, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, name); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := Audit(root, "p1"); err == nil {
		t.Fatal("accepted symbolic link")
	}
}
