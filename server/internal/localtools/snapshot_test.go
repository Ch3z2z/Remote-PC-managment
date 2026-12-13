package localtools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanOnlyMetadata(t *testing.T) {
	root := t.TempDir()
	if e := os.Mkdir(filepath.Join(root, "folder"), 0700); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"folder/file.txt", ".private"} {
		if e := os.WriteFile(filepath.Join(root, p), []byte("content"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	_ = os.Symlink(filepath.Join(root, "folder"), filepath.Join(root, "link"))
	s, e := Scan(root, "test")
	if e != nil {
		t.Fatal(e)
	}
	if len(s.Entries) != 2 || s.Entries[0].Path != "folder" || !s.Entries[0].Directory || s.Entries[1].Size != 7 {
		t.Fatalf("unexpected: %+v", s)
	}
}
func TestScanRejectsRoot(t *testing.T) {
	root := t.TempDir()
	for filepath.Dir(root) != root {
		root = filepath.Dir(root)
	}
	if _, e := Scan(root, "test"); e == nil {
		t.Fatal("accepted filesystem root")
	}
}
